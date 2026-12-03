package cmd

import (
	"fmt"
	"io"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/alecthomas/kong"
	"github.com/netapp/ontap-mcp/config"
	"github.com/netapp/ontap-mcp/server"
	"github.com/netapp/ontap-mcp/version"
)

type Globals struct {
	LogLevel   string `enum:"debug,info,warn,error" default:"info" env:"LOG_LEVEL" help:"Log level, one of: ${enum}"`
	LogFormat  string `enum:"text,json" default:"text" env:"LOG_FORMAT" help:"Log format, one of: ${enum}"`
	ConfigPath string `name:"config" default:"ontap.yaml" env:"ONTAP_MCP_CONFIG" help:"ONTAP-MCP config path"`
	ToolMode   string `enum:"legacy,multiplex,both" default:"multiplex" env:"TOOL_MODE" help:"ONTAP-MCP tool mode, one of: ${enum}. legacy and both are deprecated and will be removed in the next release, use multiplex"`

	logger *slog.Logger
}

func (g *Globals) AfterApply() error {
	l, err := newLogger(g.LogLevel, g.LogFormat, os.Stderr)
	if err != nil {
		return err
	}
	g.logger = l
	slog.SetDefault(l)
	return nil
}

type CLI struct {
	Globals
	Version  kong.VersionFlag `name:"version" short:"v" help:"Print version and exit"`
	Start    StartCmd         `cmd:"" help:"Start ONTAP MCP server"`
	Generate GenerateCmd      `cmd:"" help:"Generate ONTAP MCP artifacts"`
}

type StartCmd struct {
	Host                 string   `default:"localhost" help:"Listening address"`
	Port                 int      `default:"8080" help:"Listening port" env:"ONTAP_MCP_PORT"`
	Transport            string   `enum:"http,stdio" default:"http" env:"ONTAP_MCP_TRANSPORT" help:"MCP transport, one of: ${enum}"`
	Catalog              string   `default:"" env:"ONTAP_MCP_CATALOG" help:"Path to an external ONTAP API catalog JSON file (overrides the embedded catalog)"`
	AllowUnauthenticated bool     `default:"false" env:"ONTAP_MCP_ALLOW_UNAUTHENTICATED" help:"Allow listening on non-loopback addresses without authentication configured"`
	CORSAllowedOrigins   []string `name:"cors-allowed-origins" env:"ONTAP_MCP_CORS_ALLOWED_ORIGINS" help:"Comma-separated list of allowed CORS origins (default: none; use '*' to allow all origins)"`
	BearerToken          string   `name:"bearer-token" env:"ONTAP_MCP_BEARER_TOKEN" help:"Static bearer token for HTTP authentication (prefer setting via ONTAP_MCP_BEARER_TOKEN env var)"`
	InspectTraffic       bool     `default:"false" help:"Inspect MCP HTTP traffic"`
	ReadOnly             bool     `default:"false" help:"Run MCP in read-only mode. This disables all tool calls that modify ONTAP state."`
	Stateless            bool     `default:"false" help:"Run in stateless mode (no mcp-session-id header validation). Required when deploying behind proxies or gateways that don't preserve session headers, e.g. on-premises data gateways."`
	JSONResponse         bool     `default:"false" help:"Respond with application/json instead of text/event-stream. Required when deploying behind proxies or gateways that do not relay SSE/chunked responses, e.g. on-premises data gateways."`
}

func (a *StartCmd) Run(cli *CLI) error {
	logger := cli.logger
	if logger == nil {
		var err error
		logger, err = newLogger(cli.LogLevel, cli.LogFormat, os.Stderr)
		if err != nil {
			return err
		}
		slog.SetDefault(logger)
	}

	abs, err := filepath.Abs(cli.ConfigPath)
	if err != nil {
		return fmt.Errorf("failed to Abs config path=%s err=%w", cli.ConfigPath, err)
	}
	logger.Info("Reading config", slog.String("path", abs))
	cfg, err := config.ReadConfig(cli.ConfigPath)
	if err != nil {
		return fmt.Errorf("failed to read config path=%s err=%w", cli.ConfigPath, err)
	}
	for _, name := range slices.Sorted(maps.Keys(cfg.Skipped)) {
		logger.Info("skipping poller", slog.String("poller", name), slog.String("reason", cfg.Skipped[name]))
	}
	if len(cfg.Pollers) == 0 && len(cfg.Skipped) > 0 {
		logger.Warn("no ONTAP pollers left after filtering config", slog.String("path", abs))
	}
	logger.Debug("tool mode", slog.String("tool_mode", cli.ToolMode))
	if cli.ToolMode != "multiplex" {
		logger.Warn("tool-mode values legacy and both are deprecated and will be removed in the next release; use multiplex", slog.String("tool_mode", cli.ToolMode))
	}

	opts := server.Options{
		Host:                 cli.Start.Host,
		Port:                 cli.Start.Port,
		Transport:            cli.Start.Transport,
		CatalogPath:          cli.Start.Catalog,
		AllowUnauthenticated: cli.Start.AllowUnauthenticated,
		CORSAllowedOrigins:   cli.Start.CORSAllowedOrigins,
		BearerToken:          cli.Start.BearerToken,
		InspectTraffic:       cli.Start.InspectTraffic,
		ReadOnly:             cli.Start.ReadOnly,
		Stateless:            cli.Start.Stateless,
		JSONResponse:         cli.Start.JSONResponse,
		ToolMode:             cli.ToolMode,
	}

	app, err := server.NewApp(cfg, opts, logger)
	if err != nil {
		return err
	}
	return app.StartServer()
}

func Parse() {
	aCli := &CLI{}
	ctx := kong.Parse(aCli,
		kong.Name("ontap-mcp"),
		kong.Description("NetApp ONTAP MCP server"),
		kong.UsageOnError(),
		kong.ConfigureHelp(kong.HelpOptions{
			Compact: true,
		}),
		kong.Vars{"version": version.String()},
	)
	err := ctx.Run(aCli)
	ctx.FatalIfErrorf(err)
}

func parseLogLevel(levelStr string) (slog.Level, error) {
	switch strings.ToLower(strings.TrimSpace(levelStr)) {
	case "", "info":
		return slog.LevelInfo, nil
	case "debug":
		return slog.LevelDebug, nil
	case "warn", "warning":
		return slog.LevelWarn, nil
	case "error":
		return slog.LevelError, nil
	default:
		return slog.LevelInfo, fmt.Errorf("invalid log level %q: must be one of debug, info, warn, error", levelStr)
	}
}

func newLogger(levelStr, format string, w io.Writer) (*slog.Logger, error) {
	if w == nil {
		w = os.Stderr
	}
	level, err := parseLogLevel(levelStr)
	if err != nil {
		return nil, err
	}

	opts := &slog.HandlerOptions{
		Level:     level,
		AddSource: true,
		ReplaceAttr: func(_ []string, a slog.Attr) slog.Attr {
			if a.Key == slog.SourceKey {
				if source, ok := a.Value.Any().(*slog.Source); ok && source != nil {
					source.File = filepath.Base(source.File)
				}
			}
			return a
		},
	}

	var handler slog.Handler
	switch strings.ToLower(strings.TrimSpace(format)) {
	case "", "text":
		handler = slog.NewTextHandler(w, opts)
	case "json":
		handler = slog.NewJSONHandler(w, opts)
	default:
		return nil, fmt.Errorf("invalid log format %q: must be one of text, json", format)
	}

	return slog.New(handler), nil
}
