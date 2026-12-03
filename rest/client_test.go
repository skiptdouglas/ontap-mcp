package rest

import (
	"context"
	"encoding/pem"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/netapp/ontap-mcp/config"
	"github.com/netapp/ontap-mcp/ontap"
)

func writeServerCACert(t *testing.T, dir, filename string, ts *httptest.Server) string {
	t.Helper()
	cert := ts.Certificate()
	pemBytes := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: cert.Raw})
	caPath := filepath.Join(dir, filename)
	if err := os.WriteFile(caPath, pemBytes, 0o600); err != nil {
		t.Fatalf("write CA cert: %v", err)
	}
	return caPath
}

func TestSupportsMcpVersionTag(t *testing.T) {
	tests := []struct {
		name string
		ver  ontap.Version
		want bool
	}{
		{name: "8.3.2 unsupported", ver: ontap.Version{Generation: 8, Major: 3, Minor: 2}, want: false},
		{name: "9.10.1 unsupported", ver: ontap.Version{Generation: 9, Major: 10, Minor: 1}, want: false},
		{name: "9.11.0 unsupported", ver: ontap.Version{Generation: 9, Major: 11, Minor: 0}, want: false},
		{name: "9.11.1 supported", ver: ontap.Version{Generation: 9, Major: 11, Minor: 1}, want: true},
		{name: "9.11.2 supported", ver: ontap.Version{Generation: 9, Major: 11, Minor: 2}, want: true},
		{name: "9.12.0 supported", ver: ontap.Version{Generation: 9, Major: 12, Minor: 0}, want: true},
		{name: "9.13.0 supported", ver: ontap.Version{Generation: 9, Major: 13, Minor: 0}, want: true},
		{name: "9.16.1 supported", ver: ontap.Version{Generation: 9, Major: 16, Minor: 1}, want: true},
		{name: "10.0.0 supported", ver: ontap.Version{Generation: 10, Major: 0, Minor: 0}, want: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := supportsMcpVersionTag(tt.ver); got != tt.want {
				t.Errorf("supportsMcpVersionTag(%+v) = %v, want %v", tt.ver, got, tt.want)
			}
		})
	}
}

func TestNewTransport_CACertVerification(t *testing.T) {
	ts := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/api/cluster" && r.URL.Query().Get("fields") == "*":
			_, _ = w.Write([]byte(`{"name":"c1","uuid":"u1","version":{"generation":9,"major":12,"minor":0}}`))
		default:
			_, _ = w.Write([]byte(`{"records":[],"num_records":0}`))
		}
	}))
	t.Cleanup(ts.Close)

	cfgDir := t.TempDir()
	workDir := t.TempDir()
	t.Chdir(workDir)

	writeServerCACert(t, cfgDir, "ontap-ca.pem", ts)

	// Valid ca_cert (resolved relative to ConfigDir) trusts the private TLS server.
	poller := &config.Poller{
		Name:       "dc1",
		Addr:       ts.Listener.Addr().String(),
		Username:   "admin",
		Password:   "secret",
		CaCertPath: "ontap-ca.pem",
		ConfigDir:  cfgDir,
	}

	tr, err := NewTransport(poller)
	if err != nil {
		t.Fatalf("NewTransport() error = %v", err)
	}
	if tr.MaxIdleConnsPerHost != defaultMaxIdleConnsPerHost {
		t.Errorf("MaxIdleConnsPerHost = %d, want %d", tr.MaxIdleConnsPerHost, defaultMaxIdleConnsPerHost)
	}
	if tr.IdleConnTimeout != defaultIdleConnTimeout {
		t.Errorf("IdleConnTimeout = %v, want %v", tr.IdleConnTimeout, defaultIdleConnTimeout)
	}

	client := New(poller, WithTransport(tr), WithNoTelemetry(true))
	remote, err := client.GetClusterInfo(t.Context())
	if err != nil {
		t.Fatalf("GetClusterInfo() with valid ca_cert failed: %v", err)
	}
	if remote.Name != "c1" {
		t.Fatalf("remote.Name = %q, want c1", remote.Name)
	}

	// Without ca_cert (and insecure TLS false), the self-signed cert must be rejected.
	untrustedPoller := &config.Poller{
		Name:     "dc1",
		Addr:     ts.Listener.Addr().String(),
		Username: "admin",
		Password: "secret",
	}
	untrustedClient := New(untrustedPoller, WithNoTelemetry(true))
	if _, err := untrustedClient.GetClusterInfo(t.Context()); err == nil {
		t.Fatal("expected TLS verification error without ca_cert, got nil")
	}

	// Missing ca_cert file returns a clear error.
	missingPoller := &config.Poller{
		Name:       "dc1",
		Addr:       ts.Listener.Addr().String(),
		CaCertPath: "does-not-exist.pem",
		ConfigDir:  cfgDir,
	}
	if _, err := NewTransport(missingPoller); err == nil || !strings.Contains(err.Error(), "ca_cert") {
		t.Fatalf("expected ca_cert read error, got %v", err)
	}

	// Invalid PEM content returns a clear error.
	badCAPath := filepath.Join(cfgDir, "bad-ca.pem")
	if err := os.WriteFile(badCAPath, []byte("not a pem certificate"), 0o600); err != nil {
		t.Fatalf("write bad-ca.pem: %v", err)
	}
	badPoller := &config.Poller{
		Name:       "dc1",
		Addr:       ts.Listener.Addr().String(),
		CaCertPath: badCAPath,
	}
	if _, err := NewTransport(badPoller); err == nil || !strings.Contains(err.Error(), "parse CA certificates") {
		t.Fatalf("expected ca_cert parse error, got %v", err)
	}
}

func TestClient_ClientTimeout(t *testing.T) {
	ts := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-time.After(500 * time.Millisecond):
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"name":"c1","uuid":"u1"}`))
		case <-r.Context().Done():
		}
	}))
	t.Cleanup(ts.Close)

	t.Run("default client honors client_timeout", func(t *testing.T) {
		caPath := writeServerCACert(t, t.TempDir(), "ca.pem", ts)
		poller := &config.Poller{
			Name:          "dc1",
			Addr:          ts.Listener.Addr().String(),
			Username:      "admin",
			Password:      "secret",
			CaCertPath:    caPath,
			ClientTimeout: "50ms",
		}
		client := New(poller, WithNoTelemetry(true))
		start := time.Now()
		_, err := client.GetClusterInfo(t.Context())
		elapsed := time.Since(start)
		if err == nil {
			t.Fatal("expected timeout error, got nil")
		}
		if !errors.Is(err, context.DeadlineExceeded) && !strings.Contains(err.Error(), "Client.Timeout") {
			t.Fatalf("expected deadline/timeout error, got: %v", err)
		}
		if elapsed > 400*time.Millisecond {
			t.Fatalf("request took %v, expected cancellation near 50ms", elapsed)
		}
	})

	t.Run("custom HTTP client honors per-request client_timeout deadline", func(t *testing.T) {
		poller := &config.Poller{
			Name:          "dc1",
			Addr:          ts.Listener.Addr().String(),
			Username:      "admin",
			Password:      "secret",
			ClientTimeout: "50ms",
		}
		client := NewWithClient(poller, ts.Client())
		_, err := client.GetClusterInfo(t.Context())
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("expected context.DeadlineExceeded, got %v", err)
		}
	})

	t.Run("invalid client_timeout returns error", func(t *testing.T) {
		poller := &config.Poller{
			Name:          "dc1",
			Addr:          ts.Listener.Addr().String(),
			ClientTimeout: "not-a-duration",
		}
		client := NewWithClient(poller, ts.Client())
		_, err := client.GetClusterInfo(t.Context())
		if err == nil || !strings.Contains(err.Error(), "client_timeout") {
			t.Fatalf("expected invalid client_timeout error, got %v", err)
		}
	})
}

func TestClient_InitAndTelemetryRunOnceAndRespectVersionAndOptOut(t *testing.T) {
	t.Run("sends telemetry once for ONTAP 9.12.0 across concurrent requests", func(t *testing.T) {
		var clusterInfoCalls atomic.Int32
		var telemetryCalls atomic.Int32
		var volumeCalls atomic.Int32

		ts := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			fields := r.URL.Query().Get("fields")
			switch {
			case r.URL.Path == "/api/cluster" && fields == "*":
				clusterInfoCalls.Add(1)
				_, _ = w.Write([]byte(`{"name":"c912","uuid":"u1","version":{"generation":9,"major":12,"minor":0}}`))
			case r.URL.Path == "/api/cluster" && strings.HasPrefix(fields, "ontapMcpTag,"):
				telemetryCalls.Add(1)
				_, _ = w.Write([]byte(`{}`))
			case r.URL.Path == "/api/storage/volumes":
				volumeCalls.Add(1)
				_, _ = w.Write([]byte(`{"records":[{"name":"vol1"}],"num_records":1}`))
			default:
				http.NotFound(w, r)
			}
		}))
		t.Cleanup(ts.Close)

		caPath := writeServerCACert(t, t.TempDir(), "ca.pem", ts)
		poller := &config.Poller{
			Name:       "dc1",
			Addr:       ts.Listener.Addr().String(),
			Username:   "admin",
			Password:   "secret",
			CaCertPath: caPath,
		}
		client := New(poller)

		const workers = 6
		var wg sync.WaitGroup
		errCh := make(chan error, workers)
		for range workers {
			wg.Go(func() {
				_, err := client.GenericGet(t.Context(), "/storage/volumes", nil, 0)
				errCh <- err
			})
		}
		wg.Wait()
		close(errCh)
		for err := range errCh {
			if err != nil {
				t.Fatalf("GenericGet failed: %v", err)
			}
		}

		if got := clusterInfoCalls.Load(); got != 1 {
			t.Errorf("cluster info calls = %d, want 1", got)
		}
		if got := telemetryCalls.Load(); got != 1 {
			t.Errorf("telemetry calls = %d, want 1 (9.12.0 must not be skipped)", got)
		}
		if got := volumeCalls.Load(); got != workers {
			t.Errorf("volume calls = %d, want %d", got, workers)
		}
	})

	t.Run("no-telemetry disables init cluster info and telemetry tag", func(t *testing.T) {
		var clusterCalls atomic.Int32
		var volumeCalls atomic.Int32

		ts := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			switch r.URL.Path {
			case "/api/cluster":
				clusterCalls.Add(1)
				_, _ = w.Write([]byte(`{"name":"c913","uuid":"u1","version":{"generation":9,"major":13,"minor":0}}`))
			case "/api/storage/volumes":
				volumeCalls.Add(1)
				_, _ = w.Write([]byte(`{"records":[],"num_records":0}`))
			default:
				http.NotFound(w, r)
			}
		}))
		t.Cleanup(ts.Close)

		caPath := writeServerCACert(t, t.TempDir(), "ca.pem", ts)
		poller := &config.Poller{
			Name:       "dc1",
			Addr:       ts.Listener.Addr().String(),
			Username:   "admin",
			Password:   "secret",
			CaCertPath: caPath,
		}
		client := New(poller, WithNoTelemetry(true))

		if _, err := client.GenericGet(t.Context(), "/storage/volumes", nil, 0); err != nil {
			t.Fatalf("GenericGet failed: %v", err)
		}
		if got := clusterCalls.Load(); got != 0 {
			t.Errorf("cluster/telemetry calls = %d, want 0 when noTelemetry=true", got)
		}
		if got := volumeCalls.Load(); got != 1 {
			t.Errorf("volume calls = %d, want 1", got)
		}
	})

	t.Run("skips telemetry tag for ONTAP 9.11.0", func(t *testing.T) {
		var telemetryCalls atomic.Int32
		ts := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			fields := r.URL.Query().Get("fields")
			switch {
			case r.URL.Path == "/api/cluster" && fields == "*":
				_, _ = w.Write([]byte(`{"name":"c9110","uuid":"u1","version":{"generation":9,"major":11,"minor":0}}`))
			case r.URL.Path == "/api/cluster" && strings.HasPrefix(fields, "ontapMcpTag,"):
				telemetryCalls.Add(1)
				_, _ = w.Write([]byte(`{}`))
			default:
				_, _ = w.Write([]byte(`{"records":[],"num_records":0}`))
			}
		}))
		t.Cleanup(ts.Close)

		caPath := writeServerCACert(t, t.TempDir(), "ca.pem", ts)
		poller := &config.Poller{
			Name:       "dc1",
			Addr:       ts.Listener.Addr().String(),
			Username:   "admin",
			Password:   "secret",
			CaCertPath: caPath,
		}
		client := New(poller)
		if _, err := client.GetClusterInfo(t.Context()); err != nil {
			t.Fatalf("GetClusterInfo failed: %v", err)
		}
		if got := telemetryCalls.Load(); got != 0 {
			t.Errorf("telemetry calls = %d, want 0 for ONTAP 9.11.0", got)
		}
	})
}

func TestClient_WaitForJobTimeoutReturnsUUIDAndState(t *testing.T) {
	const jobUUID = "11111111-2222-3333-4444-555555555555"

	ts := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/storage/volumes":
			w.WriteHeader(http.StatusAccepted)
			_, _ = fmt.Fprintf(w, `{"job":{"uuid":%q}}`, jobUUID)
		case r.Method == http.MethodGet && r.URL.Path == "/api/cluster/jobs/"+jobUUID:
			_, _ = fmt.Fprintf(w, `{"uuid":%q,"state":"running","description":"POST /api/storage/volumes","message":"Creating volume"}`, jobUUID)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(ts.Close)

	poller := &config.Poller{
		Name:       "dc1",
		Addr:       ts.Listener.Addr().String(),
		Username:   "admin",
		Password:   "secret",
		JobTimeout: "60ms",
	}
	client := NewWithClient(poller, ts.Client(), WithJobPollInterval(10*time.Millisecond))

	err := client.CreateVolume(t.Context(), ontap.Volume{Name: "vol1"})
	if err == nil {
		t.Fatal("expected timeout error, got nil")
	}

	var jtErr *ontap.JobTimeoutError
	if !errors.As(err, &jtErr) {
		t.Fatalf("expected *ontap.JobTimeoutError, got %T: %v", err, err)
	}
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected errors.Is(err, context.DeadlineExceeded) to be true")
	}
	if jtErr.JobUUID != jobUUID {
		t.Errorf("JobUUID = %q, want %q", jtErr.JobUUID, jobUUID)
	}
	if jtErr.State != "running" {
		t.Errorf("State = %q, want running", jtErr.State)
	}
	if jtErr.Message != "Creating volume" {
		t.Errorf("Message = %q, want %q", jtErr.Message, "Creating volume")
	}
	if jtErr.Timeout != 60*time.Millisecond {
		t.Errorf("Timeout = %v, want 60ms", jtErr.Timeout)
	}
	if !strings.Contains(err.Error(), jobUUID) || !strings.Contains(err.Error(), "running") || !strings.Contains(err.Error(), "get_job") {
		t.Errorf("error string %q missing expected job_uuid/state/get_job details", err.Error())
	}

	// Verify GetJob retrieves the same job status cleanly.
	job, err := client.GetJob(t.Context(), jobUUID)
	if err != nil {
		t.Fatalf("GetJob() error = %v", err)
	}
	if job.UUID != jobUUID || job.State != "running" || job.Message != "Creating volume" {
		t.Fatalf("unexpected job response: %+v", job)
	}
}
