package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"

	apperrors "github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	evalmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/eval/model"
	evalservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/eval/service"
	evalutil "github.com/thomasthecoder198/thomastheragx/backend-core/internal/eval/util"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/tenant"
)

const (
	evalSetupCommand    = "setup"
	evalEstimateCommand = "estimate"
	evalRunCommand      = "run"
	evalUsageMessage    = "usage: core eval <setup|estimate|run> [flags]"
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
	report, err := deps.runner(driver).Run(evalCtx, evalmodel.RunInput{
		Items: inputs.items, Repeats: opts.repeats, Label: opts.label, SetSha256: inputs.setSha, AgentID: agentID, OrgID: orgID,
		Toggles: opts.toggles, BaselineRunUSD: opts.baselineRunUSD, Measures: inputs.measures,
	})
	if err != nil {
		return err
	}
	return writeReport(opts.out, report)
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
