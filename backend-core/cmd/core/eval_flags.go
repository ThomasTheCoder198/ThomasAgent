package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"

	apperrors "github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	evalutil "github.com/thomasthecoder198/thomastheragx/backend-core/internal/eval/util"
)

// The golden layout (index R2): everything the eval subcommands read or write lives under docs/golden, gitignored.
const (
	goldenDir        = "../docs/golden"
	defaultSetFile   = goldenDir + "/set.jsonl"
	defaultFrozen    = goldenDir + "/set.frozen.json"
	defaultManifest  = goldenDir + "/manifest.json"
	defaultSources   = goldenDir + "/sources"
	defaultSetupFile = goldenDir + "/setup-state.json"
	defaultRepeats   = 3
	reportDirMode    = 0o755
)

// evalRunOptions are the flags of `core eval run`; estimate shares the set, repeats and baseline cost.
type evalRunOptions struct {
	set, frozen, label, agent, out string
	measuresFrom                   string
	repeats                        int
	baselineRunUSD                 float64
	toggles                        map[string]string
}

type evalSetupOptions struct {
	variant, manifest, sources, state string
	externalParsing                   bool
}

func newFlagSet(name string) *flag.FlagSet {
	fs := flag.NewFlagSet("core eval "+name, flag.ContinueOnError)
	fs.SetOutput(io.Discard) // the returned error carries the message; the usage line is printed once by the caller
	return fs
}

func parseEvalRunFlags(args []string) (evalRunOptions, error) {
	fs := newFlagSet("run")
	var opts evalRunOptions
	var toggles string
	fs.StringVar(&opts.set, "set", defaultSetFile, "golden set (JSONL)")
	fs.StringVar(&opts.frozen, "frozen", defaultFrozen, "freeze record whose setSha256 the report carries")
	fs.StringVar(&opts.label, "label", "", "report label, e.g. m6-6.2-2-before")
	fs.StringVar(&opts.agent, "agent", "", "name of the Agent to ask, e.g. m6-eval-agent-baseline")
	fs.StringVar(&opts.out, "out", "", "report path, e.g. docs/golden/reports/<label>-e2e.json")
	fs.StringVar(&opts.measuresFrom, "measures-from", "", "paired retrieval report whose measures block is copied")
	fs.IntVar(&opts.repeats, "repeats", defaultRepeats, "judge repeats per metric")
	fs.Float64Var(&opts.baselineRunUSD, "baseline-run-usd", 0, "cost of one chat run in the baseline (0: estimate the judge part only)")
	fs.StringVar(&toggles, "toggles", "", "K=V,K2=V2 recorded verbatim in the report")
	if err := fs.Parse(args); err != nil {
		return evalRunOptions{}, fmt.Errorf("%w: %w", apperrors.ErrEvalUsage, err)
	}
	var err error
	if opts.toggles, err = evalutil.ParseToggles(toggles); err != nil {
		return evalRunOptions{}, err
	}
	return opts, opts.validate()
}

func (o evalRunOptions) validate() error {
	switch {
	case o.label == "":
		return fmt.Errorf("%w: --label is required", apperrors.ErrEvalUsage)
	case o.agent == "":
		return fmt.Errorf("%w: --agent is required", apperrors.ErrEvalUsage)
	case o.out == "":
		return fmt.Errorf("%w: --out is required", apperrors.ErrEvalUsage)
	case o.repeats < 1:
		return fmt.Errorf("%w: --repeats must be at least 1", apperrors.ErrEvalUsage)
	case o.baselineRunUSD < 0:
		return fmt.Errorf("%w: --baseline-run-usd must not be negative", apperrors.ErrEvalUsage)
	}
	return nil
}

func parseEvalEstimateFlags(args []string) (evalRunOptions, error) {
	fs := newFlagSet("estimate")
	var opts evalRunOptions
	fs.StringVar(&opts.set, "set", defaultSetFile, "golden set (JSONL)")
	fs.IntVar(&opts.repeats, "repeats", defaultRepeats, "judge repeats per metric")
	fs.Float64Var(&opts.baselineRunUSD, "baseline-run-usd", 0, "cost of one chat run in the baseline (0: estimate the judge part only)")
	if err := fs.Parse(args); err != nil {
		return evalRunOptions{}, fmt.Errorf("%w: %w", apperrors.ErrEvalUsage, err)
	}
	if opts.repeats < 1 || opts.baselineRunUSD < 0 {
		return evalRunOptions{}, fmt.Errorf("%w: --repeats must be at least 1 and --baseline-run-usd not negative", apperrors.ErrEvalUsage)
	}
	return opts, nil
}

func parseEvalSetupFlags(args []string) (evalSetupOptions, error) {
	fs := newFlagSet("setup")
	var opts evalSetupOptions
	fs.StringVar(&opts.variant, "variant", "", "KB and Agent variant: baseline, 6.3-2-after, ...")
	fs.StringVar(&opts.manifest, "manifest", defaultManifest, "golden manifest")
	fs.StringVar(&opts.sources, "sources", defaultSources, "directory of the stored binaries")
	fs.StringVar(&opts.state, "state", defaultSetupFile, "resume state file")
	fs.BoolVar(&opts.externalParsing, "external-parsing", true, "external (Datalab) parsing when setup has to create the org")
	if err := fs.Parse(args); err != nil {
		return evalSetupOptions{}, fmt.Errorf("%w: %w", apperrors.ErrEvalUsage, err)
	}
	if opts.variant == "" {
		return evalSetupOptions{}, fmt.Errorf("%w: --variant is required (baseline, 6.3-2-after, ...)", apperrors.ErrEvalUsage)
	}
	return opts, nil
}

// ensureReportDir makes sure the report can be written before any money is spent: the directory of path must exist
// (or be creatable, for the default docs/golden/reports).
func ensureReportDir(path string) error {
	dir := filepath.Dir(path)
	if info, err := os.Stat(dir); err == nil && info.IsDir() {
		return nil
	}
	if filepath.Base(dir) != "reports" {
		return fmt.Errorf("eval: report directory %s does not exist", dir)
	}
	if err := os.MkdirAll(dir, reportDirMode); err != nil {
		return fmt.Errorf("eval: create report directory: %w", err)
	}
	return nil
}
