package server

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/netapp/ontap-mcp/assert"
)

func TestRedactBody_JSONSecrets(t *testing.T) {
	payload := `{
		"jsonrpc": "2.0",
		"id": 1,
		"method": "tools/call",
		"params": {
			"_meta": {"progressToken": "prog-42"},
			"name": "create_cifs_service",
			"arguments": {
				"cluster_name": "dc1",
				"svm_name": "vs1",
				"ad_user": "administrator",
				"ad_password": "SuperSecretADPassword!",
				"password": "plain-password",
				"token": "tok-12345",
				"authToken": "camel-token-99",
				"credentials": {"username": "admin", "password": "nested-password"},
				"authorization": "Bearer eyJhbGciOiJSUzI1NiJ9.payload.sig",
				"note": "Authorization header was Bearer inline-jwt-value"
			}
		}
	}`

	redacted := redactBody([]byte(payload))

	for _, secret := range []string{
		"SuperSecretADPassword!",
		"plain-password",
		"tok-12345",
		"camel-token-99",
		"nested-password",
		"eyJhbGciOiJSUzI1NiJ9.payload.sig",
		"inline-jwt-value",
	} {
		if strings.Contains(redacted, secret) {
			t.Errorf("redacted output leaked secret %q: %s", secret, redacted)
		}
	}

	var decoded map[string]any
	assert.Nil(t, json.Unmarshal([]byte(redacted), &decoded))

	params := decoded["params"].(map[string]any)
	meta := params["_meta"].(map[string]any)
	assert.Equal(t, meta["progressToken"], "prog-42")

	args := params["arguments"].(map[string]any)
	assert.Equal(t, args["cluster_name"], "dc1")
	assert.Equal(t, args["ad_user"], "administrator")
	assert.Equal(t, args["ad_password"], redactedValue)
	assert.Equal(t, args["password"], redactedValue)
	assert.Equal(t, args["token"], redactedValue)
	assert.Equal(t, args["authToken"], redactedValue)
	assert.Equal(t, args["credentials"], redactedValue)
	assert.Equal(t, args["authorization"], redactedValue)
	assert.Equal(t, args["note"], "Authorization header was Bearer [REDACTED]")
}

func TestRedactBody_NestedJSONStringAndSSE(t *testing.T) {
	sse := "event: message\nid: 1\ndata: " +
		`{"jsonrpc":"2.0","id":1,"result":{"content":[{"type":"text","text":"{\"cluster\":\"c1\",\"password\":\"hidden-pw\",\"token\":\"hidden-tok\"}"}]}}` +
		"\n\n"

	redacted := redactBody([]byte(sse))
	if strings.Contains(redacted, "hidden-pw") || strings.Contains(redacted, "hidden-tok") {
		t.Fatalf("SSE redaction leaked secret: %s", redacted)
	}
	assert.Contains(t, redacted, "event: message")
	assert.Contains(t, redacted, redactedValue)
	assert.Contains(t, redacted, "c1")
}

func TestRedactBody_TruncatedAndNonJSON(t *testing.T) {
	truncated := `{"method":"tools/call","params":{"arguments":{"ad_password":"unterminated secret val`
	redacted := redactBody([]byte(truncated))
	if strings.Contains(redacted, "unterminated") || strings.Contains(redacted, "secret val") {
		t.Fatalf("truncated JSON leaked secret: %s", redacted)
	}
	assert.Contains(t, redacted, `"ad_password":"[REDACTED]"`)

	raw := "Authorization: Bearer my-jwt-token\npassword=my-form-pass&cluster=dc1\nBasic dXNlcjpwYXNz"
	redactedRaw := redactBody([]byte(raw))
	for _, secret := range []string{"my-jwt-token", "my-form-pass", "dXNlcjpwYXNz"} {
		if strings.Contains(redactedRaw, secret) {
			t.Fatalf("raw text leaked secret %q: %s", secret, redactedRaw)
		}
	}
	assert.Contains(t, redactedRaw, "cluster=dc1")
}

func TestRedactHeaders(t *testing.T) {
	h := http.Header{}
	h.Set("Authorization", "Bearer top-secret-token")
	h.Set("Proxy-Authorization", "Basic c2VjcmV0")
	h.Set("X-Api-Key", "api-key-999")
	h.Set("Cookie", "session=cookie-secret")
	h.Set("Mcp-Session-Id", "sess-123")
	h.Set("Content-Type", "application/json")

	got := redactHeaders(h)
	assert.Equal(t, got.Get("Authorization"), redactedValue)
	assert.Equal(t, got.Get("Proxy-Authorization"), redactedValue)
	assert.Equal(t, got.Get("X-Api-Key"), redactedValue)
	assert.Equal(t, got.Get("Cookie"), redactedValue)
	assert.Equal(t, got.Get("Mcp-Session-Id"), "sess-123")
	assert.Equal(t, got.Get("Content-Type"), "application/json")
}

func TestInspectTrafficMiddleware_RedactsRequestResponseAndAuthHeader(t *testing.T) {
	var traffic bytes.Buffer
	app := &App{logger: slog.New(slog.DiscardHandler)}

	var downstreamBody string
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, err := io.ReadAll(r.Body)
		if err != nil {
			t.Errorf("downstream read body: %v", err)
		}
		downstreamBody = string(b)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"result":{"token":"resp-secret-tok","ok":true}}`))
	})

	reqBody := `{"method":"tools/call","params":{"arguments":{"ad_password":"req-ad-pass","cluster_name":"dc1"}}}`
	req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(reqBody))
	req.Header.Set("Authorization", "Bearer header-secret-jwt")
	rec := httptest.NewRecorder()

	app.inspectTrafficMiddleware(next, &traffic).ServeHTTP(rec, req)

	// Downstream handler still receives the original unredacted body.
	assert.Equal(t, downstreamBody, reqBody)

	out := traffic.String()
	for _, secret := range []string{"req-ad-pass", "header-secret-jwt", "resp-secret-tok"} {
		if strings.Contains(out, secret) {
			t.Fatalf("inspect-traffic output leaked secret %q:\n%s", secret, out)
		}
	}
	assert.Contains(t, out, "Authorization: [REDACTED]")
	assert.Contains(t, out, `"ad_password":"[REDACTED]"`)
	assert.Contains(t, out, `"token":"[REDACTED]"`)
	assert.Contains(t, out, `"cluster_name":"dc1"`)
}

func TestLoggingMiddleware_RedactsDebugLogsAndPreservesLargeBody(t *testing.T) {
	var logBuf bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&logBuf, &slog.HandlerOptions{Level: slog.LevelDebug}))

	// Build a body larger than 4096 bytes with secrets in the prefix to verify
	// both redaction on truncated JSON and full body preservation downstream.
	padding := strings.Repeat("a", 5000)
	reqBody := `{"ad_password":"debug-ad-secret","credentials":{"password":"debug-cred-secret"},"pad":"` + padding + `"}`

	var downstreamLen int
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, err := io.ReadAll(r.Body)
		if err != nil {
			t.Errorf("downstream read body: %v", err)
		}
		downstreamLen = len(b)
		w.WriteHeader(http.StatusOK)
	})

	req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(reqBody))
	req.Header.Set("Authorization", "Bearer debug-bearer-secret")
	rec := httptest.NewRecorder()

	loggingMiddleware(logger, next).ServeHTTP(rec, req)

	assert.Equal(t, downstreamLen, len(reqBody))

	logged := logBuf.String()
	for _, secret := range []string{"debug-ad-secret", "debug-cred-secret", "debug-bearer-secret"} {
		if strings.Contains(logged, secret) {
			t.Fatalf("LoggingMiddleware debug log leaked secret %q:\n%s", secret, logged)
		}
	}
	assert.Contains(t, logged, redactedValue)
}
