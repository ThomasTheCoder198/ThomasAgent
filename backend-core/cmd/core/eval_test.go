package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"log/slog"
	"os"
	"path/filepath"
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

func TestParseEvalRunFlags_ScoreRegeneratedIsOffUnlessAsked(t *testing.T) {
	base := []string{"--label", "l", "--agent", "a", "--out", "o.json"}
	opts, err := parseEvalRunFlags(base)
	require.NoError(t, err)
	require.False(t, opts.scoreRegenerated)
	opts, err = parseEvalRunFlags(append(base, "--score-regenerated"))
	require.NoError(t, err)
	require.True(t, opts.scoreRegenerated)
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

func TestParseEvalFlags_IDsSelectASubsetOfTheSetForRunAndEstimate(t *testing.T) {
	run, err := parseEvalRunFlags([]string{"--label", "l", "--agent", "a", "--out", "o.json", "--ids", "g-3,g-1"})
	require.NoError(t, err)
	require.Equal(t, []string{"g-3", "g-1"}, run.ids)
	estimate, err := parseEvalEstimateFlags([]string{"--ids", "g-3"})
	require.NoError(t, err)
	require.Equal(t, []string{"g-3"}, estimate.ids)
	_, err = parseEvalRunFlags([]string{"--label", "l", "--agent", "a", "--out", "o.json", "--ids", "g-1,g-1"})
	require.ErrorIs(t, err, errors.ErrEvalUsage)
	defaults, err := parseEvalRunFlags([]string{"--label", "l", "--agent", "a", "--out", "o.json"})
	require.NoError(t, err)
	require.Empty(t, defaults.ids)
}

func TestLoadRunInputs_ASubsetKeepsTheFrozenSetHash(t *testing.T) {
	dir := t.TempDir()
	set := filepath.Join(dir, "set.jsonl")
	raw := `{"id":"g-1","lang":"vi","category":"A4","question":"a","expected":[]}` + "\n" +
		`{"id":"g-2","lang":"vi","category":"A4","question":"b","expected":[]}` + "\n"
	require.NoError(t, os.WriteFile(set, []byte(raw), 0o600))
	sum := sha256.Sum256([]byte(raw))
	frozen := filepath.Join(dir, "set.frozen.json")
	require.NoError(t, os.WriteFile(frozen, []byte(`{"setSha256":"`+hex.EncodeToString(sum[:])+`"}`), 0o600))
	opts := evalRunOptions{set: set, frozen: frozen, out: filepath.Join(dir, "r.json"), ids: []string{"g-2"}}

	in, err := loadRunInputs(opts)

	require.NoError(t, err)
	require.Len(t, in.items, 1)
	require.Equal(t, "g-2", in.items[0].ID)
	require.Equal(t, hex.EncodeToString(sum[:]), in.setSha, "the report keeps the hash of the whole frozen set, so compare matches it")
	opts.ids = []string{"g-404"}
	_, err = loadRunInputs(opts)
	require.ErrorIs(t, err, errors.ErrEvalUsage)
}

func TestParseEvalRunFlags_PairsOutputStaysInIgnoredGoldenDirectory(t *testing.T) {
	t.Chdir("../..") // the CLI paths are relative to backend-core
	base := []string{"--label", "baseline", "--agent", "eval-agent", "--out", "report.json", "--pairs-out"}
	good, err := parseEvalRunFlags(append(append([]string{}, base...), "../docs/golden/pairs.jsonl"))
	require.NoError(t, err)
	require.Equal(t, "../docs/golden/pairs.jsonl", good.pairsOut)
	_, err = parseEvalRunFlags(append(append([]string{}, base...), "pairs.jsonl"))
	require.ErrorIs(t, err, errors.ErrEvalUsage)
	_, err = parseEvalRunFlags([]string{"--label", "baseline", "--agent", "eval-agent", "--out", "../docs/golden/pairs.jsonl", "--pairs-out", "../docs/golden/pairs.jsonl"})
	require.ErrorIs(t, err, errors.ErrEvalUsage)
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

func TestEval_JevSweepNeedsTheJudgeModelAndItsFlags(t *testing.T) {
	err := executeCommandWith(context.Background(), "eval", []string{"jev-sweep", "--agent", "a", "--thresholds", "0.5", "--out", "s.json"}, stubRuntime(config.EvalConfig{}))
	require.ErrorIs(t, err, errors.ErrEvalJudgeNotConfigured, "the citation half scores with the judge")
}

func TestParseEvalJevSweepFlags_RequireAnAgentThresholdsAndAnOutputFile(t *testing.T) {
	for _, args := range [][]string{
		{"--thresholds", "0.5", "--out", "s.json"},
		{"--agent", "a", "--out", "s.json"},
		{"--agent", "a", "--thresholds", "0.5"},
		{"--agent", "a", "--thresholds", "0.5,2", "--out", "s.json"},
	} {
		_, err := parseEvalJevSweepFlags(args)
		require.ErrorIs(t, err, errors.ErrEvalUsage, "%v", args)
	}
}

func TestParseEvalJevSweepFlags_DefaultsToTheGoldenLayoutAndNoPairs(t *testing.T) {
	opts, err := parseEvalJevSweepFlags([]string{"--agent", "a", "--thresholds", "0.5,0.9", "--out", "s.json"})
	require.NoError(t, err)
	require.Equal(t, defaultSetFile, opts.set)
	require.Equal(t, defaultFrozen, opts.frozen)
	require.Equal(t, []float64{0.5, 0.9}, opts.thresholds)
	require.Empty(t, opts.pairs, "the citation half runs only when --pairs names a file")
}

func TestParseEvalExportCandidatesFlags_NeedAnOrgAndKeepTheContentUnderTheIgnoredGoldenDirectory(t *testing.T) {
	t.Chdir("../..")
	_, err := parseEvalExportCandidatesFlags(nil)
	require.ErrorIs(t, err, errors.ErrEvalUsage, "--org is required")
	_, err = parseEvalExportCandidatesFlags([]string{"--org", "org-a", "--out", "elsewhere/candidates.jsonl"})
	require.ErrorIs(t, err, errors.ErrEvalUsage, "candidate text is content: only docs/golden is ignored by git")
	opts, err := parseEvalExportCandidatesFlags([]string{"--org", "org-a"})
	require.NoError(t, err)
	require.Equal(t, "org-a", opts.org)
	require.Equal(t, defaultCandidatesFile, opts.out)
}

func TestParseEvalExportCandidatesFlags_RejectsLinkedDirectoryOutsideGolden(t *testing.T) {
	t.Chdir("../..")
	root, err := filepath.Abs(goldenDir)
	require.NoError(t, err)
	link := filepath.Join(root, "candidate-export-link-"+t.Name())
	// A directory link under docs/golden must not redirect copied conversation text outside it.
	if err := os.Symlink(t.TempDir(), link); err != nil {
		t.Skipf("directory symlink unavailable: %v", err)
	}
	t.Cleanup(func() { _ = os.Remove(link) })
	_, err = parseEvalExportCandidatesFlags([]string{"--org", "org-a", "--out", filepath.Join(link, "candidates.jsonl")})
	require.ErrorIs(t, err, errors.ErrEvalUsage)
}

func TestEval_ExportCandidatesDoesNotNeedAJudgeModel(t *testing.T) {
	err := executeCommandWith(context.Background(), "eval", []string{"export-candidates"}, stubRuntime(config.EvalConfig{}))
	require.ErrorContains(t, err, "--org", "it fails on its own missing flag, not on the judge")
	require.NotErrorIs(t, err, errors.ErrEvalJudgeNotConfigured)
}
