package server

import (
	"context"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/netapp/ontap-mcp/assert"
	"github.com/netapp/ontap-mcp/config"
)

func TestNewApp_EmbeddedCatalogLoadsFromAnyCWD(t *testing.T) {
	t.Chdir(t.TempDir())

	app, err := NewApp(&config.ONTAP{}, Options{ToolMode: "multiplex"}, slog.New(slog.DiscardHandler))
	assert.Nil(t, err)
	if len(app.catalog) == 0 {
		t.Fatal("expected embedded catalog to be loaded regardless of working directory")
	}
	assert.NotEqual(t, app.catalogVersion, "")

	ctx := t.Context()
	serverTransport, clientTransport := mcp.NewInMemoryTransports()
	ss, err := app.createMCPServer().Connect(ctx, serverTransport, nil)
	assert.Nil(t, err)
	t.Cleanup(func() { _ = ss.Close() })

	client := mcp.NewClient(&mcp.Implementation{Name: "catalog-test", Version: "1.0"}, nil)
	cs, err := client.Connect(ctx, clientTransport, nil)
	assert.Nil(t, err)
	t.Cleanup(func() { _ = cs.Close() })

	toolsResp, err := cs.ListTools(ctx, nil)
	assert.Nil(t, err)

	toolNames := make([]string, 0, len(toolsResp.Tools))
	for _, tl := range toolsResp.Tools {
		toolNames = append(toolNames, tl.Name)
	}
	for _, want := range []string{"list_ontap_endpoints", "search_ontap_endpoints", "describe_ontap_endpoint"} {
		if !slices.Contains(toolNames, want) {
			t.Errorf("expected catalog tool %q to be registered", want)
		}
	}

	out, isErr := callTool(t, cs, "search_ontap_endpoints", map[string]any{"query": "volumes"})
	assert.False(t, isErr)
	assert.Contains(t, out, "/storage/volumes")
}

func TestNewApp_CatalogOverrideAndMissingFileError(t *testing.T) {
	dir := t.TempDir()
	customPath := filepath.Join(dir, "custom_catalog.json")
	customJSON := `{
		"ontap_version": "9.20",
		"generated_at": "2026-01-01T00:00:00Z",
		"endpoints": {
			"/custom/test/endpoint": {
				"summary": "Custom test endpoint",
				"tags": ["custom"],
				"api_introduced": "9.20"
			}
		}
	}`
	assert.Nil(t, os.WriteFile(customPath, []byte(customJSON), 0o600))

	app, err := NewApp(&config.ONTAP{}, Options{CatalogPath: customPath}, slog.New(slog.DiscardHandler))
	assert.Nil(t, err)
	assert.Equal(t, app.catalogVersion, "9.20")
	assert.Equal(t, len(app.catalog), 1)
	if _, ok := app.catalog["/custom/test/endpoint"]; !ok {
		t.Fatal("expected custom endpoint from --catalog override")
	}

	_, err = NewApp(&config.ONTAP{}, Options{CatalogPath: filepath.Join(dir, "does-not-exist.json")}, slog.New(slog.DiscardHandler))
	assert.NotNil(t, err)
	assert.Contains(t, err.Error(), "failed to load API catalog")
}

func TestNewApp_TransportValidationAndStdioSkipsHTTPAuth(t *testing.T) {
	// Invalid transport is rejected.
	_, err := NewApp(&config.ONTAP{}, Options{Transport: "grpc"}, slog.New(slog.DiscardHandler))
	assert.NotNil(t, err)
	assert.Contains(t, err.Error(), "unsupported transport")

	// Stdio mode does not attempt OIDC discovery or require HTTP TLS validation.
	app, err := NewApp(&config.ONTAP{
		McpAuth: &config.OAuth{
			Issuer:   "http://127.0.0.1:1/unreachable",
			Audience: "http://localhost:8080",
		},
		TLS: &config.TLS{},
	}, Options{Transport: "stdio"}, slog.New(slog.DiscardHandler))
	assert.Nil(t, err)
	assert.Equal(t, app.options.Transport, "stdio")
	assert.False(t, app.oauthEnabled)
}

func TestRunTransport_IOTransportRoundTrip(t *testing.T) {
	app, err := NewApp(&config.ONTAP{}, Options{
		Transport: "stdio",
		ToolMode:  "multiplex",
	}, slog.New(slog.DiscardHandler))
	assert.Nil(t, err)

	clientToServerR, clientToServerW := io.Pipe()
	serverToClientR, serverToClientW := io.Pipe()

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	serverErrCh := make(chan error, 1)
	go func() {
		serverErrCh <- app.runTransport(ctx, app.createMCPServer(), &mcp.IOTransport{
			Reader: clientToServerR,
			Writer: serverToClientW,
		})
	}()

	client := mcp.NewClient(&mcp.Implementation{Name: "stdio-test-client", Version: "1.0"}, nil)
	cs, err := client.Connect(ctx, &mcp.IOTransport{
		Reader: serverToClientR,
		Writer: clientToServerW,
	}, nil)
	assert.Nil(t, err)

	out, isErr := callTool(t, cs, "search_ontap_endpoints", map[string]any{"query": "volumes"})
	assert.False(t, isErr)
	assert.Contains(t, out, "/storage/volumes")

	assert.Nil(t, cs.Close())
	cancel()

	if runErr := <-serverErrCh; runErr != nil {
		t.Fatalf("runTransport returned error: %v", runErr)
	}
}
