package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/cookiejar"
	"os"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	agentmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/agent/model"
	agentservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/agent/service"
	budgetservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/budget/service"
	chatservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/chat/service"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	evalclient "github.com/thomasthecoder198/thomastheragx/backend-core/internal/eval/client"
	evalmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/eval/model"
	evalrepository "github.com/thomasthecoder198/thomastheragx/backend-core/internal/eval/repository"
	evalservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/eval/service"
	llmmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/llmprovider/model"
	llmservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/llmprovider/service"
	orgservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/organization/service"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/apptoken"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/retry"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/tenant"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/vault"
	usageservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/usage/service"
)

// storageUploadTimeout bounds one presigned upload to object storage (a 50 MB file over a slow link).
const storageUploadTimeout = 10 * time.Minute

// evalDeps are the services the eval subcommands share, built from the same constructors as serve and worker.
type evalDeps struct {
	rt      *coreRuntime
	pool    *pgxpool.Pool
	clients ClientContainer
	repos   RepositoryContainer
	orgs    orgservice.OrganizationService
	agents  agentservice.AgentService
	resolve llmservice.ResolveService
	ledger  usageservice.LedgerService
	budget  budgetservice.BudgetService
}

func (rt *coreRuntime) openEvalDeps(ctx context.Context) (*evalDeps, error) {
	cipher, err := vault.NewCipher(rt.cfg.Vault.KeyID, rt.cfg.Vault.MasterKey)
	if err != nil {
		return nil, fmt.Errorf("CORE_VAULT_MASTER_KEY: %w", err)
	}
	signingKey, err := apptoken.LoadSigningKey(rt.cfg.App, os.ReadFile)
	if err != nil {
		return nil, err
	}
	pool, err := rt.openPostgres(ctx)
	if err != nil {
		return nil, err
	}
	clients, err := rt.initClientContainer(signingKey)
	if err != nil {
		pool.Close()
		return nil, err
	}
	repos := rt.initRepositoryContainer(pool)
	_, resolve := newModelServices(pool, cipher, clients, repos)
	// `eval setup` provisions from the command line, with no HTTP request to finish inside, so it keeps the general retry
	// budget rather than rt.provisionPolicy.
	setupPolicy := retry.NewPolicy(rt.cfg.Retry)
	return &evalDeps{
		rt: rt, pool: pool, clients: clients, repos: repos, resolve: resolve,
		orgs:   orgservice.NewOrganizationService(pool, repos.OrganizationRepo, clients.Ragx, setupPolicy, uuid.NewString),
		agents: agentservice.NewAgentService(pool, repos.AgentRepo, clients.Ragx, resolve, rt.log),
		ledger: newLedgerService(pool, repos), budget: rt.newBudgetService(pool, repos),
	}, nil
}

func (d *evalDeps) close() { d.pool.Close() }

func (d *evalDeps) kbClient() *evalclient.KBClient {
	return evalclient.NewKBClient(d.clients.Ragx, &http.Client{Timeout: storageUploadTimeout})
}

// evalOrgContext finds the eval org by its stable name and returns the context every eval call runs in: the eval
// org's tenant, so judge rows carry it and its runs are visible only to it.
func (d *evalDeps) evalOrgContext(ctx context.Context) (context.Context, string, error) {
	orgs, err := d.orgs.ListOrganizations(tenant.WithID(ctx, tenant.PlatformID))
	if err != nil {
		return nil, "", err
	}
	for _, org := range orgs {
		if org.Name == evalmodel.OrgName {
			return tenant.WithID(ctx, org.ID), org.ID, nil
		}
	}
	return nil, "", errors.ErrEvalNotSetUp
}

func (d *evalDeps) agent(evalCtx context.Context, name string) (agentmodel.Agent, error) {
	agents, err := d.agents.ListAll(evalCtx)
	if err != nil {
		return agentmodel.Agent{}, err
	}
	for _, agent := range agents {
		if agent.Name == name {
			return agent, nil
		}
	}
	return agentmodel.Agent{}, errors.ErrEvalNotSetUp
}

func (d *evalDeps) agentID(evalCtx context.Context, name string) (string, error) {
	agent, err := d.agent(evalCtx, name)
	if err != nil {
		return "", err
	}
	return agent.ID.String(), nil
}

func (d *evalDeps) judge() evalservice.JudgeService {
	return evalservice.NewJudgeService(d.resolve, d.ledger, d.rt.cfg.Eval, evalservice.WithGenerator(evalclient.NewGenkitGenerator(d.clients.ModelRegistry)))
}

// sweeper assembles the Jev sweep on the decider the chat run would pick for role decision. The service itself
// refuses the chat.fast fallback, so a misassigned role stops the sweep at its first call.
func (d *evalDeps) sweeper(evalCtx context.Context, agent agentmodel.Agent, judge evalservice.Judge) (evalservice.JevSweepService, error) {
	resolved, err := d.resolve.Resolve(evalCtx, llmmodel.RoleDecision)
	if err != nil {
		return nil, err
	}
	decider, err := chatservice.NewDecider(evalCtx, d.clients.ModelRegistry, resolved)
	if err != nil {
		return nil, err
	}
	return evalservice.NewJevSweepService(evalservice.SweepDeps{
		Decider: decider, Judge: judge, Gate: evalservice.NewBudgetGate(d.budget), Ledger: d.ledger, Decision: resolved,
		Route:     chatservice.RouteInput{AgentInstructions: agent.Instructions, KBName: agent.KBName},
		BatchSize: d.rt.cfg.Chat.CitationMaxPairs,
	}), nil
}

// loggedInDriver logs the eval user in once; the session cookie stays in the client's jar. The credentials come from
// the environment and are never printed.
func (d *evalDeps) loggedInDriver(ctx context.Context) (evalservice.ChatDriver, error) {
	cfg := d.rt.cfg.Eval
	if cfg.Email == "" || cfg.Password == "" {
		return nil, errors.ErrEvalCredentialsMissing
	}
	jar, err := cookiejar.New(nil)
	if err != nil {
		return nil, err
	}
	chat := evalclient.NewChatClient(cfg.BaseURL, &http.Client{Jar: jar})
	if err := chat.Login(ctx, cfg.Email, cfg.Password); err != nil {
		return nil, err
	}
	return chat, nil
}

// runner assembles the runner. driver may be nil for estimate, which never asks a question.
func (d *evalDeps) runner(driver evalservice.ChatDriver) evalservice.RunnerService {
	cfg := d.rt.cfg.Eval
	judge := d.judge()
	return evalservice.NewRunnerService(evalservice.RunnerDeps{
		Driver: driver, Judge: judge, JudgeCheck: judge,
		Pricer: usageservice.NewModelPriceLookup(d.pool, d.repos.LLMModelRepo),
		Gate:   evalservice.NewBudgetGate(d.budget),
		Usage:  d.repos.UsageRepo, JudgeSpend: evalrepository.NewJudgeSpendRepo(), DB: d.pool, Cfg: cfg,
	})
}
