package server

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/netapp/ontap-mcp/assert"
	"github.com/netapp/ontap-mcp/config"
)

func TestIsLoopbackHost(t *testing.T) {
	tests := []struct {
		host string
		want bool
	}{
		{"localhost", true},
		{"LOCALHOST", true},
		{"localhost.", true},
		{"127.0.0.1", true},
		{"127.0.0.42", true},
		{"::1", true},
		{"[::1]", true},
		{"", false},
		{"0.0.0.0", false},
		{"::", false},
		{"[::]", false},
		{"192.168.1.10", false},
		{"10.0.0.5", false},
		{"mcp.example.com", false},
	}

	for _, tt := range tests {
		t.Run(tt.host, func(t *testing.T) {
			assert.Equal(t, isLoopbackHost(tt.host), tt.want)
		})
	}
}

func TestValidateHTTPConfig_NonLoopbackGuard(t *testing.T) {
	tests := []struct {
		name    string
		opts    Options
		cfg     *config.ONTAP
		wantErr bool
	}{
		{
			name:    "loopback localhost without auth allowed",
			opts:    Options{Host: "localhost", Port: 8080},
			cfg:     &config.ONTAP{},
			wantErr: false,
		},
		{
			name:    "loopback 127.0.0.1 without auth allowed",
			opts:    Options{Host: "127.0.0.1", Port: 8080},
			cfg:     &config.ONTAP{},
			wantErr: false,
		},
		{
			name:    "loopback ::1 without auth allowed",
			opts:    Options{Host: "::1", Port: 8080},
			cfg:     &config.ONTAP{},
			wantErr: false,
		},
		{
			name:    "0.0.0.0 without auth refused",
			opts:    Options{Host: "0.0.0.0", Port: 8080},
			cfg:     &config.ONTAP{},
			wantErr: true,
		},
		{
			name:    "empty host without auth refused",
			opts:    Options{Host: "", Port: 8080},
			cfg:     &config.ONTAP{},
			wantErr: true,
		},
		{
			name:    "external IP without auth refused",
			opts:    Options{Host: "10.1.2.3", Port: 8080},
			cfg:     &config.ONTAP{},
			wantErr: true,
		},
		{
			name:    "0.0.0.0 with --allow-unauthenticated allowed",
			opts:    Options{Host: "0.0.0.0", Port: 8080, AllowUnauthenticated: true},
			cfg:     &config.ONTAP{},
			wantErr: false,
		},
		{
			name:    "0.0.0.0 with static bearer token via options allowed",
			opts:    Options{Host: "0.0.0.0", Port: 8080, BearerToken: "static-token-value"},
			cfg:     &config.ONTAP{},
			wantErr: false,
		},
		{
			name:    "0.0.0.0 with static bearer token via config allowed",
			opts:    Options{Host: "0.0.0.0", Port: 8080},
			cfg:     &config.ONTAP{McpAuth: &config.OAuth{BearerToken: "config-token-value"}}, //nolint:gosec
			wantErr: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			app, err := NewApp(tt.cfg, tt.opts, slog.New(slog.DiscardHandler))
			assert.Nil(t, err)

			err = app.validateHTTPConfig()
			if tt.wantErr {
				assert.NotNil(t, err)
				assert.Contains(t, err.Error(), "--allow-unauthenticated")
				// StartServerContext should also fail before opening any socket.
				startErr := app.StartServerContext(t.Context())
				assert.NotNil(t, startErr)
				assert.Contains(t, startErr.Error(), "refusing to listen on non-loopback")
			} else {
				assert.Nil(t, err)
			}
		})
	}
}

func TestCORSMiddleware(t *testing.T) {
	okHandler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	})

	t.Run("default empty origins emits no CORS header", func(t *testing.T) {
		h := corsMiddleware(nil, okHandler)
		req := httptest.NewRequest(http.MethodPost, "/", http.NoBody)
		req.Header.Set("Origin", "https://evil.example.com")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)

		assert.Equal(t, rec.Header().Get("Access-Control-Allow-Origin"), "")
	})

	t.Run("allowed origin gets reflected header and preflight 204", func(t *testing.T) {
		h := corsMiddleware([]string{"https://console.example.com"}, okHandler)

		pre := httptest.NewRequest(http.MethodOptions, "/", http.NoBody)
		pre.Header.Set("Origin", "https://console.example.com")
		preRec := httptest.NewRecorder()
		h.ServeHTTP(preRec, pre)
		assert.Equal(t, preRec.Code, http.StatusNoContent)
		assert.Equal(t, preRec.Header().Get("Access-Control-Allow-Origin"), "https://console.example.com")
		assert.Equal(t, preRec.Header().Get("Vary"), "Origin")
		assert.Contains(t, preRec.Header().Get("Access-Control-Allow-Headers"), "Authorization")

		post := httptest.NewRequest(http.MethodPost, "/", http.NoBody)
		post.Header.Set("Origin", "https://console.example.com")
		postRec := httptest.NewRecorder()
		h.ServeHTTP(postRec, post)
		assert.Equal(t, postRec.Code, http.StatusOK)
		assert.Equal(t, postRec.Header().Get("Access-Control-Allow-Origin"), "https://console.example.com")
	})

	t.Run("disallowed origin gets no ACAO and 403 on preflight", func(t *testing.T) {
		h := corsMiddleware([]string{"https://console.example.com"}, okHandler)

		pre := httptest.NewRequest(http.MethodOptions, "/", http.NoBody)
		pre.Header.Set("Origin", "https://evil.example.com")
		preRec := httptest.NewRecorder()
		h.ServeHTTP(preRec, pre)
		assert.Equal(t, preRec.Code, http.StatusForbidden)
		assert.Equal(t, preRec.Header().Get("Access-Control-Allow-Origin"), "")

		post := httptest.NewRequest(http.MethodPost, "/", http.NoBody)
		post.Header.Set("Origin", "https://evil.example.com")
		postRec := httptest.NewRecorder()
		h.ServeHTTP(postRec, post)
		assert.Equal(t, postRec.Header().Get("Access-Control-Allow-Origin"), "")
	})

	t.Run("explicit wildcard origin sets star", func(t *testing.T) {
		h := corsMiddleware([]string{"*"}, okHandler)
		req := httptest.NewRequest(http.MethodGet, "/", http.NoBody)
		req.Header.Set("Origin", "https://any.example.com")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		assert.Equal(t, rec.Header().Get("Access-Control-Allow-Origin"), "*")
	})
}

func TestStaticBearerTokenAuthAndNeverLogged(t *testing.T) {
	const secretToken = "super-secret-static-bearer-token-98765"

	var logBuf bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&logBuf, &slog.HandlerOptions{Level: slog.LevelDebug}))

	app, err := NewApp(&config.ONTAP{}, Options{
		Host:               "0.0.0.0",
		Port:               8080,
		BearerToken:        secretToken,
		CORSAllowedOrigins: []string{"https://ui.example.com"},
		Stateless:          true,
		JSONResponse:       true,
	}, logger)
	assert.Nil(t, err)

	handler := app.newHTTPHandler(app.createMCPServer())

	// /health remains accessible without auth.
	healthReq := httptest.NewRequest(http.MethodGet, "/health", http.NoBody)
	healthRec := httptest.NewRecorder()
	handler.ServeHTTP(healthRec, healthReq)
	assert.Equal(t, healthRec.Code, http.StatusOK)

	// CORS preflight succeeds without Authorization header for allowed origin.
	preReq := httptest.NewRequest(http.MethodOptions, "/", http.NoBody)
	preReq.Header.Set("Origin", "https://ui.example.com")
	preRec := httptest.NewRecorder()
	handler.ServeHTTP(preRec, preReq)
	assert.Equal(t, preRec.Code, http.StatusNoContent)
	assert.Equal(t, preRec.Header().Get("Access-Control-Allow-Origin"), "https://ui.example.com")

	initPayload := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26","capabilities":{},"clientInfo":{"name":"test","version":"1.0"}}}`

	// Missing bearer token -> 401.
	noAuthReq := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(initPayload))
	noAuthReq.Header.Set("Content-Type", "application/json")
	noAuthReq.Header.Set("Accept", "application/json, text/event-stream")
	noAuthRec := httptest.NewRecorder()
	handler.ServeHTTP(noAuthRec, noAuthReq)
	assert.Equal(t, noAuthRec.Code, http.StatusUnauthorized)
	assert.Equal(t, noAuthRec.Header().Get("WWW-Authenticate"), "Bearer")

	// Wrong bearer token -> 401.
	wrongReq := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(initPayload))
	wrongReq.Header.Set("Content-Type", "application/json")
	wrongReq.Header.Set("Accept", "application/json, text/event-stream")
	wrongReq.Header.Set("Authorization", "Bearer wrong-token")
	wrongRec := httptest.NewRecorder()
	handler.ServeHTTP(wrongRec, wrongReq)
	assert.Equal(t, wrongRec.Code, http.StatusUnauthorized)

	// Valid static bearer token -> 200.
	validReq := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(initPayload))
	validReq.Header.Set("Content-Type", "application/json")
	validReq.Header.Set("Accept", "application/json, text/event-stream")
	validReq.Header.Set("Authorization", "Bearer "+secretToken)
	validRec := httptest.NewRecorder()
	handler.ServeHTTP(validRec, validReq)
	assert.Equal(t, validRec.Code, http.StatusOK)

	// Verify the static bearer token was never logged at debug level.
	if strings.Contains(logBuf.String(), secretToken) {
		t.Fatalf("static bearer token leaked into logs:\n%s", logBuf.String())
	}
}

func TestStaticBearerTokenAlongsideOAuth(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	assert.Nil(t, err)

	var oidcSrv *httptest.Server
	oidcSrv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/.well-known/openid-configuration":
			_ = json.NewEncoder(w).Encode(OIDCConfig{
				Issuer:  oidcSrv.URL,
				JwksURI: oidcSrv.URL + "/jwks",
			})
		case "/jwks":
			_ = json.NewEncoder(w).Encode(jwksResponse{
				Keys: []jwkKey{{
					Kty: "OKP",
					Kid: "ed-1",
					Alg: "EdDSA",
					Crv: "Ed25519",
					X:   base64.RawURLEncoding.EncodeToString(pub),
				}},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer oidcSrv.Close()

	const staticTok = "coexist-static-bearer-token"
	cfg := &config.ONTAP{
		McpAuth: &config.OAuth{
			Issuer:   oidcSrv.URL,
			Audience: "https://ontap-mcp.test",
			Scope:    "ontap:read",
		},
	}

	app, err := NewApp(cfg, Options{
		Host:           "0.0.0.0",
		Port:           8080,
		BearerToken:    staticTok,
		TestHTTPClient: oidcSrv.Client(),
	}, slog.New(slog.DiscardHandler))
	assert.Nil(t, err)

	next := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
	handler := app.OAuthMiddleware(next)

	// 1. Static bearer token succeeds alongside OAuth.
	reqStatic := httptest.NewRequest(http.MethodGet, "http://mcp.test/", http.NoBody)
	reqStatic.Header.Set("Authorization", "Bearer "+staticTok)
	recStatic := httptest.NewRecorder()
	handler.ServeHTTP(recStatic, reqStatic)
	assert.Equal(t, recStatic.Code, http.StatusNoContent)

	// 2. Valid OAuth JWT still succeeds.
	tok := jwt.NewWithClaims(jwt.SigningMethodEdDSA, jwt.MapClaims{
		"iss":   oidcSrv.URL,
		"aud":   "https://ontap-mcp.test",
		"scope": "ontap:read",
		"exp":   time.Now().Add(5 * time.Minute).Unix(),
	})
	tok.Header["kid"] = "ed-1"
	signed, err := tok.SignedString(priv)
	assert.Nil(t, err)

	reqJWT := httptest.NewRequest(http.MethodGet, "http://mcp.test/", http.NoBody)
	reqJWT.Header.Set("Authorization", "Bearer "+signed)
	recJWT := httptest.NewRecorder()
	handler.ServeHTTP(recJWT, reqJWT)
	assert.Equal(t, recJWT.Code, http.StatusNoContent)

	// 3. Invalid token fails with 401 and OAuth metadata challenge.
	reqBad := httptest.NewRequest(http.MethodGet, "http://mcp.test/", http.NoBody)
	reqBad.Header.Set("Authorization", "Bearer invalid-token")
	recBad := httptest.NewRecorder()
	handler.ServeHTTP(recBad, reqBad)
	assert.Equal(t, recBad.Code, http.StatusUnauthorized)
	assert.Contains(t, recBad.Header().Get("WWW-Authenticate"), "resource_metadata=")
}
