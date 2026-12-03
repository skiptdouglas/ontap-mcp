package rest

import (
	"bytes"
	"context"
	"crypto/sha1" //nolint:gosec // using sha1 for a hash, not a security risk
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/carlmjohnson/requests"
	"github.com/netapp/ontap-mcp/config"
	"github.com/netapp/ontap-mcp/ontap"
	"github.com/netapp/ontap-mcp/version"
)

const (
	DefaultClientTimeout       = 2 * time.Minute
	DefaultJobTimeout          = 3 * time.Minute
	defaultJobPollInterval     = 2 * time.Second
	defaultMaxIdleConnsPerHost = 16
	defaultIdleConnTimeout     = 90 * time.Second
)

// Option configures a Client created via New or NewWithClient.
type Option func(*Client)

// WithTransport sets a shared *http.Transport for the client to use instead of
// constructing a per-client transport.
func WithTransport(tr *http.Transport) Option {
	return func(c *Client) {
		c.transport = tr
	}
}

// WithJobTimeout overrides the async ONTAP job polling timeout for this client.
func WithJobTimeout(d time.Duration) Option {
	return func(c *Client) {
		if d > 0 {
			c.jobTimeout = d
		}
	}
}

// WithJobPollInterval overrides the interval between async job status polls.
func WithJobPollInterval(d time.Duration) Option {
	return func(c *Client) {
		if d > 0 {
			c.jobPollInterval = d
		}
	}
}

// WithNoTelemetry disables sending the ontapMcpTag telemetry request to ONTAP.
func WithNoTelemetry(disabled bool) Option {
	return func(c *Client) {
		c.noTelemetry = disabled
	}
}

type Client struct {
	poller              *config.Poller
	httpClient          *http.Client
	transport           *http.Transport
	clientTimeout       time.Duration
	jobTimeout          time.Duration
	jobPollInterval     time.Duration
	noTelemetry         bool
	credCache           credentialsCache
	credRefreshMu       sync.Mutex
	remoteMu            sync.RWMutex
	remote              ontap.Remote
	clientOnce          sync.Once
	telemetryOnce       sync.Once
	shouldInitTelemetry bool
	initErr             error
}

// credentials holds authentication information
type credentials struct {
	Username  string
	Password  string
	AuthToken string
}

// ParsePositiveDuration parses a positive Go duration string, returning
// defaultVal when s is empty or whitespace.
func ParsePositiveDuration(s string, defaultVal time.Duration, fieldName string) (time.Duration, error) {
	trimmed := strings.TrimSpace(s)
	if trimmed == "" {
		return defaultVal, nil
	}
	d, err := time.ParseDuration(trimmed)
	if err != nil {
		return 0, fmt.Errorf("invalid %s %q: %w", fieldName, trimmed, err)
	}
	if d <= 0 {
		return 0, fmt.Errorf("invalid %s %q: duration must be positive", fieldName, trimmed)
	}
	return d, nil
}

// NewTransport builds a connection-pooling *http.Transport configured from the
// poller's TLS settings (use_insecure_tls and ca_cert).
func NewTransport(p *config.Poller) (*http.Transport, error) {
	var transport *http.Transport
	if base, ok := http.DefaultTransport.(*http.Transport); ok {
		transport = base.Clone()
	} else {
		transport = &http.Transport{}
	}
	transport.MaxIdleConnsPerHost = defaultMaxIdleConnsPerHost
	transport.IdleConnTimeout = defaultIdleConnTimeout

	tlsCfg := &tls.Config{
		MinVersion:         tls.VersionTLS12,
		InsecureSkipVerify: p.InsecureTLS(), //nolint:gosec // configured explicitly via use_insecure_tls
	}

	if caPath := strings.TrimSpace(p.CaCertPath); caPath != "" {
		resolved := config.ResolvePath(caPath, p.ConfigDir)
		pemData, err := os.ReadFile(resolved)
		if err != nil {
			return nil, fmt.Errorf("failed to read ca_cert %q: %w", resolved, err)
		}
		pool, err := x509.SystemCertPool()
		if err != nil || pool == nil {
			pool = x509.NewCertPool()
		}
		if !pool.AppendCertsFromPEM(pemData) {
			return nil, fmt.Errorf("failed to parse CA certificates from ca_cert %q", resolved)
		}
		tlsCfg.RootCAs = pool
	}

	transport.TLSClientConfig = tlsCfg
	return transport, nil
}

func (c *Client) effectiveJobTimeout() (time.Duration, error) {
	if c.jobTimeout > 0 {
		return c.jobTimeout, nil
	}
	if c.poller != nil {
		return ParsePositiveDuration(c.poller.JobTimeout, DefaultJobTimeout, "job_timeout")
	}
	return DefaultJobTimeout, nil
}

func (c *Client) handleJob(ctx context.Context, statusCode int, buf *bytes.Buffer) error {
	if err := c.checkStatus(statusCode); err != nil {
		return err
	}
	if statusCode != http.StatusAccepted {
		return nil
	}

	var pj ontap.PostJob
	if err := json.Unmarshal(buf.Bytes(), &pj); err != nil {
		return fmt.Errorf("failed to decode async job response: %w", err)
	}
	jobUUID := strings.TrimSpace(pj.Job.UUID)
	if jobUUID == "" {
		return errors.New("async job response is missing job UUID")
	}

	jobTimeout, err := c.effectiveJobTimeout()
	if err != nil {
		return err
	}

	return c.waitForJob(ctx, jobUUID, jobTimeout)
}

func jobTimeoutErr(jobUUID string, lastJob ontap.JobResponse, duration time.Duration) *ontap.JobTimeoutError {
	state := lastJob.State
	if state == "" {
		state = "running"
	}
	return &ontap.JobTimeoutError{
		JobUUID:     jobUUID,
		State:       state,
		Message:     lastJob.Message,
		Description: lastJob.Description,
		Timeout:     duration,
	}
}

func (c *Client) waitForJob(ctx context.Context, jobUUID string, duration time.Duration) error {
	jobLocation := `/api/cluster/jobs/` + url.PathEscape(jobUUID)

	pollInterval := c.jobPollInterval
	if pollInterval <= 0 {
		pollInterval = defaultJobPollInterval
	}
	jobCtx, cancel := context.WithTimeout(ctx, duration)
	defer cancel()

	ticker := time.NewTicker(pollInterval)
	defer ticker.Stop()

	var lastJob ontap.JobResponse

	checkJob := func(jobResponse ontap.JobResponse) (bool, error) {
		switch jobResponse.State {
		case "success":
			return true, nil
		case "failure":
			if jobResponse.Error != nil {
				return true, fmt.Errorf("job failed code=%s msg=%s", jobResponse.Error.Code, jobResponse.Error.Message)
			}
			return true, fmt.Errorf("job failed code=%d msg=%s", jobResponse.Code, jobResponse.Message)
		}
		return false, nil
	}

	pollOnce := func() (bool, error) {
		var jr ontap.JobResponse
		builder := c.baseRequestBuilder(jobLocation, nil, nil).
			ToJSON(&jr)
		if err := c.buildAndExecuteRequest(jobCtx, builder); err != nil {
			if errors.Is(jobCtx.Err(), context.DeadlineExceeded) && ctx.Err() == nil {
				return false, jobTimeoutErr(jobUUID, lastJob, duration)
			}
			return false, err
		}
		lastJob = jr
		return checkJob(jr)
	}

	done, err := pollOnce()
	if err != nil {
		return err
	}
	if done {
		return nil
	}

	for {
		select {
		case <-ticker.C:
			done2, err2 := pollOnce()
			if err2 != nil {
				return err2
			}
			if done2 {
				return nil
			}
		case <-jobCtx.Done():
			if errors.Is(jobCtx.Err(), context.DeadlineExceeded) && ctx.Err() == nil {
				return jobTimeoutErr(jobUUID, lastJob, duration)
			}
			return jobCtx.Err()
		}
	}
}

// GetJob fetches the current status of an ONTAP cluster job by UUID.
func (c *Client) GetJob(ctx context.Context, jobUUID string) (ontap.JobResponse, error) {
	var jr ontap.JobResponse
	endpoint := `/api/cluster/jobs/` + url.PathEscape(jobUUID)
	builder := c.baseRequestBuilder(endpoint, nil, nil).
		ToJSON(&jr)
	if err := c.buildAndExecuteRequest(ctx, builder); err != nil {
		return ontap.JobResponse{}, err
	}
	return jr, nil
}

func (c *Client) checkStatus(statusCode int) error {
	if statusCode != http.StatusOK && statusCode != http.StatusCreated && statusCode != http.StatusAccepted {
		return fmt.Errorf("failed to finish the job, unexpected status code: %d", statusCode)
	}

	return nil
}

func ontapValidator(response *http.Response) error {
	if response.StatusCode >= http.StatusBadRequest {
		var ontapErr ontap.ClusterError
		err := requests.ToJSON(&ontapErr)(response)
		if err != nil {
			return err
		}
		ontapErr.StatusCode = response.StatusCode
		return ontapErr
	}
	return nil
}

func (c *Client) newHTTPClient() (*http.Client, error) {
	transport := c.transport
	if transport == nil {
		var err error
		transport, err = NewTransport(c.poller)
		if err != nil {
			return nil, err
		}
	}
	return &http.Client{
		Transport: transport,
		Timeout:   c.clientTimeout,
	}, nil
}

func New(p *config.Poller, opts ...Option) *Client {
	c := &Client{
		poller:     p,
		httpClient: nil,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(c)
		}
	}
	return c
}

// NewWithClient creates a new Client with a custom HTTP client for testing.
func NewWithClient(p *config.Poller, aClient *http.Client, opts ...Option) *Client {
	c := &Client{
		poller:     p,
		httpClient: aClient,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(c)
		}
	}
	return c
}

// ensureHTTPClientOnly initializes the underlying *http.Client and timeout
// settings without triggering telemetry.
func (c *Client) ensureHTTPClientOnly() (*http.Client, error) {
	c.clientOnce.Do(func() {
		timeout, err := ParsePositiveDuration(c.poller.ClientTimeout, DefaultClientTimeout, "client_timeout")
		if err != nil {
			c.initErr = err
			return
		}
		c.clientTimeout = timeout

		if c.httpClient == nil {
			aClient, err := c.newHTTPClient()
			if err != nil {
				c.initErr = err
				return
			}
			c.httpClient = aClient
			c.shouldInitTelemetry = !c.noTelemetry
		}
	})

	if c.initErr != nil {
		return nil, c.initErr
	}
	return c.httpClient, nil
}

// ensureHTTPClient returns the configured *http.Client, running one-time
// cluster info and MCP version telemetry on the first request for default clients.
func (c *Client) ensureHTTPClient(ctx context.Context) (*http.Client, error) {
	aClient, err := c.ensureHTTPClientOnly()
	if err != nil {
		return nil, err
	}

	if c.shouldInitTelemetry {
		c.telemetryOnce.Do(func() {
			remote, err := c.fetchClusterInfo(ctx, aClient)
			if err != nil {
				return
			}
			c.setRemote(remote)
			if err := c.sendMcpVersionWithClient(ctx, aClient, remote); err != nil {
				slog.Error("failed to send mcp version", slog.Any("error", err))
			}
		})
	}

	return aClient, nil
}

func (c *Client) setRemote(r ontap.Remote) {
	c.remoteMu.Lock()
	defer c.remoteMu.Unlock()
	c.remote = r
}

func (c *Client) fetchClusterInfo(ctx context.Context, aClient *http.Client) (ontap.Remote, error) {
	var cluster ontap.Cluster

	builder := c.baseRequestBuilder("/api/cluster?fields=*", nil, nil).
		ToJSON(&cluster)

	if err := c.executeWithClient(ctx, aClient, builder); err != nil {
		return ontap.Remote{}, err
	}

	r := ontap.Remote{
		Name:            cluster.Name,
		UUID:            cluster.UUID,
		Version:         cluster.Version,
		IsSanOptimized:  cluster.SanOptimized,
		IsDisaggregated: cluster.Disaggregated,
		IsClustered:     true,
		HasREST:         true,
		Model:           ontap.CDOT,
	}

	if r.IsDisaggregated && r.IsSanOptimized {
		r.Model = ontap.ASAr2
	} else if r.IsDisaggregated && !r.IsSanOptimized {
		r.Model = ontap.AFX
	}

	return r, nil
}

func (c *Client) GetClusterInfo(ctx context.Context) (ontap.Remote, error) {
	aClient, err := c.ensureHTTPClientOnly()
	if err != nil {
		return ontap.Remote{}, err
	}

	r, err := c.fetchClusterInfo(ctx, aClient)
	if err != nil {
		return ontap.Remote{}, err
	}

	c.setRemote(r)
	if c.shouldInitTelemetry {
		c.telemetryOnce.Do(func() {
			if err := c.sendMcpVersionWithClient(ctx, aClient, r); err != nil {
				slog.Error("failed to send mcp version", slog.Any("error", err))
			}
		})
	}

	return r, nil
}

// baseRequestBuilder creates a request builder with common configuration:
// - Base URL with poller address
// - Response headers copying
// - Status code validator
// - ONTAP error validator
func (c *Client) baseRequestBuilder(endpoint string, statusCode *int, responseHeaders http.Header) *requests.Builder {
	builder := requests.
		URL(`https://` + c.poller.Addr + endpoint)

	if responseHeaders != nil {
		builder = builder.CopyHeaders(responseHeaders)
	}

	return builder.
		AddValidator(func(response *http.Response) error {
			if statusCode != nil {
				*statusCode = response.StatusCode
			}
			return nil
		}).
		UserAgent("ontap-mcp/" + version.Info()).
		AddValidator(ontapValidator)
}

// buildAndExecuteRequest ensures the HTTP client is initialized, attaches
// authentication credentials and request timeout, and executes the request.
func (c *Client) buildAndExecuteRequest(ctx context.Context, builder *requests.Builder) error {
	aClient, err := c.ensureHTTPClient(ctx)
	if err != nil {
		return err
	}
	return c.executeWithClient(ctx, aClient, builder)
}

func (c *Client) executeWithClient(ctx context.Context, aClient *http.Client, builder *requests.Builder) error {
	if c.clientTimeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, c.clientTimeout)
		defer cancel()
	}

	creds, err := c.getAuth(ctx)
	if err != nil {
		return err
	}

	builder = builder.Client(aClient)
	if creds.AuthToken != "" {
		builder = builder.Bearer(creds.AuthToken)
	} else {
		builder = builder.BasicAuth(creds.Username, creds.Password)
	}

	return builder.Fetch(ctx)
}

// getAuth returns the appropriate authentication credentials
// Priority: credentials_script > credentials_file > inline config
func (c *Client) getAuth(ctx context.Context) (credentials, error) {
	// If credentials_script is configured, use it
	if c.poller.CredentialsScript.Path != "" {
		return c.getScriptCredentials(ctx)
	}

	// If credentials_file is configured, use it
	if c.poller.CredentialsFile != "" {
		return c.getFileCredentials()
	}

	// Use inline config credentials
	return credentials{
		Username:  c.poller.Username,
		Password:  c.poller.Password,
		AuthToken: "",
	}, nil
}

// getFileCredentials fetches credentials from the configured file
func (c *Client) getFileCredentials() (credentials, error) {
	resolvedPath := config.ResolvePath(c.poller.CredentialsFile, c.poller.ConfigDir)
	username, password, err := loadCredentialsFile(resolvedPath, c.poller.Name)
	if err != nil {
		return credentials{}, err
	}

	// If username is not in the file, use the one from the main config
	if username == "" && c.poller.Username != "" {
		username = c.poller.Username
	}

	return credentials{
		Username:  username,
		Password:  password,
		AuthToken: "",
	}, nil
}

// getScriptCredentials fetches credentials from the configured script
func (c *Client) getScriptCredentials(ctx context.Context) (credentials, error) {
	schedule := parseSchedule(c.poller.CredentialsScript.Schedule)

	// Fast path when cache is still valid
	if !c.credCache.shouldRefreshCredentials(schedule) {
		return c.credCache.getCredentials(), nil
	}

	// Serialize refreshes when caching is enabled so concurrent cold-start
	// requests share a single script invocation.
	if schedule > 0 {
		c.credRefreshMu.Lock()
		defer c.credRefreshMu.Unlock()
		if !c.credCache.shouldRefreshCredentials(schedule) {
			return c.credCache.getCredentials(), nil
		}
	}

	// Execute the script to get new credentials
	response, err := executeCredentialsScript(ctx, c.poller)
	if err != nil {
		return credentials{}, err
	}

	// Determine username: use script response if provided, otherwise use config
	username := response.Username
	if username == "" && c.poller.Username != "" {
		username = c.poller.Username
	}

	// Update cache
	c.credCache.updateCache(username, response.Password, response.AuthToken)

	return credentials{
		Username:  username,
		Password:  response.Password,
		AuthToken: response.AuthToken,
	}, nil
}

// supportsMcpVersionTag reports whether the ONTAP version is 9.11.1 or later,
// which supports the ontapMcpTag telemetry query parameter.
func supportsMcpVersionTag(v ontap.Version) bool {
	if v.Generation != 9 {
		return v.Generation > 9
	}
	if v.Major != 11 {
		return v.Major > 11
	}
	return v.Minor >= 1
}

func (c *Client) sendMcpVersionWithClient(ctx context.Context, aClient *http.Client, remote ontap.Remote) error {
	if c.noTelemetry || !remote.HasREST {
		return nil
	}

	if !supportsMcpVersionTag(remote.Version) {
		return nil
	}

	// Send the ontapMcpTag to the ONTAP cluster including the OS name, sha1(hostname), and ONTAP-MCP version
	osName := runtime.GOOS
	hostname, _ := os.Hostname()
	sha1Hostname := sha1Sum(hostname)

	fields := []string{osName, sha1Hostname, version.VERSION}

	u := `/api/cluster?ignore_unknown_fields=true&fields=` + "ontapMcpTag," + strings.Join(fields, ",")

	var statusCode int
	builder := c.baseRequestBuilder(u, &statusCode, nil)
	return c.executeWithClient(ctx, aClient, builder)
}

func sha1Sum(s string) string {
	hash := sha1.New() //nolint:gosec // using sha1 for a hash, not a security risk
	hash.Write([]byte(s))
	return hex.EncodeToString(hash.Sum(nil))
}

type paginatedResponse struct {
	Records    []json.RawMessage `json:"records"`
	NumRecords int               `json:"num_records"`
	Links      *struct {
		Next *struct {
			Href string `json:"href"`
		} `json:"next"`
	} `json:"_links"`
}

const defaultPageSize = 500

func (c *Client) GenericGet(ctx context.Context, path string, params url.Values, maxRecords int) (json.RawMessage, error) {
	pageSize := defaultPageSize
	if maxRecords > 0 && maxRecords < pageSize {
		pageSize = maxRecords
	}

	if params == nil {
		params = url.Values{}
	}
	if params.Get("max_records") == "" {
		params.Set("max_records", strconv.Itoa(pageSize))
	}

	nextURL := "/api" + path
	if len(params) > 0 {
		nextURL += "?" + params.Encode()
	}

	var allRecords []json.RawMessage
	prevURL := ""

	for {
		var buf bytes.Buffer
		builder := c.baseRequestBuilder(nextURL, nil, nil).
			ToBytesBuffer(&buf)
		if err := c.buildAndExecuteRequest(ctx, builder); err != nil {
			return nil, err
		}

		var page paginatedResponse
		if err := json.Unmarshal(buf.Bytes(), &page); err != nil {
			return nil, fmt.Errorf("failed to decode ONTAP response from %s: %w", nextURL, err)
		}
		if page.Records == nil {
			return buf.Bytes(), nil
		}

		allRecords = append(allRecords, page.Records...)

		if maxRecords > 0 && len(allRecords) >= maxRecords {
			allRecords = allRecords[:maxRecords]
			break
		}

		if page.Links == nil || page.Links.Next == nil || page.Links.Next.Href == "" {
			break
		}

		nextURL = page.Links.Next.Href
		if !strings.HasPrefix(nextURL, "/api") {
			nextURL = "/api" + nextURL
		}
		if nextURL == prevURL {
			break
		}
		prevURL = nextURL
	}

	result := struct {
		Records    []json.RawMessage `json:"records"`
		NumRecords int               `json:"num_records"`
	}{
		Records:    allRecords,
		NumRecords: len(allRecords),
	}
	return json.Marshal(result)
}

func (c *Client) FetchSwagger() ([]byte, error) {
	var buf bytes.Buffer
	builder := c.baseRequestBuilder("/docs/api/swagger.yaml", nil, nil).
		ToBytesBuffer(&buf)
	if err := c.buildAndExecuteRequest(context.Background(), builder); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
