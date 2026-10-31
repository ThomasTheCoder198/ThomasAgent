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
	// defaultCandidatesFile holds copied conversation text, so it lives under the ignored docs/golden.
	defaultCandidatesFile = goldenDir + "/candidates.jsonl"
	defaultRepeats        = 3
	reportDirMode         = 0o755
)

// evalRunOptions are the flags of `core eval run`; estimate shares the set, repeats and baseline cost.
type evalRunOptions struct {
	set, frozen, label, agent, out string
	measuresFrom                   string
	pairsOut                       string
	// ids limits the run to these items of the frozen set (empty: all); the report keeps the whole set's hash.
	ids []string
	// scoreRegenerated judges the regenerated answer of an item that has one (M6 6.2-3).
	scoreRegenerated bool
	repeats          int
	baselineRunUSD   float64
	toggles          map[string]string
}

// evalJevSweepOptions are the flags of `core eval jev-sweep` (spike 4b). pairs is optional: without it only the
// router half runs.
type evalJevSweepOptions struct {
	set, frozen, agent, pairs, out string
	thresholds                     []float64
}

type evalSetupOptions struct {
	variant, manifest, sources, state string
	externalParsing                   bool
}

// evalExportCandidatesOptions are the flags of `core eval export-candidates`.
type evalExportCandidatesOptions struct{ org, out string }

func newFlagSet(name string) *flag.FlagSet {
	fs := flag.NewFlagSet("core eval "+name, flag.ContinueOnError)
	fs.SetOutput(io.Discard) // the returned error carries the message; the usage line is printed once by the caller
	return fs
}

func parseEvalRunFlags(args []string) (evalRunOptions, error) {
	fs := newFlagSet("run")
	var opts evalRunOptions
	var toggles, ids string
	fs.StringVar(&opts.set, "set", defaultSetFile, "golden set (JSONL)")
	fs.StringVar(&opts.frozen, "frozen", defaultFrozen, "freeze record whose setSha256 the report carries")
	fs.StringVar(&opts.label, "label", "", "report label, e.g. m6-6.2-2-before")
	fs.StringVar(&opts.agent, "agent", "", "name of the Agent to ask, e.g. m6-eval-agent-baseline")
	fs.StringVar(&opts.out, "out", "", "report path, e.g. docs/golden/reports/<label>-e2e.json")
	fs.StringVar(&opts.measuresFrom, "measures-from", "", "paired retrieval report whose measures block is copied")
	fs.StringVar(&opts.pairsOut, "pairs-out", "", "write A2/A6 cited claim/evidence pairs as JSONL under docs/golden for jev-sweep")
	fs.IntVar(&opts.repeats, "repeats", defaultRepeats, "judge repeats per metric")
	fs.Float64Var(&opts.baselineRunUSD, "baseline-run-usd", 0, "cost of one chat run in the baseline (0: estimate the judge part only)")
	fs.StringVar(&toggles, "toggles", "", "K=V,K2=V2 recorded verbatim in the report")
	fs.BoolVar(&opts.scoreRegenerated, "score-regenerated", false, "judge the regenerated answer (data-citation-regenerated) of an item that has one instead of the flagged answer")
	fs.StringVar(&ids, "ids", "", "g-1,g-2 run only these items of the set (default: all); the report keeps the frozen set's hash")
	if err := fs.Parse(args); err != nil {
		return evalRunOptions{}, fmt.Errorf("%w: %w", apperrors.ErrEvalUsage, err)
	}
	var err error
	if opts.toggles, err = evalutil.ParseToggles(toggles); err != nil {
		return evalRunOptions{}, err
	}
	if opts.ids, err = evalutil.ParseIDs(ids); err != nil {
		return evalRunOptions{}, fmt.Errorf("%w: %w", apperrors.ErrEvalUsage, err)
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
	return validatePairsOut(o.pairsOut, o.out)
}

func validatePairsOut(pairsOut, reportOut string) error {
	if pairsOut == "" {
		return nil
	}
	root, err := filepath.Abs(goldenDir)
	if err != nil {
		return err
	}
	path, err := filepath.Abs(pairsOut)
	if err != nil {
		return err
	}
	reportPath, err := filepath.Abs(reportOut)
	if err != nil {
		return err
	}
	if path == reportPath {
		return fmt.Errorf("%w: --pairs-out must differ from --out", apperrors.ErrEvalUsage)
	}
	rel, err := filepath.Rel(root, path)
	if err != nil || !filepath.IsLocal(rel) {
		return fmt.Errorf("%w: --pairs-out must be under %s", apperrors.ErrEvalUsage, goldenDir)
	}
	return validatePairsFilePath(path)
}

func validatePairsFilePath(path string) error {
	if info, err := os.Stat(path); err == nil && info.IsDir() {
		return fmt.Errorf("%w: --pairs-out must be a file", apperrors.ErrEvalUsage)
	}
	if _, err := os.Stat(filepath.Dir(path)); err != nil {
		return fmt.Errorf("%w: --pairs-out directory must exist: %w", apperrors.ErrEvalUsage, err)
	}
	return nil
}

func parseEvalEstimateFlags(args []string) (evalRunOptions, error) {
	fs := newFlagSet("estimate")
	var opts evalRunOptions
	fs.StringVar(&opts.set, "set", defaultSetFile, "golden set (JSONL)")
	fs.IntVar(&opts.repeats, "repeats", defaultRepeats, "judge repeats per metric")
	fs.Float64Var(&opts.baselineRunUSD, "baseline-run-usd", 0, "cost of one chat run in the baseline (0: estimate the judge part only)")
	var ids string
	fs.StringVar(&ids, "ids", "", "g-1,g-2 estimate only these items of the set (default: all)")
	if err := fs.Parse(args); err != nil {
		return evalRunOptions{}, fmt.Errorf("%w: %w", apperrors.ErrEvalUsage, err)
	}
	if opts.repeats < 1 || opts.baselineRunUSD < 0 {
		return evalRunOptions{}, fmt.Errorf("%w: --repeats must be at least 1 and --baseline-run-usd not negative", apperrors.ErrEvalUsage)
	}
	var err error
	if opts.ids, err = evalutil.ParseIDs(ids); err != nil {
		return evalRunOptions{}, fmt.Errorf("%w: %w", apperrors.ErrEvalUsage, err)
	}
	return opts, nil
}

func parseEvalJevSweepFlags(args []string) (evalJevSweepOptions, error) {
	fs := newFlagSet("jev-sweep")
	var opts evalJevSweepOptions
	var thresholds string
	fs.StringVar(&opts.set, "set", defaultSetFile, "golden set (JSONL)")
	fs.StringVar(&opts.frozen, "frozen", defaultFrozen, "freeze record whose setSha256 the report carries")
	fs.StringVar(&opts.agent, "agent", "", "name of the Agent whose instructions and KB name the router is given")
	fs.StringVar(&thresholds, "thresholds", "", "router thresholds, e.g. 0.5,0.55,...,0.95")
	fs.StringVar(&opts.pairs, "pairs", "", "JSONL of {claim, evidence} pairs for the citation half (omit to skip it)")
	fs.StringVar(&opts.out, "out", "", "report path, e.g. docs/golden/reports/s4b.json")
	if err := fs.Parse(args); err != nil {
		return evalJevSweepOptions{}, fmt.Errorf("%w: %w", apperrors.ErrEvalUsage, err)
	}
	if opts.agent == "" || opts.out == "" {
		return evalJevSweepOptions{}, fmt.Errorf("%w: --agent and --out are required", apperrors.ErrEvalUsage)
	}
	var err error
	if opts.thresholds, err = evalutil.ParseThresholds(thresholds); err != nil {
		return evalJevSweepOptions{}, fmt.Errorf("%w: %w", apperrors.ErrEvalUsage, err)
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

func parseEvalExportCandidatesFlags(args []string) (evalExportCandidatesOptions, error) {
	fs := newFlagSet(evalExportCommand)
	var opts evalExportCandidatesOptions
	fs.StringVar(&opts.org, "org", "", "organization id whose eval candidates are exported")
	fs.StringVar(&opts.out, "out", defaultCandidatesFile, "JSONL file to write, under docs/golden")
	if err := fs.Parse(args); err != nil {
		return evalExportCandidatesOptions{}, fmt.Errorf("%w: %w", apperrors.ErrEvalUsage, err)
	}
	if opts.org == "" {
		return evalExportCandidatesOptions{}, fmt.Errorf("%w: --org is required", apperrors.ErrEvalUsage)
	}
	if err := validateCandidatesOut(opts.out); err != nil {
		return evalExportCandidatesOptions{}, err
	}
	return opts, nil
}

// validateCandidatesOut keeps candidate text (content) inside the git-ignored golden directory.
func validateCandidatesOut(out string) error {
	root, err := filepath.Abs(goldenDir)
	if err != nil {
		return err
	}
	resolvedRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return fmt.Errorf("%w: --out directory is unavailable: %w", apperrors.ErrEvalUsage, err)
	}
	if resolvedRoot != root {
		return fmt.Errorf("%w: %s must be a directory, not a link", apperrors.ErrEvalUsage, goldenDir)
	}
	path, err := filepath.Abs(out)
	if err != nil {
		return err
	}
	parent, err := filepath.EvalSymlinks(filepath.Dir(path))
	if err != nil {
		return fmt.Errorf("%w: --out directory is unavailable: %w", apperrors.ErrEvalUsage, err)
	}
	if rel, err := filepath.Rel(root, parent); err != nil || (!filepath.IsLocal(rel) && rel != ".") {
		return fmt.Errorf("%w: --out must be under %s", apperrors.ErrEvalUsage, goldenDir)
	}
	return nil
}
