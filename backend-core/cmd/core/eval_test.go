package main

import (
	"context"
	"log/slog"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/config"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/telemetry"
)

// stubRuntime is a runtime whose dependencies are unreachable: any command that opens one fails loudly, so a test
// that passes proved the command stopped before it.
func stubRuntime(cfg config.EvalConfig) func(context.Context) (*coreRuntime, error) {
	return func(context.Context) (*coreRuntime, error) {
		return &coreRuntime{
			cfg:       config.Config{DatabaseURL: "postgres://invalid:invalid@127.0.0.1:1/none", Eval: cfg, ShutdownTimeout: time.Second},
			log:       slog.New(slog.DiscardHandler),
			telemetry: telemetry.Telemetry{Shutdown: func(context.Context) error { return nil }},
		}, nil
	}
}

func TestEval_RunRefusesWithoutAJudgeModelBeforeOpeningAnyDependency(t *testing.T) {
	args := []string{"run", "--label", "m6-test", "--agent", "m6-eval-agent-baseline", "--out", "report.json"}
	err := executeCommandWith(context.Background(), "eval", args, stubRuntime(config.EvalConfig{}))
	require.ErrorIs(t, err, errors.ErrEvalJudgeNotConfigured, "serve and worker start without a judge; the eval subcommands do not")
}

func TestEval_EstimateAlsoNeedsTheJudgeModel(t *testing.T) {
	err := executeCommandWith(context.Background(), "eval", []string{"estimate"}, stubRuntime(config.EvalConfig{JudgeModelID: "not-an-id"}))
	require.ErrorIs(t, err, errors.ErrEvalJudgeNotConfigured)
}

func TestEval_SetupDoesNotRequireAJudgeModel(t *testing.T) {
	err := executeCommandWith(context.Background(), "eval", []string{"setup"}, stubRuntime(config.EvalConfig{}))
	require.ErrorContains(t, err, "--variant", "it fails on its own missing flag, not on the judge")
	require.NotErrorIs(t, err, errors.ErrEvalJudgeNotConfigured)
}

func TestEval_AnUnknownSubcommandNamesTheUsage(t *testing.T) {
	err := executeCommandWith(context.Background(), "eval", []string{"frobnicate"}, stubRuntime(config.EvalConfig{}))
	require.ErrorContains(t, err, evalUsageMessage)
	err = executeCommandWith(context.Background(), "eval", nil, stubRuntime(config.EvalConfig{}))
	require.ErrorContains(t, err, evalUsageMessage)
}

func TestParseEvalRunFlags_RequireALabelAnAgentAndAnOutputFile(t *testing.T) {
	for _, args := range [][]string{
		{"--agent", "a", "--out", "o.json"},
		{"--label", "l", "--out", "o.json"},
		{"--label", "l", "--agent", "a"},
		{"--label", "l", "--agent", "a", "--out", "o.json", "--repeats", "0"},
		{"--label", "l", "--agent", "a", "--out", "o.json", "--toggles", "NOEQUALS"},
	} {
		_, err := parseEvalRunFlags(args)
		require.Error(t, err, args)
	}
}

func TestParseEvalRunFlags_DefaultsMatchTheGoldenLayoutAndThreeRepeats(t *testing.T) {
	opts, err := parseEvalRunFlags([]string{"--label", "m6-6.2-2-before", "--agent", "m6-eval-agent-baseline", "--out", "docs/golden/reports/m6-6.2-2-before-e2e.json",
		"--toggles", "CORE_CHAT_FOLLOWUP_REWRITE_ENABLED=false", "--measures-from", "docs/golden/reports/m6-6.2-2-before-retrieval.json", "--baseline-run-usd", "0.03"})
	require.NoError(t, err)
	require.Equal(t, "../docs/golden/set.jsonl", opts.set)
	require.Equal(t, "../docs/golden/set.frozen.json", opts.frozen)
	require.Equal(t, 3, opts.repeats)
	require.Equal(t, map[string]string{"CORE_CHAT_FOLLOWUP_REWRITE_ENABLED": "false"}, opts.toggles)
	require.InDelta(t, 0.03, opts.baselineRunUSD, 1e-9)
	require.Equal(t, "docs/golden/reports/m6-6.2-2-before-retrieval.json", opts.measuresFrom)
}

func TestParseEvalSetupFlags_RequireAVariantAndDefaultToTheGoldenLayout(t *testing.T) {
	_, err := parseEvalSetupFlags(nil)
	require.ErrorContains(t, err, "--variant")
	opts, err := parseEvalSetupFlags([]string{"--variant", "baseline"})
	require.NoError(t, err)
	require.Equal(t, "../docs/golden/manifest.json", opts.manifest)
	require.Equal(t, "../docs/golden/sources", opts.sources)
	require.Equal(t, "../docs/golden/setup-state.json", opts.state)
	require.True(t, opts.externalParsing)
}

func TestEvalReportPath_RefusesToWriteIntoAMissingDirectory(t *testing.T) {
	require.Error(t, ensureReportDir("nonexistent-dir-for-eval-test/report.json"))
}
