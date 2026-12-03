package cmd

import (
	"bufio"
	"bytes"
	"encoding/json"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/alecthomas/kong"
	"github.com/netapp/ontap-mcp/assert"
)

func TestNewLogger_LevelsAndFormats(t *testing.T) {
	t.Run("text format honors debug level", func(t *testing.T) {
		var buf bytes.Buffer
		l, err := newLogger("debug", "text", &buf)
		assert.Nil(t, err)

		l.Debug("debug visible", slog.String("k", "v"))
		out := buf.String()
		assert.Contains(t, out, "level=DEBUG")
		assert.Contains(t, out, `msg="debug visible"`)
		assert.Contains(t, out, "k=v")
	})

	t.Run("info level filters debug", func(t *testing.T) {
		var buf bytes.Buffer
		l, err := newLogger("info", "text", &buf)
		assert.Nil(t, err)

		l.Debug("hidden debug")
		l.Info("visible info")
		out := buf.String()
		if strings.Contains(out, "hidden debug") {
			t.Fatalf("debug message should be filtered at info level: %s", out)
		}
		assert.Contains(t, out, "visible info")
	})

	t.Run("json format produces structured JSON with basename source", func(t *testing.T) {
		var buf bytes.Buffer
		l, err := newLogger("warn", "json", &buf)
		assert.Nil(t, err)

		l.Info("filtered info")
		l.Warn("structured warning", slog.Int("code", 42))

		lines := strings.Split(strings.TrimSpace(buf.String()), "\n")
		assert.Equal(t, len(lines), 1)

		var rec map[string]any
		assert.Nil(t, json.Unmarshal([]byte(lines[0]), &rec))
		assert.Equal(t, rec["level"].(string), "WARN")
		assert.Equal(t, rec["msg"].(string), "structured warning")
		assert.Equal(t, rec["code"].(float64), float64(42))

		src, ok := rec["source"].(map[string]any)
		if !ok {
			t.Fatalf("expected source object in JSON log: %v", rec)
		}
		file, _ := src["file"].(string)
		assert.Equal(t, file, filepath.Base(file))
	})

	t.Run("invalid level or format errors", func(t *testing.T) {
		_, err := newLogger("trace", "text", &bytes.Buffer{})
		assert.NotNil(t, err)

		_, err = newLogger("info", "xml", &bytes.Buffer{})
		assert.NotNil(t, err)
	})
}

func TestCLI_FlagParsingAndPrecedence(t *testing.T) {
	t.Setenv("LOG_LEVEL", "error")
	t.Setenv("LOG_FORMAT", "text")
	t.Setenv("ONTAP_MCP_TRANSPORT", "http")

	cli := &CLI{}
	parser, err := kong.New(cli)
	assert.Nil(t, err)

	_, err = parser.Parse([]string{
		"--log-level", "debug",
		"--log-format", "json",
		"start",
		"--host", "0.0.0.0",
		"--port", "9090",
		"--transport", "stdio",
		"--catalog", "/tmp/cat.json",
		"--allow-unauthenticated",
		"--cors-allowed-origins", "https://a.example.com,https://b.example.com",
		"--bearer-token", "tok-abc",
	})
	assert.Nil(t, err)

	assert.Equal(t, cli.LogLevel, "debug")
	assert.Equal(t, cli.LogFormat, "json")
	assert.NotNil(t, cli.logger)
	assert.True(t, cli.logger.Enabled(t.Context(), slog.LevelDebug))
	assert.Equal(t, cli.Start.Host, "0.0.0.0")
	assert.Equal(t, cli.Start.Port, 9090)
	assert.Equal(t, cli.Start.Transport, "stdio")
	assert.Equal(t, cli.Start.Catalog, "/tmp/cat.json")
	assert.True(t, cli.Start.AllowUnauthenticated)
	assert.Equal(t, cli.Start.CORSAllowedOrigins, []string{"https://a.example.com", "https://b.example.com"})
	assert.Equal(t, cli.Start.BearerToken, "tok-abc")
}

func unsetEnv(t *testing.T, key string) {
	t.Helper()
	t.Setenv(key, "")
	assert.Nil(t, os.Unsetenv(key))
}

func TestCLI_DefaultsPreserveHTTPTransport(t *testing.T) {
	unsetEnv(t, "LOG_LEVEL")
	unsetEnv(t, "LOG_FORMAT")
	unsetEnv(t, "ONTAP_MCP_TRANSPORT")

	cli := &CLI{}
	parser, err := kong.New(cli)
	assert.Nil(t, err)

	_, err = parser.Parse([]string{"start"})
	assert.Nil(t, err)

	assert.Equal(t, cli.LogLevel, "info")
	assert.Equal(t, cli.LogFormat, "text")
	assert.Equal(t, cli.Start.Host, "localhost")
	assert.Equal(t, cli.Start.Port, 8080)
	assert.Equal(t, cli.Start.Transport, "http")
	assert.False(t, cli.Start.AllowUnauthenticated)
	assert.Equal(t, len(cli.Start.CORSAllowedOrigins), 0)
}

// TestStdioSubprocess_CleanStdoutAndStderrJSONLogs builds the real ontap-mcp binary and runs it
// from an empty temporary directory with --transport stdio --log-level debug --log-format json.
// It verifies Q2 (flag-controlled debug JSON logging), Q9 (embedded catalog from any CWD),
// and Q11 (clean JSON-RPC-only stdout with all logs on stderr).
func TestStdioSubprocess_CleanStdoutAndStderrJSONLogs(t *testing.T) {
	repoRoot, err := filepath.Abs("..")
	assert.Nil(t, err)

	binPath := filepath.Join(t.TempDir(), "ontap-mcp-test")
	buildCmd := exec.CommandContext(t.Context(), "go", "build", "-o", binPath, ".")
	buildCmd.Dir = repoRoot
	if out, buildErr := buildCmd.CombinedOutput(); buildErr != nil {
		t.Fatalf("go build failed: %v\n%s", buildErr, out)
	}

	workDir := t.TempDir()
	cfgPath := filepath.Join(workDir, "ontap.yaml")
	assert.Nil(t, os.WriteFile(cfgPath, []byte("Pollers:\n  demo:\n    addr: 127.0.0.1\n"), 0o600))

	runCmd := exec.CommandContext(t.Context(), binPath,
		"--config", cfgPath,
		"--log-level", "debug",
		"--log-format", "json",
		"start",
		"--transport", "stdio",
	)
	runCmd.Dir = workDir

	stdinPipe, err := runCmd.StdinPipe()
	assert.Nil(t, err)
	stdoutPipe, err := runCmd.StdoutPipe()
	assert.Nil(t, err)
	var stderr bytes.Buffer
	runCmd.Stderr = &stderr

	assert.Nil(t, runCmd.Start())

	scanner := bufio.NewScanner(stdoutPipe)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)

	readJSONRPC := func() (string, map[string]any) {
		t.Helper()
		if !scanner.Scan() {
			t.Fatalf("unexpected EOF reading stdout (err=%v)\nstderr:\n%s", scanner.Err(), stderr.String())
		}
		line := strings.TrimSpace(scanner.Text())
		var msg map[string]any
		if jsonErr := json.Unmarshal([]byte(line), &msg); jsonErr != nil {
			t.Fatalf("stdout contained non-JSON line (log pollution): %q (err=%v)\nstderr:\n%s", line, jsonErr, stderr.String())
		}
		assert.Equal(t, msg["jsonrpc"].(string), "2.0")
		return line, msg
	}

	// 1. Send initialize and verify JSON-RPC response on stdout.
	_, err = stdinPipe.Write([]byte(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26","capabilities":{},"clientInfo":{"name":"stdio-harness","version":"1.0"}}}` + "\n"))
	assert.Nil(t, err)
	_, initResp := readJSONRPC()
	assert.Equal(t, initResp["id"].(float64), float64(1))

	// 2. Send notifications/initialized and call embedded catalog tool search_ontap_endpoints.
	_, err = stdinPipe.Write([]byte(`{"jsonrpc":"2.0","method":"notifications/initialized"}` + "\n"))
	assert.Nil(t, err)
	_, err = stdinPipe.Write([]byte(`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"search_ontap_endpoints","arguments":{"query":"volumes"}}}` + "\n"))
	assert.Nil(t, err)

	callLine, callResp := readJSONRPC()
	assert.Equal(t, callResp["id"].(float64), float64(2))
	assert.Contains(t, callLine, "/storage/volumes")

	// 3. Close stdin to shut down cleanly and ensure no stray non-JSON-RPC lines follow on stdout.
	assert.Nil(t, stdinPipe.Close())
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var msg map[string]any
		if jsonErr := json.Unmarshal([]byte(line), &msg); jsonErr != nil {
			t.Fatalf("stdout contained trailing non-JSON line (log pollution): %q (err=%v)", line, jsonErr)
		}
		assert.Equal(t, msg["jsonrpc"].(string), "2.0")
	}
	assert.Nil(t, scanner.Err())

	if waitErr := runCmd.Wait(); waitErr != nil {
		t.Fatalf("stdio subprocess exited with error: %v\nstderr:\n%s", waitErr, stderr.String())
	}

	// Confirm stderr received valid JSON logs at DEBUG and INFO levels.
	var sawDebug, sawInfo bool
	stderrScanner := bufio.NewScanner(&stderr)
	for stderrScanner.Scan() {
		line := strings.TrimSpace(stderrScanner.Text())
		if line == "" {
			continue
		}
		var entry map[string]any
		if jsonErr := json.Unmarshal([]byte(line), &entry); jsonErr != nil {
			t.Fatalf("stderr line is not valid JSON under --log-format json: %q (err=%v)", line, jsonErr)
		}
		switch entry["level"] {
		case "DEBUG":
			sawDebug = true
		case "INFO":
			sawInfo = true
		}
	}
	assert.Nil(t, stderrScanner.Err())
	assert.True(t, sawDebug)
	assert.True(t, sawInfo)
}
