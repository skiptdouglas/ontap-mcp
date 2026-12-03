package server

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/netapp/ontap-mcp/assert"
	"github.com/netapp/ontap-mcp/config"
)

func newContractSessionWithOptions(t *testing.T, opts Options, script []exchange) *mcp.ClientSession {
	t.Helper()
	if opts.ToolMode == "" {
		opts.ToolMode = "multiplex"
	}

	caps := &captures{values: make(map[string]any)}
	pool := x509.NewCertPool()
	fake := &fakeONTAP{t: t, cluster: contractCluster, captures: caps, script: script}
	ts := httptest.NewTLSServer(fake)
	t.Cleanup(ts.Close)
	t.Cleanup(fake.assertDone)
	pool.AddCert(ts.Certificate())

	httpClient := &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12}}}
	t.Cleanup(httpClient.CloseIdleConnections)
	opts.TestHTTPClient = httpClient

	pollers := map[string]*config.Poller{
		contractCluster: {Name: contractCluster, Addr: ts.Listener.Addr().String(), Username: contractUser, Password: contractPassword},
	}
	app, err := NewApp(&config.ONTAP{Pollers: pollers, PollersOrdered: []string{contractCluster}}, opts, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatalf("NewApp: %v", err)
	}

	ctx := context.Background()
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

func callToolTexts(t *testing.T, cs *mcp.ClientSession, name string, args map[string]any) ([]string, bool) {
	t.Helper()
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatalf("CallTool %s: %v", name, err)
	}
	texts := make([]string, 0, len(res.Content))
	for _, c := range res.Content {
		if tc, ok := c.(*mcp.TextContent); ok {
			texts = append(texts, tc.Text)
		}
	}
	return texts, res.IsError
}

func TestOntapGetSafeguardsAndQueryFeatures(t *testing.T) {
	clusterVersion := exchange{
		method: http.MethodGet,
		path:   "/api/cluster?fields=*",
		resp:   `{"version":{"generation":9,"major":16,"minor":1}}`,
	}

	t.Run("defaults max_records to 100 and strips _links", func(t *testing.T) {
		cs := newContractSession(t, "multiplex", []exchange{
			clusterVersion,
			{
				method: http.MethodGet,
				path:   "/api/storage/volumes?ignore_unknown_fields=true&max_records=100",
				resp: `{
					"num_records": 1,
					"records": [{"uuid":"v1","name":"vol1","_links":{"self":{"href":"/api/storage/volumes/v1"}}}],
					"_links": {"self":{"href":"/api/storage/volumes"}}
				}`,
			},
		})

		texts, isErr := callToolTexts(t, cs, "ontap_get", map[string]any{
			"cluster_name": contractCluster,
			"path":         "/storage/volumes",
		})
		assert.False(t, isErr)
		assert.Equal(t, len(texts), 1)

		var payload map[string]any
		assert.Nil(t, json.Unmarshal([]byte(texts[0]), &payload))
		assert.Equal[any](t, payload["num_records"], float64(1))
		_, hasTruncated := payload["truncated"]
		assert.False(t, hasTruncated)
		_, hasNext := payload["next"]
		assert.False(t, hasNext)
		assert.False(t, strings.Contains(texts[0], "_links"))
	})

	t.Run("truncates at max_records across pages and returns next link", func(t *testing.T) {
		cs := newContractSession(t, "multiplex", []exchange{
			clusterVersion,
			{
				method: http.MethodGet,
				path:   "/api/storage/volumes?fields=name&ignore_unknown_fields=true&max_records=2",
				resp: `{
					"num_records": 1,
					"records": [{"uuid":"v1","name":"vol1"}],
					"_links": {"next":{"href":"/api/storage/volumes?start.uuid=v1&fields=name&max_records=2"}}
				}`,
			},
			{
				method: http.MethodGet,
				path:   "/api/storage/volumes?fields=name&max_records=2&start.uuid=v1",
				resp: `{
					"num_records": 1,
					"records": [{"uuid":"v2","name":"vol2"}],
					"_links": {"next":{"href":"/api/storage/volumes?start.uuid=v2&fields=name&max_records=2"}}
				}`,
			},
		})

		texts, isErr := callToolTexts(t, cs, "ontap_get", map[string]any{
			"cluster_name": contractCluster,
			"path":         "/storage/volumes",
			"fields":       "name",
			"max_records":  2,
		})
		assert.False(t, isErr)
		assert.Equal(t, len(texts), 2)

		var payload struct {
			Records    []map[string]any `json:"records"`
			NumRecords int              `json:"num_records"`
			Truncated  bool             `json:"truncated"`
			Next       string           `json:"next"`
		}
		assert.Nil(t, json.Unmarshal([]byte(texts[0]), &payload))
		assert.Equal(t, payload.NumRecords, 2)
		assert.Equal(t, len(payload.Records), 2)
		assert.True(t, payload.Truncated)
		assert.Equal(t, payload.Next, "/api/storage/volumes?start.uuid=v2&fields=name&max_records=2")
		assert.Contains(t, texts[1], "truncated at 2 records")
		assert.Contains(t, texts[1], payload.Next)
	})

	t.Run("following returned next link fetches remaining page cleanly", func(t *testing.T) {
		cs := newContractSession(t, "multiplex", []exchange{
			clusterVersion,
			{
				method: http.MethodGet,
				path:   "/api/storage/volumes?fields=name&ignore_unknown_fields=true&max_records=2&start.uuid=v2",
				resp: `{
					"num_records": 1,
					"records": [{"uuid":"v3","name":"vol3"}]
				}`,
			},
		})

		texts, isErr := callToolTexts(t, cs, "ontap_get", map[string]any{
			"cluster_name": contractCluster,
			"path":         "/api/storage/volumes?start.uuid=v2&fields=name&max_records=2",
		})
		assert.False(t, isErr)
		assert.Equal(t, len(texts), 1)

		var payload struct {
			Records    []map[string]any `json:"records"`
			NumRecords int              `json:"num_records"`
			Truncated  bool             `json:"truncated"`
			Next       string           `json:"next"`
		}
		assert.Nil(t, json.Unmarshal([]byte(texts[0]), &payload))
		assert.Equal(t, payload.NumRecords, 1)
		assert.False(t, payload.Truncated)
		assert.Equal(t, payload.Next, "")
	})

	t.Run("truncates mid-page if ONTAP returns more records than max_records", func(t *testing.T) {
		cs := newContractSession(t, "multiplex", []exchange{
			clusterVersion,
			{
				method: http.MethodGet,
				path:   "/api/storage/volumes?ignore_unknown_fields=true&max_records=2",
				resp: `{
					"num_records": 3,
					"records": [{"name":"v1"},{"name":"v2"},{"name":"v3"}]
				}`,
			},
		})

		texts, isErr := callToolTexts(t, cs, "ontap_get", map[string]any{
			"cluster_name": contractCluster,
			"path":         "/storage/volumes",
			"max_records":  2,
		})
		assert.False(t, isErr)
		assert.Equal(t, len(texts), 2)

		var payload struct {
			NumRecords int  `json:"num_records"`
			Truncated  bool `json:"truncated"`
		}
		assert.Nil(t, json.Unmarshal([]byte(texts[0]), &payload))
		assert.Equal(t, payload.NumRecords, 2)
		assert.True(t, payload.Truncated)
	})

	t.Run("rejects max_records above ceiling or below minimum without calling ONTAP", func(t *testing.T) {
		cs := newContractSession(t, "multiplex", nil)

		text, isErr := callTool(t, cs, "ontap_get", map[string]any{
			"cluster_name": contractCluster,
			"path":         "/storage/volumes",
			"max_records":  1001,
		})
		assert.True(t, isErr)
		assert.Contains(t, text, "1000")

		text, isErr = callTool(t, cs, "ontap_get", map[string]any{
			"cluster_name": contractCluster,
			"path":         "/storage/volumes",
			"max_records":  0,
		})
		assert.True(t, isErr)
		assert.Contains(t, text, "minimum")

		// Query-string override above ceiling is also rejected by the handler.
		text, isErr = callTool(t, cs, "ontap_get", map[string]any{
			"cluster_name": contractCluster,
			"path":         "/storage/volumes?max_records=5000",
		})
		assert.True(t, isErr)
		assert.Contains(t, text, "max_records must be <= 1000")
	})

	t.Run("response byte-size guard truncates paginated response cleanly", func(t *testing.T) {
		cs := newContractSessionWithOptions(t, Options{MaxResponseBytes: 220}, []exchange{
			clusterVersion,
			{
				method: http.MethodGet,
				path:   "/api/storage/volumes?ignore_unknown_fields=true&max_records=100",
				resp: `{
					"num_records": 3,
					"records": [
						{"uuid":"11111111","name":"volume-alpha-000000000000000000"},
						{"uuid":"22222222","name":"volume-bravo-000000000000000000"},
						{"uuid":"33333333","name":"volume-charlie-0000000000000000"}
					]
				}`,
			},
		})

		texts, isErr := callToolTexts(t, cs, "ontap_get", map[string]any{
			"cluster_name": contractCluster,
			"path":         "/storage/volumes",
		})
		assert.False(t, isErr)
		assert.Equal(t, len(texts), 2)

		var payload struct {
			Records    []map[string]any `json:"records"`
			NumRecords int              `json:"num_records"`
			Truncated  bool             `json:"truncated"`
		}
		assert.Nil(t, json.Unmarshal([]byte(texts[0]), &payload))
		assert.Equal(t, payload.NumRecords, 1)
		assert.True(t, payload.Truncated)
		assert.Contains(t, texts[1], "220-byte response size limit")
	})

	t.Run("response byte-size guard preserves next link when stopping at page boundary", func(t *testing.T) {
		cs := newContractSessionWithOptions(t, Options{MaxResponseBytes: 220}, []exchange{
			clusterVersion,
			{
				method: http.MethodGet,
				path:   "/api/storage/volumes?ignore_unknown_fields=true&max_records=100",
				resp: `{
					"num_records": 1,
					"records": [{"uuid":"11111111","name":"volume-alpha-000000000000000000"}],
					"_links": {"next":{"href":"/api/storage/volumes?start.uuid=11111111&max_records=100"}}
				}`,
			},
			{
				method: http.MethodGet,
				path:   "/api/storage/volumes?max_records=100&start.uuid=11111111",
				resp: `{
					"num_records": 1,
					"records": [{"uuid":"22222222","name":"volume-bravo-000000000000000000"}]
				}`,
			},
		})

		texts, isErr := callToolTexts(t, cs, "ontap_get", map[string]any{
			"cluster_name": contractCluster,
			"path":         "/storage/volumes",
		})
		assert.False(t, isErr)
		assert.Equal(t, len(texts), 2)

		var payload struct {
			NumRecords int    `json:"num_records"`
			Truncated  bool   `json:"truncated"`
			Next       string `json:"next"`
		}
		assert.Nil(t, json.Unmarshal([]byte(texts[0]), &payload))
		assert.Equal(t, payload.NumRecords, 1)
		assert.True(t, payload.Truncated)
		assert.Equal(t, payload.Next, "/api/storage/volumes?start.uuid=11111111&max_records=100")
		assert.Contains(t, texts[1], "220-byte response size limit")
		assert.Contains(t, texts[1], payload.Next)
	})

	t.Run("response byte-size guard rejects oversized single record and single object", func(t *testing.T) {
		cs := newContractSessionWithOptions(t, Options{MaxResponseBytes: 150}, []exchange{
			clusterVersion,
			{
				method: http.MethodGet,
				path:   "/api/storage/volumes?ignore_unknown_fields=true&max_records=100",
				resp:   `{"num_records":1,"records":[{"uuid":"1","description":"` + strings.Repeat("x", 100) + `"}]}`,
			},
			{
				method: http.MethodGet,
				path:   "/api/cluster?ignore_unknown_fields=true&max_records=100",
				resp:   `{"uuid":"c1","name":"big","comment":"` + strings.Repeat("y", 200) + `"}`,
			},
		})

		text, isErr := callTool(t, cs, "ontap_get", map[string]any{
			"cluster_name": contractCluster,
			"path":         "/storage/volumes",
		})
		assert.True(t, isErr)
		assert.Contains(t, text, "single record")
		assert.Contains(t, text, "fields")

		text, isErr = callTool(t, cs, "ontap_get", map[string]any{
			"cluster_name": contractCluster,
			"path":         "/cluster",
		})
		assert.True(t, isErr)
		assert.Contains(t, text, "exceeds maximum allowed")
		assert.Contains(t, text, "fields")
	})

	t.Run("forwards order_by parameter and query-string order_by", func(t *testing.T) {
		cs := newContractSession(t, "multiplex", []exchange{
			clusterVersion,
			{
				method: http.MethodGet,
				path:   "/api/storage/volumes?fields=name,size&ignore_unknown_fields=true&max_records=5&order_by=size+desc",
				resp:   `{"num_records":2,"records":[{"name":"big","size":200},{"name":"small","size":100}]}`,
			},
			{
				method: http.MethodGet,
				path:   "/api/storage/volumes?ignore_unknown_fields=true&max_records=100&order_by=name+asc",
				resp:   `{"num_records":1,"records":[{"name":"alpha"}]}`,
			},
		})

		texts, isErr := callToolTexts(t, cs, "ontap_get", map[string]any{
			"cluster_name": contractCluster,
			"path":         "/storage/volumes",
			"fields":       "name,size",
			"order_by":     "size desc",
			"max_records":  5,
		})
		assert.False(t, isErr)
		assert.Contains(t, texts[0], `"big"`)

		texts, isErr = callToolTexts(t, cs, "ontap_get", map[string]any{
			"cluster_name": contractCluster,
			"path":         "/storage/volumes?order_by=name+asc",
		})
		assert.False(t, isErr)
		assert.Contains(t, texts[0], `"alpha"`)
	})

	t.Run("count_only sets return_records=false and omits max_records", func(t *testing.T) {
		cs := newContractSession(t, "multiplex", []exchange{
			clusterVersion,
			{
				method: http.MethodGet,
				path:   "/api/storage/volumes?ignore_unknown_fields=true&return_records=false&svm.name=vs1",
				resp:   `{"num_records":42}`,
			},
			{
				method: http.MethodGet,
				path:   "/api/storage/volumes?ignore_unknown_fields=true&return_records=false",
				resp:   `{"num_records":7}`,
			},
		})

		texts, isErr := callToolTexts(t, cs, "ontap_get", map[string]any{
			"cluster_name": contractCluster,
			"path":         "/storage/volumes",
			"filters":      map[string]any{"svm.name": "vs1"},
			"count_only":   true,
		})
		assert.False(t, isErr)
		assert.Equal(t, len(texts), 1)
		assert.Contains(t, texts[0], `"num_records":42`)

		// Also supported when written as return_records=false in path query string.
		texts, isErr = callToolTexts(t, cs, "ontap_get", map[string]any{
			"cluster_name": contractCluster,
			"path":         "/storage/volumes?return_records=false",
		})
		assert.False(t, isErr)
		assert.Equal(t, len(texts), 1)
		assert.Contains(t, texts[0], `"num_records":7`)
	})

	t.Run("pagination cycle guard stops on repeated next link", func(t *testing.T) {
		cs := newContractSession(t, "multiplex", []exchange{
			clusterVersion,
			{
				method: http.MethodGet,
				path:   "/api/storage/volumes?ignore_unknown_fields=true&max_records=100",
				resp: `{
					"num_records": 1,
					"records": [{"name":"v1"}],
					"_links": {"next":{"href":"/api/storage/volumes?start.uuid=v1&max_records=100"}}
				}`,
			},
			{
				method: http.MethodGet,
				path:   "/api/storage/volumes?max_records=100&start.uuid=v1",
				resp: `{
					"num_records": 1,
					"records": [{"name":"v2"}],
					"_links": {"next":{"href":"/api/storage/volumes?start.uuid=v1&max_records=100"}}
				}`,
			},
		})

		texts, isErr := callToolTexts(t, cs, "ontap_get", map[string]any{
			"cluster_name": contractCluster,
			"path":         "/storage/volumes",
		})
		assert.False(t, isErr)

		var payload struct {
			NumRecords int `json:"num_records"`
		}
		assert.Nil(t, json.Unmarshal([]byte(texts[0]), &payload))
		assert.Equal(t, payload.NumRecords, 2)
	})
}
