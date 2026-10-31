package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"time"

	agentmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/agent/model"
	apperrors "github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	evalmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/eval/model"
	evalservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/eval/service"
	evalutil "github.com/thomasthecoder198/thomastheragx/backend-core/internal/eval/util"
	orgmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/organization/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/tenant"
)

const (
	evalSetupCommand    = "setup"
	evalEstimateCommand = "estimate"
	evalRunCommand      = "run"
	evalJevSweepCommand = "jev-sweep"
	evalExportCommand   = "export-candidates"
	evalUsageMessage    = "usage: core eval <setup|estimate|run|jev-sweep|export-candidates> [flags]"
)

// runEval dispatches the `core eval` subcommands. Flags are parsed first, and every subcommand but setup checks the
// judge model before it opens a database or a provider: serve and worker start without one, the eval does not.
func (rt *coreRuntime) runEval(ctx context.Context, args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("%w; %s", apperrors.ErrEvalUsage, evalUsageMessage)
	}
	rest := args[1:]
	switch args[0] {
	case evalSetupCommand:
		opts, err := parseEvalSetupFlags(rest)
		if err != nil {
			return err
		}
		return rt.evalSetup(ctx, opts)
	case evalExportCommand:
		opts, err := parseEvalExportCandidatesFlags(rest)
		if err != nil {
			return err
		}
		return rt.evalExportCandidates(ctx, opts)
	default:
		return rt.runJudgedEval(ctx, args[0], rest)
	}
}

// runJudgedEval dispatches the subcommands that score with the judge model.
func (rt *coreRuntime) runJudgedEval(ctx context.Context, command string, rest []string) error {
	switch command {
	case evalEstimateCommand:
		opts, err := parseEvalEstimateFlags(rest)
		if err != nil {
			return err
		}
		return rt.withJudge(func() error { return rt.evalEstimate(ctx, opts) })
	case evalRunCommand:
		opts, err := parseEvalRunFlags(rest)
		if err != nil {
			return err
		}
		return rt.withJudge(func() error { return rt.evalRun(ctx, opts) })
	case evalJevSweepCommand:
		opts, err := parseEvalJevSweepFlags(rest)
		if err != nil {
			return err
		}
		return rt.withJudge(func() error { return rt.evalJevSweep(ctx, opts) })
	default:
		return fmt.Errorf("%w; %s", apperrors.ErrEvalUsage, evalUsageMessage)
	}
}

func (rt *coreRuntime) withJudge(run func() error) error {
	if err := evalservice.ValidateJudge(rt.cfg.Eval); err != nil {
		return err
	}
	return run()
}

// printJSON writes one indented JSON document to stdout: what a coordinator reads and a script parses.
func printJSON(v any) error {
	encoder := json.NewEncoder(os.Stdout)
	encoder.SetIndent("", " ")
	return encoder.Encode(v)
}

func (rt *coreRuntime) evalSetup(ctx context.Context, opts evalSetupOptions) error {
	docs, err := evalutil.ReadManifest(opts.manifest, opts.sources)
	if err != nil {
		return err
	}
	deps, err := rt.openEvalDeps(ctx)
	if err != nil {
		return err
	}
	defer deps.close()
	setup := evalservice.NewSetupService(evalservice.SetupDeps{
		Orgs: deps.orgs, KBs: deps.kbClient(), Agents: deps.agents, State: evalutil.NewSnapshotStore(opts.state), Cfg: rt.cfg.Eval,
	})
	result, setupErr := setup.Setup(tenant.WithID(ctx, tenant.PlatformID), evalmodel.SetupInput{Variant: opts.variant, Documents: docs, ExternalParsing: opts.externalParsing})
	// What exists is printed also when setup stopped part-way: the coordinator reads which files still need a rerun.
	if err := printJSON(result); err != nil {
		return errors.Join(setupErr, err)
	}
	return setupErr
}

func (rt *coreRuntime) evalEstimate(ctx context.Context, opts evalRunOptions) error {
	items, _, err := evalutil.ReadSet(opts.set)
	if err != nil {
		return err
	}
	if items, err = selectItems(items, opts.ids); err != nil {
		return err
	}
	deps, err := rt.openEvalDeps(ctx)
	if err != nil {
		return err
	}
	defer deps.close()
	evalCtx, _, err := deps.evalOrgContext(ctx)
	if err != nil {
		return err
	}
	estimate, err := deps.runner(nil).Estimate(evalCtx, evalmodel.EstimateInput{
		Items: len(items), Repeats: opts.repeats, WarmupTurns: evalmodel.WarmupTurns(items), BaselineRunUSD: opts.baselineRunUSD,
	})
	if err != nil {
		return err
	}
	if err := printJSON(estimate); err != nil {
		return err
	}
	if !estimate.Fits {
		return fmt.Errorf("%w: %s", apperrors.ErrEvalBudgetRefused, estimate.Reason)
	}
	return nil
}

// runInputs is everything `run` reads from disk, checked before any dependency is opened or any money is spent.
type runInputs struct {
	items    []evalmodel.Item
	setSha   string
	measures json.RawMessage
}

// selectItems applies --ids after the freeze check, so a subset never changes the hash the report carries.
func selectItems(items []evalmodel.Item, ids []string) ([]evalmodel.Item, error) {
	picked, err := evalutil.SelectItems(items, ids)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", apperrors.ErrEvalUsage, err)
	}
	return picked, nil
}

func loadRunInputs(opts evalRunOptions) (runInputs, error) {
	items, setSha, err := evalutil.ReadSet(opts.set)
	if err != nil {
		return runInputs{}, err
	}
	frozen, err := evalutil.ReadFrozenSetSha256(opts.frozen)
	if err != nil {
		return runInputs{}, err
	}
	if frozen != setSha {
		return runInputs{}, fmt.Errorf("%w: %s", apperrors.ErrEvalSetChanged, opts.set)
	}
	if items, err = selectItems(items, opts.ids); err != nil {
		return runInputs{}, err
	}
	// A subset keeps the whole frozen set's hash: compare matches reports by it and then scores the common ids.
	in := runInputs{items: items, setSha: frozen}
	if opts.measuresFrom != "" {
		if in.measures, err = evalutil.ReadMeasures(opts.measuresFrom, frozen); err != nil {
			return runInputs{}, err
		}
	}
	return in, ensureReportDir(opts.out)
}

func (rt *coreRuntime) evalRun(ctx context.Context, opts evalRunOptions) error {
	inputs, err := loadRunInputs(opts)
	if err != nil {
		return err
	}
	deps, err := rt.openEvalDeps(ctx)
	if err != nil {
		return err
	}
	defer deps.close()
	evalCtx, orgID, err := deps.evalOrgContext(ctx)
	if err != nil {
		return err
	}
	agentID, err := deps.agentID(evalCtx, opts.agent)
	if err != nil {
		return err
	}
	driver, err := deps.loggedInDriver(evalCtx)
	if err != nil {
		return err
	}
	var pairs []evalmodel.Pair
	var pairsOut *[]evalmodel.Pair
	if opts.pairsOut != "" {
		pairsOut = &pairs
	}
	report, err := deps.runner(driver).Run(evalCtx, evalmodel.RunInput{
		Items: inputs.items, Repeats: opts.repeats, Label: opts.label, SetSha256: inputs.setSha, AgentID: agentID, OrgID: orgID,
		Toggles: opts.toggles, BaselineRunUSD: opts.baselineRunUSD, Measures: inputs.measures,
		CitationPairsOut: pairsOut, ScoreRegenerated: opts.scoreRegenerated,
	})
	if err != nil {
		return err
	}
	if err := writeEvalPairs(opts.pairsOut, pairs, report.Incomplete); err != nil {
		return err
	}
	return writeReport(opts.out, report)
}

func writeEvalPairs(path string, pairs []evalmodel.Pair, incomplete bool) error {
	if path == "" || incomplete {
		return nil
	}
	if len(pairs) == 0 {
		return fmt.Errorf("%w: no cited A2/A6 pairs to write", apperrors.ErrEvalUsage)
	}
	return evalutil.WritePairsAtomic(path, pairs)
}

// evalJevSweep is spike 4b: Jev's router at every threshold, and its citation check against the judge when --pairs
// names a file. Everything it reads from disk is checked before a dependency is opened or a call is made.
func (rt *coreRuntime) evalJevSweep(ctx context.Context, opts evalJevSweepOptions) error {
	inputs, err := loadRunInputs(evalRunOptions{set: opts.set, frozen: opts.frozen, out: opts.out})
	if err != nil {
		return err
	}
	var pairs []evalmodel.Pair
	if opts.pairs != "" {
		if pairs, err = evalutil.ReadPairs(opts.pairs); err != nil {
			return err
		}
	}
	deps, err := rt.openEvalDeps(ctx)
	if err != nil {
		return err
	}
	defer deps.close()
	evalCtx, _, err := deps.evalOrgContext(ctx)
	if err != nil {
		return err
	}
	agent, err := deps.agent(evalCtx, opts.agent)
	if err != nil {
		return err
	}
	result, err := sweepOnce(evalCtx, deps, agent, inputs.items, opts.thresholds, pairs)
	if err != nil {
		return err
	}
	return evalutil.WriteJSONAtomic(opts.out, evalmodel.SweepReport{
		Schema: evalmodel.SweepSchema, Kind: evalmodel.SweepKind, GeneratedAt: time.Now().UTC().Format(time.RFC3339),
		SetSha256: inputs.setSha, Result: result,
	})
}

// sweepOnce runs the router half and, when there are pairs, the citation half. The judge model is checked first
// (R7) because only the citation half needs it.
func sweepOnce(ctx context.Context, deps *evalDeps, agent agentmodel.Agent, items []evalmodel.Item, thresholds []float64, pairs []evalmodel.Pair) (evalmodel.SweepResult, error) {
	judge := deps.judge()
	if len(pairs) > 0 {
		if _, err := judge.Check(ctx); err != nil {
			return evalmodel.SweepResult{}, err
		}
	}
	sweeper, err := deps.sweeper(ctx, agent, judge)
	if err != nil {
		return evalmodel.SweepResult{}, err
	}
	result, err := sweeper.Sweep(ctx, items, thresholds)
	if err != nil || len(pairs) == 0 {
		return result, err
	}
	if result.Citation, err = sweeper.CitationAgreement(ctx, pairs); err != nil {
		return evalmodel.SweepResult{}, err
	}
	return result, nil
}

func writeReport(path string, report evalmodel.Report) error {
	if err := evalutil.WriteJSONAtomic(path, report); err != nil {
		return err
	}
	if report.Incomplete {
		// Written, flagged and loud: a budget limit stopped the run, so this report must not be compared.
		fmt.Fprintf(os.Stderr, "core eval: report %s is INCOMPLETE: a budget limit stopped the run; skipped %v\n", path, report.SkippedIDs)
	}
	return nil
}

// evalExportCandidates writes the org's eval candidates as schema-v2 lines for the owner to label. It spends nothing,
// so it needs no judge model; it reads the org it is told to, never a tenant taken from a candidate.
func (rt *coreRuntime) evalExportCandidates(ctx context.Context, opts evalExportCandidatesOptions) error {
	deps, err := rt.openEvalDeps(ctx)
	if err != nil {
		return err
	}
	defer deps.close()
	orgs, err := deps.orgs.ListOrganizations(tenant.WithID(ctx, tenant.PlatformID))
	if err != nil {
		return err
	}
	if !slices.ContainsFunc(orgs, func(org orgmodel.Organization) bool { return org.ID == opts.org }) {
		return fmt.Errorf("%w: organization %q", apperrors.ErrNotFound, opts.org)
	}
	lines, err := evalservice.NewCandidateExporter(deps.pool, deps.repos.CandidateRepo).Export(tenant.WithID(ctx, opts.org))
	if err != nil {
		return err
	}
	raw, err := evalutil.EncodeJSONL(lines)
	if err != nil {
		return err
	}
	if err := evalutil.WriteFileAtomic(opts.out, raw); err != nil {
		return err
	}
	return printJSON(map[string]any{"org": opts.org, "out": opts.out, "candidates": len(lines)})
}
