package cmd

import (
	"testing"
	"time"

	"github.com/alecthomas/kong"
)

func TestStartCmdFlags(t *testing.T) {
	t.Run("defaults", func(t *testing.T) {
		var cli CLI
		parser, err := kong.New(&cli)
		if err != nil {
			t.Fatalf("kong.New: %v", err)
		}
		if _, err := parser.Parse([]string{"start"}); err != nil {
			t.Fatalf("Parse: %v", err)
		}
		if cli.Start.JobTimeout != 0 {
			t.Errorf("JobTimeout = %v, want 0", cli.Start.JobTimeout)
		}
		if cli.Start.NoTelemetry {
			t.Errorf("NoTelemetry = true, want false")
		}
	})

	t.Run("cli flags", func(t *testing.T) {
		var cli CLI
		parser, err := kong.New(&cli)
		if err != nil {
			t.Fatalf("kong.New: %v", err)
		}
		if _, err := parser.Parse([]string{"start", "--job-timeout", "7m", "--no-telemetry"}); err != nil {
			t.Fatalf("Parse: %v", err)
		}
		if cli.Start.JobTimeout != 7*time.Minute {
			t.Errorf("JobTimeout = %v, want 7m", cli.Start.JobTimeout)
		}
		if !cli.Start.NoTelemetry {
			t.Errorf("NoTelemetry = false, want true")
		}
	})

	t.Run("env vars", func(t *testing.T) {
		t.Setenv("ONTAP_MCP_JOB_TIMEOUT", "4m30s")
		t.Setenv("ONTAP_MCP_NO_TELEMETRY", "true")

		var cli CLI
		parser, err := kong.New(&cli)
		if err != nil {
			t.Fatalf("kong.New: %v", err)
		}
		if _, err := parser.Parse([]string{"start"}); err != nil {
			t.Fatalf("Parse: %v", err)
		}
		if cli.Start.JobTimeout != 4*time.Minute+30*time.Second {
			t.Errorf("JobTimeout = %v, want 4m30s", cli.Start.JobTimeout)
		}
		if !cli.Start.NoTelemetry {
			t.Errorf("NoTelemetry = false, want true")
		}
	})
}
