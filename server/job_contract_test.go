package server

import (
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/netapp/ontap-mcp/assert"
	"github.com/netapp/ontap-mcp/config"
)

func connectTestApp(t *testing.T, app *App) *mcp.ClientSession {
	t.Helper()
	ctx := t.Context()
	serverTransport, clientTransport := mcp.NewInMemoryTransports()
	ss, err := app.createMCPServer().Connect(ctx, serverTransport, nil)
	if err != nil {
		t.Fatalf("server connect: %v", err)
	}
	t.Cleanup(func() { _ = ss.Close() })

	client := mcp.NewClient(&mcp.Implementation{Name: "contract-test", Version: "test"}, nil)
	cs, err := client.Connect(ctx, clientTransport, nil)
	if err != nil {
		t.Fatalf("client connect: %v", err)
	}
	t.Cleanup(func() { _ = cs.Close() })
	return cs
}

func TestGetJobContract(t *testing.T) {
	const jobUUID = "a1b2c3d4-e5f6-7890-abcd-ef1234567890"

	tests := []struct {
		name     string
		args     map[string]any
		ontap    []exchange
		want     *GetJobResponse
		wantText string
	}{
		{
			name: "running job",
			args: map[string]any{"cluster_name": contractCluster, "job_uuid": jobUUID},
			ontap: []exchange{
				{
					method: http.MethodGet,
					path:   "/api/cluster/jobs/" + jobUUID,
					resp:   `{"uuid":"` + jobUUID + `","description":"POST /api/storage/volumes","state":"running","message":"Creating volume","svm":{"name":"vs1","uuid":"svm-1"}}`,
				},
			},
			want: &GetJobResponse{
				UUID:        jobUUID,
				Description: "POST /api/storage/volumes",
				State:       "running",
				Message:     "Creating volume",
				SVM:         &JobSVM{Name: "vs1", UUID: "svm-1"},
			},
		},
		{
			name: "failed job includes error details",
			args: map[string]any{"cluster_name": contractCluster, "job_uuid": jobUUID},
			ontap: []exchange{
				{
					method: http.MethodGet,
					path:   "/api/cluster/jobs/" + jobUUID,
					resp:   `{"uuid":"` + jobUUID + `","description":"POST /api/storage/volumes","state":"failure","message":"Duplicate volume name","code":917536,"error":{"code":"917536","message":"Duplicate volume name"}}`,
				},
			},
			want: &GetJobResponse{
				UUID:        jobUUID,
				Description: "POST /api/storage/volumes",
				State:       "failure",
				Message:     "Duplicate volume name",
				Code:        917536,
				Error:       &JobError{Code: "917536", Message: "Duplicate volume name"},
			},
		},
		{
			name:     "missing cluster_name",
			args:     map[string]any{"cluster_name": "", "job_uuid": jobUUID},
			wantText: "cluster_name is required",
		},
		{
			name:     "missing job_uuid",
			args:     map[string]any{"cluster_name": contractCluster, "job_uuid": ""},
			wantText: "job_uuid is required",
		},
		{
			name:     "unknown cluster",
			args:     map[string]any{"cluster_name": "nope", "job_uuid": jobUUID},
			wantText: "cluster nope not found",
		},
		{
			name: "job not found surfaces ONTAP 404",
			args: map[string]any{"cluster_name": contractCluster, "job_uuid": jobUUID},
			ontap: []exchange{
				{
					method: http.MethodGet,
					path:   "/api/cluster/jobs/" + jobUUID,
					status: http.StatusNotFound,
					resp:   `{"error":{"message":"entry doesn't exist","code":"4"}}`,
				},
			},
			wantText: "entry doesn't exist",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cs := newContractSession(t, "multiplex", tt.ontap)
			text, isErr := callTool(t, cs, "get_job", tt.args)
			assert.Equal(t, isErr, tt.want == nil)
			if tt.want == nil {
				if !strings.Contains(text, tt.wantText) {
					t.Errorf("tool output %q does not contain %q", text, tt.wantText)
				}
				return
			}
			var got GetJobResponse
			if err := json.Unmarshal([]byte(text), &got); err != nil {
				t.Fatalf("decoding tool output %q: %v", text, err)
			}
			assert.Equal(t, got, *tt.want)
		})
	}
}

func TestGetJobAvailableInReadOnlyMode(t *testing.T) {
	const jobUUID = "readonly-job-uuid"

	ts := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/api/cluster/jobs/"+jobUUID {
			_, _ = fmt.Fprintf(w, `{"uuid":%q,"state":"success","message":"Complete"}`, jobUUID)
			return
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(ts.Close)

	pool := x509.NewCertPool()
	pool.AddCert(ts.Certificate())
	httpClient := &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12}}}
	t.Cleanup(httpClient.CloseIdleConnections)

	cfg := &config.ONTAP{
		Pollers: map[string]*config.Poller{
			contractCluster: {Name: contractCluster, Addr: ts.Listener.Addr().String(), Username: contractUser, Password: contractPassword},
		},
		PollersOrdered: []string{contractCluster},
	}
	app, err := NewApp(cfg, Options{ReadOnly: true, ToolMode: "multiplex", TestHTTPClient: httpClient}, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatalf("NewApp: %v", err)
	}

	cs := connectTestApp(t, app)
	toolsRes, err := cs.ListTools(t.Context(), nil)
	if err != nil {
		t.Fatalf("ListTools: %v", err)
	}
	foundGetJob := false
	for _, tl := range toolsRes.Tools {
		if tl.Name == "get_job" {
			foundGetJob = true
		}
		if tl.Name == "create_volume" {
			t.Fatal("mutating tool create_volume should not be registered in read-only mode")
		}
	}
	if !foundGetJob {
		t.Fatal("expected get_job to be registered in read-only mode")
	}

	text, isErr := callTool(t, cs, "get_job", map[string]any{"cluster_name": contractCluster, "job_uuid": jobUUID})
	assert.False(t, isErr)
	var got GetJobResponse
	assert.Nil(t, json.Unmarshal([]byte(text), &got))
	assert.Equal(t, got.UUID, jobUUID)
	assert.Equal(t, got.State, "success")
}

func TestCreateVolumeJobTimeoutAndFollowUpGetJob(t *testing.T) {
	const jobUUID = "slow-vol-job-123"
	var completed atomic.Bool

	ts := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/storage/volumes":
			w.WriteHeader(http.StatusAccepted)
			_, _ = fmt.Fprintf(w, `{"job":{"uuid":%q}}`, jobUUID)
		case r.Method == http.MethodGet && r.URL.Path == "/api/cluster/jobs/"+jobUUID:
			if completed.Load() {
				_, _ = fmt.Fprintf(w, `{"uuid":%q,"state":"success","message":"Complete","description":"POST /api/storage/volumes"}`, jobUUID)
			} else {
				_, _ = fmt.Fprintf(w, `{"uuid":%q,"state":"running","message":"Creating volume","description":"POST /api/storage/volumes"}`, jobUUID)
			}
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(ts.Close)

	pool := x509.NewCertPool()
	pool.AddCert(ts.Certificate())
	httpClient := &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12}}}
	t.Cleanup(httpClient.CloseIdleConnections)

	cfg := &config.ONTAP{
		Pollers: map[string]*config.Poller{
			contractCluster: {Name: contractCluster, Addr: ts.Listener.Addr().String(), Username: contractUser, Password: contractPassword},
		},
		PollersOrdered: []string{contractCluster},
	}
	app, err := NewApp(cfg, Options{
		ToolMode:        "multiplex",
		JobTimeout:      60 * time.Millisecond,
		JobPollInterval: 10 * time.Millisecond,
		TestHTTPClient:  httpClient,
	}, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatalf("NewApp: %v", err)
	}

	cs := connectTestApp(t, app)
	text, isErr := callTool(t, cs, "create_volume", map[string]any{
		"cluster_name":   contractCluster,
		"svm_name":       "vs1",
		"volume_name":    "vol_slow",
		"aggregate_name": "aggr1",
		"size":           "1GB",
	})
	assert.True(t, isErr)
	assert.Contains(t, text, jobUUID)
	assert.Contains(t, text, "running")
	assert.Contains(t, text, "get_job")

	// Mark job complete on fake ONTAP and inspect it via get_job.
	completed.Store(true)
	jobText, jobIsErr := callTool(t, cs, "get_job", map[string]any{
		"cluster_name": contractCluster,
		"job_uuid":     jobUUID,
	})
	assert.False(t, jobIsErr)
	var got GetJobResponse
	assert.Nil(t, json.Unmarshal([]byte(jobText), &got))
	assert.Equal(t, got.UUID, jobUUID)
	assert.Equal(t, got.State, "success")
}

func TestApp_ProductionTransportClientReuseCACertTelemetryAndCredentialScript(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("bash not available")
	}

	var clusterInfoCalls atomic.Int32
	var telemetryCalls atomic.Int32
	var volumeCalls atomic.Int32

	ts := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, pass, ok := r.BasicAuth()
		if !ok || user != "scriptuser1" || pass != "scriptpass1" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":{"message":"unauthorized","code":"6"}}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		fields := r.URL.Query().Get("fields")
		switch {
		case r.URL.Path == "/api/cluster" && fields == "*":
			clusterInfoCalls.Add(1)
			_, _ = w.Write([]byte(`{"name":"prod-c1","uuid":"u1","version":{"generation":9,"major":13,"minor":0}}`))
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

	cfgDir := t.TempDir()
	workDir := t.TempDir()
	t.Chdir(workDir)

	caPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: ts.Certificate().Raw})
	if err := os.WriteFile(filepath.Join(cfgDir, "cluster-ca.pem"), caPEM, 0o600); err != nil {
		t.Fatalf("write cluster-ca.pem: %v", err)
	}

	counterFile := filepath.Join(cfgDir, "script-count.txt")
	scriptPath := filepath.Join(cfgDir, "creds.sh")
	script := fmt.Sprintf(`#!/usr/bin/env bash
count=0
if [ -f %q ]; then
  count=$(cat %q)
fi
count=$((count + 1))
echo "$count" > %q
echo "username: scriptuser$count"
echo "password: scriptpass$count"
`, counterFile, counterFile, counterFile)
	//nolint:gosec // G306: Script needs to be executable
	if err := os.WriteFile(scriptPath, []byte(script), 0o700); err != nil {
		t.Fatalf("write creds.sh: %v", err)
	}

	ontapYAML := fmt.Sprintf(`
Pollers:
  prod:
    addr: %q
    ca_cert: cluster-ca.pem
    credentials_script:
      path: %q
`, ts.Listener.Addr().String(), scriptPath)
	ontapPath := filepath.Join(cfgDir, "ontap.yaml")
	if err := os.WriteFile(ontapPath, []byte(ontapYAML), 0o600); err != nil {
		t.Fatalf("write ontap.yaml: %v", err)
	}

	cfg, err := config.ReadConfig(ontapPath)
	if err != nil {
		t.Fatalf("ReadConfig: %v", err)
	}

	app, err := NewApp(cfg, Options{ToolMode: "multiplex"}, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatalf("NewApp: %v", err)
	}
	t.Cleanup(app.CloseIdleConnections)

	cs := connectTestApp(t, app)

	// Make 3 tool calls; because rest.Client is reused on App (Q1) and empty
	// credentials_script.schedule defaults to 24h (Q13), the script, cluster init,
	// and 9.13.0 telemetry (Q12) must each execute only once, all verified via ca_cert (Q3).
	for i := range 3 {
		text, isErr := callTool(t, cs, "ontap_get", map[string]any{
			"cluster_name": "prod",
			"path":         "/storage/volumes",
			"fields":       "name",
		})
		if isErr {
			t.Fatalf("call #%d failed: %s", i+1, text)
		}
		assert.Contains(t, text, "vol1")
	}

	if got := volumeCalls.Load(); got != 3 {
		t.Errorf("volume calls = %d, want 3", got)
	}
	if got := telemetryCalls.Load(); got != 1 {
		t.Errorf("telemetry calls = %d, want 1 (9.13.0 must send telemetry once)", got)
	}
	if got := clusterInfoCalls.Load(); got != 1 {
		t.Errorf("cluster info calls = %d, want 1", got)
	}

	rawCount, err := os.ReadFile(counterFile)
	if err != nil {
		t.Fatalf("read script counter: %v", err)
	}
	if strings.TrimSpace(string(rawCount)) != "1" {
		t.Fatalf("credentials_script ran %s times, want 1", strings.TrimSpace(string(rawCount)))
	}
}

func TestApp_NoTelemetryEndToEnd(t *testing.T) {
	var telemetryCalls atomic.Int32
	var volumeCalls atomic.Int32

	ts := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fields := r.URL.Query().Get("fields")
		switch {
		case r.URL.Path == "/api/cluster" && fields == "*":
			_, _ = w.Write([]byte(`{"name":"prod-c2","uuid":"u2","version":{"generation":9,"major":13,"minor":0}}`))
		case r.URL.Path == "/api/cluster" && strings.HasPrefix(fields, "ontapMcpTag,"):
			telemetryCalls.Add(1)
			_, _ = w.Write([]byte(`{}`))
		case r.URL.Path == "/api/storage/volumes":
			volumeCalls.Add(1)
			_, _ = w.Write([]byte(`{"records":[{"name":"vol2"}],"num_records":1}`))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(ts.Close)

	cfgDir := t.TempDir()
	caPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: ts.Certificate().Raw})
	caPath := filepath.Join(cfgDir, "ca.pem")
	if err := os.WriteFile(caPath, caPEM, 0o600); err != nil {
		t.Fatalf("write ca.pem: %v", err)
	}

	cfg := &config.ONTAP{
		NoTelemetry: true,
		Pollers: map[string]*config.Poller{
			"prod2": {
				Name:       "prod2",
				Addr:       ts.Listener.Addr().String(),
				Username:   contractUser,
				Password:   contractPassword,
				CaCertPath: caPath,
			},
		},
		PollersOrdered: []string{"prod2"},
	}

	app, err := NewApp(cfg, Options{ToolMode: "multiplex"}, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatalf("NewApp: %v", err)
	}
	t.Cleanup(app.CloseIdleConnections)

	cs := connectTestApp(t, app)
	text, isErr := callTool(t, cs, "ontap_get", map[string]any{
		"cluster_name": "prod2",
		"path":         "/storage/volumes",
		"fields":       "name",
	})
	assert.False(t, isErr)
	assert.Contains(t, text, "vol2")
	assert.Equal(t, volumeCalls.Load(), int32(1))
	assert.Equal(t, telemetryCalls.Load(), int32(0))
}
