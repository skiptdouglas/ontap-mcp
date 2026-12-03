package server

import (
	"bytes"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/netapp/ontap-mcp/config"
	"github.com/netapp/ontap-mcp/rest"
)

func TestNewApp_CaseCollision(t *testing.T) {
	tests := []struct {
		name        string
		pollers     map[string]*config.Poller
		wantErr     bool
		errContains string
	}{
		{
			name: "no collision",
			pollers: map[string]*config.Poller{
				"DC1": {},
				"DC2": {},
			},
			wantErr: false,
		},
		{
			name: "identical names",
			pollers: map[string]*config.Poller{
				"dc1": {},
			},
			wantErr: false,
		},
		{
			name: "case collision upper vs lower",
			pollers: map[string]*config.Poller{
				"DC1": {},
				"dc1": {},
			},
			wantErr:     true,
			errContains: "differ only by case",
		},
		{
			name: "case collision mixed case",
			pollers: map[string]*config.Poller{
				"Cluster1": {},
				"CLUSTER1": {},
			},
			wantErr:     true,
			errContains: "differ only by case",
		},
	}

	logger := slog.Default()

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := &config.ONTAP{Pollers: tt.pollers}
			app, err := NewApp(cfg, Options{}, logger)
			if tt.wantErr {
				if err == nil {
					t.Fatal("expected error, got nil")
				}
				if tt.errContains != "" && !strings.Contains(err.Error(), tt.errContains) {
					t.Fatalf("error %q does not contain %q", err.Error(), tt.errContains)
				}
				if app != nil {
					t.Fatal("expected nil *App on error, got non-nil")
				}
			} else {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				if app == nil {
					t.Fatal("expected non-nil *App, got nil")
				}
			}
		})
	}
}

func TestNewApp_TLSValidation(t *testing.T) {
	tests := []struct {
		name        string
		tls         *config.TLS
		wantErr     bool
		errContains string
		wantCert    string
		wantKey     string
	}{
		{
			name: "no tls",
			tls:  nil,
		},
		{
			name:     "both set",
			tls:      &config.TLS{CertFile: "cert/admin-cert.pem", KeyFile: "cert/admin-key.pem"},
			wantCert: "cert/admin-cert.pem",
			wantKey:  "cert/admin-key.pem",
		},
		{
			name:     "both set with surrounding whitespace",
			tls:      &config.TLS{CertFile: "  cert/admin-cert.pem  ", KeyFile: "\tcert/admin-key.pem\n"},
			wantCert: "cert/admin-cert.pem",
			wantKey:  "cert/admin-key.pem",
		},
		{
			name:        "empty tls struct",
			tls:         &config.TLS{},
			wantErr:     true,
			errContains: "both cert_file and key_file",
		},
		{
			name:        "only cert file",
			tls:         &config.TLS{CertFile: "cert/admin-cert.pem"},
			wantErr:     true,
			errContains: "both cert_file and key_file",
		},
		{
			name:        "only key file",
			tls:         &config.TLS{KeyFile: "cert/admin-key.pem"},
			wantErr:     true,
			errContains: "both cert_file and key_file",
		},
		{
			name:        "key set but cert is whitespace only",
			tls:         &config.TLS{CertFile: "   ", KeyFile: "cert/admin-key.pem"},
			wantErr:     true,
			errContains: "both cert_file and key_file",
		},
	}

	logger := slog.Default()

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := &config.ONTAP{TLS: tt.tls}
			app, err := NewApp(cfg, Options{}, logger)
			if tt.wantErr {
				if err == nil {
					t.Fatal("expected error, got nil")
				}
				if tt.errContains != "" && !strings.Contains(err.Error(), tt.errContains) {
					t.Fatalf("error %q does not contain %q", err.Error(), tt.errContains)
				}
				if app != nil {
					t.Fatal("expected nil *App on error, got non-nil")
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if app == nil {
				t.Fatal("expected non-nil *App, got nil")
			}
			if app.certFile != tt.wantCert {
				t.Fatalf("CertFile = %q, want %q", app.certFile, tt.wantCert)
			}
			if app.keyFile != tt.wantKey {
				t.Fatalf("KeyFile = %q, want %q", app.keyFile, tt.wantKey)
			}
		})
	}
}

func TestNewApp_InsecureTLSWarning(t *testing.T) {
	insecureTrue := true
	insecureFalse := false

	var logBuf bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logBuf, &slog.HandlerOptions{Level: slog.LevelWarn}))

	cfg := &config.ONTAP{
		Pollers: map[string]*config.Poller{
			"insecure-cluster": {Name: "insecure-cluster", Addr: "10.0.0.1", UseInsecureTLS: &insecureTrue},
			"secure-cluster":   {Name: "secure-cluster", Addr: "10.0.0.2", UseInsecureTLS: &insecureFalse},
			"default-cluster":  {Name: "default-cluster", Addr: "10.0.0.3"},
		},
	}

	app, err := NewApp(cfg, Options{}, logger)
	if err != nil {
		t.Fatalf("NewApp() error = %v", err)
	}
	if app == nil {
		t.Fatal("expected non-nil App")
	}

	logged := logBuf.String()
	if !strings.Contains(logged, "use_insecure_tls") || !strings.Contains(logged, "poller=insecure-cluster") {
		t.Fatalf("expected startup warning for insecure-cluster, got logs: %q", logged)
	}
	if strings.Contains(logged, "poller=secure-cluster") || strings.Contains(logged, "poller=default-cluster") {
		t.Fatalf("did not expect warning for secure/default clusters, got logs: %q", logged)
	}
}

func TestNewApp_TimeoutValidation(t *testing.T) {
	logger := slog.New(slog.DiscardHandler)

	tests := []struct {
		name        string
		cfg         *config.ONTAP
		opts        Options
		errContains string
	}{
		{
			name:        "negative CLI job_timeout",
			cfg:         &config.ONTAP{Pollers: map[string]*config.Poller{}},
			opts:        Options{JobTimeout: -time.Second},
			errContains: "job_timeout",
		},
		{
			name:        "invalid top-level job_timeout",
			cfg:         &config.ONTAP{JobTimeout: "bogus", Pollers: map[string]*config.Poller{}},
			errContains: "job_timeout",
		},
		{
			name: "invalid poller client_timeout",
			cfg: &config.ONTAP{
				Pollers: map[string]*config.Poller{
					"dc1": {Name: "dc1", Addr: "10.0.0.1", ClientTimeout: "0s"},
				},
			},
			errContains: "client_timeout",
		},
		{
			name: "invalid poller job_timeout",
			cfg: &config.ONTAP{
				Pollers: map[string]*config.Poller{
					"dc1": {Name: "dc1", Addr: "10.0.0.1", JobTimeout: "-2m"},
				},
			},
			errContains: "job_timeout",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := NewApp(tt.cfg, tt.opts, logger)
			if err == nil || !strings.Contains(err.Error(), tt.errContains) {
				t.Fatalf("NewApp() error = %v, want error containing %q", err, tt.errContains)
			}
		})
	}
}

func TestApp_GetClientReuseAndSharedTransport(t *testing.T) {
	insecureTrue := true
	insecureFalse := false

	cfg := &config.ONTAP{
		Pollers: map[string]*config.Poller{
			"DC1": {Name: "DC1", Addr: "10.0.0.1", UseInsecureTLS: &insecureTrue},
			"DC2": {Name: "DC2", Addr: "10.0.0.2", UseInsecureTLS: &insecureTrue},
			"DC3": {Name: "DC3", Addr: "10.0.0.3", UseInsecureTLS: &insecureFalse},
		},
	}

	app, err := NewApp(cfg, Options{NoTelemetry: true}, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatalf("NewApp() error = %v", err)
	}
	t.Cleanup(app.CloseIdleConnections)

	// Concurrent getClient calls for the same cluster (mixed casing) must return
	// the exact same *rest.Client instance.
	const workers = 8
	clients := make([]*rest.Client, workers)
	var wg sync.WaitGroup
	for i := range workers {
		wg.Go(func() {
			name := "DC1"
			if i%2 == 1 {
				name = "dc1"
			}
			c, cErr := app.getClient(name)
			if cErr != nil {
				t.Errorf("getClient(%q) error = %v", name, cErr)
				return
			}
			clients[i] = c
		})
	}
	wg.Wait()

	for i := 1; i < workers; i++ {
		if clients[i] != clients[0] {
			t.Fatalf("concurrent getClient returned distinct client pointers: %p vs %p", clients[i], clients[0])
		}
	}

	c2, err := app.getClient("DC2")
	if err != nil {
		t.Fatalf("getClient(DC2) error = %v", err)
	}
	c3, err := app.getClient("DC3")
	if err != nil {
		t.Fatalf("getClient(DC3) error = %v", err)
	}
	if c2 == clients[0] || c3 == clients[0] {
		t.Fatal("distinct clusters must have distinct *rest.Client instances")
	}

	// DC1 and DC2 have identical TLS config so they share one transport; DC3 has a second.
	if got := len(app.transports); got != 2 {
		t.Fatalf("shared transport count = %d, want 2 (shared for DC1+DC2, separate for DC3)", got)
	}
}

func TestApp_NoTelemetryConfigAndFlag(t *testing.T) {
	logger := slog.New(slog.DiscardHandler)

	app1, err := NewApp(&config.ONTAP{NoTelemetry: true, Pollers: map[string]*config.Poller{}}, Options{}, logger)
	if err != nil {
		t.Fatalf("NewApp() error = %v", err)
	}
	if !app1.noTelemetry {
		t.Fatal("expected noTelemetry=true from config")
	}

	app2, err := NewApp(&config.ONTAP{Pollers: map[string]*config.Poller{}}, Options{NoTelemetry: true}, logger)
	if err != nil {
		t.Fatalf("NewApp() error = %v", err)
	}
	if !app2.noTelemetry {
		t.Fatal("expected noTelemetry=true from Options")
	}
}
