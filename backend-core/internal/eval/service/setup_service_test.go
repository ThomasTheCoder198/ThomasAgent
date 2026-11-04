package service

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	agentmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/agent/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/eval/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/eval/util"
	orgmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/organization/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/config"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/tenant"
)

var (
	docA = model.Document{File: "a.pdf", SHA256: "sha-a", Pages: 3, Path: "a.pdf"}
	docB = model.Document{File: "b.pdf", SHA256: "sha-b", Pages: 4, Path: "b.pdf"}
	docC = model.Document{File: "c.pdf", SHA256: "sha-c", Pages: 5, Path: "c.pdf"}
)

func docWithPages(n int) model.Document {
	return model.Document{File: "big.pdf", SHA256: "sha-big", Pages: n, Path: "big.pdf"}
}

// fakeOrgs, fakeKBs and fakeAgents are the services setup talks to; every Create is counted, so a duplicate shows.
type fakeOrgs struct {
	orgs        []orgmodel.Organization
	created     int
	provisioned int
}

func (f *fakeOrgs) ListOrganizations(context.Context) ([]orgmodel.Organization, error) {
	return f.orgs, nil
}

func (f *fakeOrgs) CreateOrganization(_ context.Context, in orgmodel.OrganizationInput) (orgmodel.Organization, error) {
	f.created++
	org := orgmodel.Organization{ID: uuid.NewString(), Settings: orgmodel.Settings{Name: in.Name}, RagxStatus: orgmodel.RagxStatusReady}
	f.orgs = append(f.orgs, org)
	return org, nil
}

func (f *fakeOrgs) ProvisionOrganization(_ context.Context, id string) (orgmodel.Organization, error) {
	f.provisioned++
	for i := range f.orgs {
		if f.orgs[i].ID == id {
			f.orgs[i].RagxStatus = orgmodel.RagxStatusReady
			return f.orgs[i], nil
		}
	}
	return orgmodel.Organization{}, errors.ErrNotFound
}

type fakeKBs struct {
	kbs      []model.KB
	files    map[uuid.UUID][]model.KBFile
	created  int
	lastName string
	failOn   map[string]int // sha256 -> uploads that still fail
	stuck    map[string]string
	uploaded []string
	retried  []uuid.UUID
	orgSeen  []string // the tenant of ctx on every call: org-scoped, never the platform
}

func (f *fakeKBs) RetryFile(ctx context.Context, kbID, fileID uuid.UUID) error {
	f.see(ctx)
	f.retried = append(f.retried, fileID)
	for i := range f.files[kbID] {
		if f.files[kbID][i].ID == fileID {
			f.files[kbID][i].Status = model.FileStatusReady
		}
	}
	return nil
}

func (f *fakeKBs) see(ctx context.Context) {
	id, _ := tenant.ID(ctx)
	f.orgSeen = append(f.orgSeen, id)
}

func (f *fakeKBs) ListKBs(ctx context.Context) ([]model.KB, error) {
	f.see(ctx)
	return f.kbs, nil
}

func (f *fakeKBs) CreateKB(ctx context.Context, name string) (model.KB, error) {
	f.see(ctx)
	f.created++
	f.lastName = name
	kb := model.KB{ID: uuid.New(), Name: name}
	f.kbs = append(f.kbs, kb)
	return kb, nil
}

func (f *fakeKBs) ListFiles(ctx context.Context, kbID uuid.UUID) ([]model.KBFile, error) {
	f.see(ctx)
	return f.files[kbID], nil
}

func (f *fakeKBs) Upload(ctx context.Context, kbID uuid.UUID, doc model.Document) error {
	f.see(ctx)
	if f.failOn[doc.SHA256] > 0 {
		f.failOn[doc.SHA256]--
		return errors.ErrRagxUnavailable
	}
	f.uploaded = append(f.uploaded, doc.SHA256)
	status := model.FileStatusReady
	if s, ok := f.stuck[doc.SHA256]; ok {
		status = s
	}
	if f.files == nil {
		f.files = map[uuid.UUID][]model.KBFile{}
	}
	f.files[kbID] = append(f.files[kbID], model.KBFile{ID: uuid.New(), Name: doc.File, SHA256: doc.SHA256, Status: status})
	return nil
}

func (f *fakeKBs) sha256s() []string { return f.uploaded }

type fakeAgents struct {
	agents   []agentmodel.Agent
	created  int
	lastName string
}

func (f *fakeAgents) ListAll(context.Context) ([]agentmodel.Agent, error) { return f.agents, nil }

func (f *fakeAgents) Create(_ context.Context, in agentmodel.AgentInput) (agentmodel.Agent, error) {
	f.created++
	f.lastName = in.Name
	agent := agentmodel.Agent{ID: uuid.New(), Name: in.Name, KBID: in.KBID}
	f.agents = append(f.agents, agent)
	return agent, nil
}

type setupEnv struct {
	svc       SetupService
	orgs      *fakeOrgs
	kbs       *fakeKBs
	agents    *fakeAgents
	statePath string
	store     util.SnapshotStore
	docs      []model.Document
	cfg       config.EvalConfig
}

func (e *setupEnv) doc(sha string) model.SetupState {
	snapshot, _ := e.store.Load()
	return snapshot.Docs[sha]
}

type setupOption func(*setupEnv)

func withDocs(docs ...model.Document) setupOption { return func(e *setupEnv) { e.docs = docs } }
func withUploadFailingOn(doc model.Document, times int) setupOption {
	return func(e *setupEnv) { e.kbs.failOn[doc.SHA256] = times }
}
func withConfig(cfg config.EvalConfig) setupOption { return func(e *setupEnv) { e.cfg = cfg } }
func withFileStuckIn(doc model.Document, status string) setupOption {
	return func(e *setupEnv) { e.kbs.stuck[doc.SHA256] = status }
}

type existing func(*setupEnv)

func org(name string) existing {
	return func(e *setupEnv) {
		e.orgs.orgs = append(e.orgs.orgs, orgmodel.Organization{ID: uuid.NewString(), Settings: orgmodel.Settings{Name: name}, RagxStatus: orgmodel.RagxStatusReady})
	}
}

func orgNotProvisioned(name string) existing {
	return func(e *setupEnv) {
		e.orgs.orgs = append(e.orgs.orgs, orgmodel.Organization{ID: uuid.NewString(), Settings: orgmodel.Settings{Name: name}, RagxStatus: orgmodel.RagxStatusPending})
	}
}

func kb(name string) existing {
	return func(e *setupEnv) { e.kbs.kbs = append(e.kbs.kbs, model.KB{ID: uuid.New(), Name: name}) }
}

func agent(name string) existing {
	return func(e *setupEnv) {
		e.agents.agents = append(e.agents.agents, agentmodel.Agent{ID: uuid.New(), Name: name, KBID: e.kbs.kbs[len(e.kbs.kbs)-1].ID})
	}
}

func file(sha string) existing {
	return func(e *setupEnv) {
		kbID := e.kbs.kbs[len(e.kbs.kbs)-1].ID
		e.kbs.files = map[uuid.UUID][]model.KBFile{kbID: {{ID: uuid.New(), SHA256: sha, Status: model.FileStatusReady}}}
	}
}

// withExisting puts resources on the fake services AND writes a state file claiming them, so a test can remove it.
func withExisting(items ...existing) setupOption {
	return func(e *setupEnv) {
		for _, item := range items {
			item(e)
		}
		require := func(err error) {
			if err != nil {
				panic(err)
			}
		}
		require(e.store.Save(model.SetupSnapshot{Org: model.SetupReady, KB: map[string]model.SetupState{"baseline": model.SetupReady},
			Agent: map[string]model.SetupState{"baseline": model.SetupReady}, Docs: map[string]model.SetupState{}}))
	}
}

func newSetupEnv(t *testing.T, opts ...setupOption) *setupEnv {
	t.Helper()
	path := filepath.Join(t.TempDir(), "setup-state.json")
	e := &setupEnv{orgs: &fakeOrgs{}, kbs: &fakeKBs{failOn: map[string]int{}, stuck: map[string]string{}}, agents: &fakeAgents{}, statePath: path,
		store: util.NewSnapshotStore(path), cfg: config.EvalConfig{IngestUSDPerPage: 0.01, MaxSetupUSD: 100}}
	for _, opt := range opts {
		opt(e)
	}
	e.svc = NewSetupService(SetupDeps{Orgs: e.orgs, KBs: e.kbs, Agents: e.agents, State: e.store, Cfg: e.cfg,
		Poll: PollPolicy{Interval: time.Millisecond, Timeout: time.Second}, Sleep: func(context.Context, time.Duration) error { return nil }})
	return e
}

func TestSetup_RerunAfterAFailedUploadResumesWithoutDuplicates(t *testing.T) {
	env := newSetupEnv(t, withDocs(docA, docB, docC), withUploadFailingOn(docB, 1)) // fails the first time only
	_, err := env.svc.Setup(ctx, model.SetupInput{Variant: "baseline", Documents: env.docs})
	require.Error(t, err)
	require.Equal(t, 1, env.orgs.created)
	require.Equal(t, 1, env.kbs.created)
	require.Equal(t, 1, env.agents.created)
	require.Equal(t, model.SetupReady, env.doc(docA.SHA256))
	require.Equal(t, model.SetupFailed, env.doc(docB.SHA256))
	require.Equal(t, []string{docA.SHA256}, env.kbs.sha256s(), "the first failure stops the run: docC is not attempted")

	_, err = env.svc.Setup(ctx, model.SetupInput{Variant: "baseline", Documents: env.docs}) // rerun
	require.NoError(t, err)
	require.Equal(t, 1, env.orgs.created)
	require.Equal(t, 1, env.kbs.created)
	require.Equal(t, 1, env.agents.created)                                              // no second org/KB/Agent
	require.Equal(t, []string{docA.SHA256, docB.SHA256, docC.SHA256}, env.kbs.sha256s()) // docA uploaded once, docB retried, docC once
	require.Equal(t, model.SetupReady, env.doc(docB.SHA256))
}

func TestSetup_ALostStateFileIsRebuiltFromTheServicesByTheStableKeys(t *testing.T) {
	env := newSetupEnv(t, withDocs(docA, docB), withExisting(org("m6-eval"), kb("m6-eval-kb-baseline"), agent("m6-eval-agent-baseline"), file(docA.SHA256)))
	require.NoError(t, os.Remove(env.statePath)) // the state file is gone
	_, err := env.svc.Setup(ctx, model.SetupInput{Variant: "baseline", Documents: env.docs})
	require.NoError(t, err)
	require.Zero(t, env.orgs.created+env.kbs.created+env.agents.created) // found by name, nothing recreated
	require.Equal(t, []string{docB.SHA256}, env.kbs.sha256s())           // docA is already in the KB by sha256
	require.Equal(t, model.SetupReady, env.doc(docA.SHA256))
}

func TestSetup_APartiallyProvisionedOrgIsProvisionedNotRecreated(t *testing.T) {
	env := newSetupEnv(t, withDocs(docA), withExisting(orgNotProvisioned("m6-eval")))
	_, err := env.svc.Setup(ctx, model.SetupInput{Variant: "baseline", Documents: env.docs})
	require.NoError(t, err)
	require.Equal(t, 0, env.orgs.created)
	require.Equal(t, 1, env.orgs.provisioned)
}

func TestSetup_AWrongVariantNeverMatchesAnExistingKBOrAgent(t *testing.T) {
	env := newSetupEnv(t, withDocs(docA), withExisting(org("m6-eval"), kb("m6-eval-kb-baseline"), agent("m6-eval-agent-baseline")))
	_, err := env.svc.Setup(ctx, model.SetupInput{Variant: "6.3-2-after", Documents: env.docs})
	require.NoError(t, err)
	require.Equal(t, 1, env.kbs.created)
	require.Equal(t, 1, env.agents.created)
	require.Equal(t, 0, env.orgs.created)
	require.Equal(t, "m6-eval-kb-6.3-2-after", env.kbs.lastName)
	require.Equal(t, "m6-eval-agent-6.3-2-after", env.agents.lastName)
}

func TestSetup_RefusesWhenTheIngestEstimateExceedsMaxSetupUSD(t *testing.T) {
	env := newSetupEnv(t, withDocs(docWithPages(300)), withConfig(config.EvalConfig{IngestUSDPerPage: 0.01, MaxSetupUSD: 2.00})) // 3.00 > 2.00
	_, err := env.svc.Setup(ctx, model.SetupInput{Variant: "baseline", Documents: env.docs})
	require.ErrorIs(t, err, errors.ErrEvalBudgetRefused)
	require.Zero(t, env.orgs.created+env.kbs.created+len(env.kbs.sha256s())) // refused before anything was created or uploaded
}

func TestSetup_TheEstimateCountsOnlyTheFilesStillToUpload(t *testing.T) {
	env := newSetupEnv(t, withDocs(docA, docWithPages(300)), withConfig(config.EvalConfig{IngestUSDPerPage: 0.01, MaxSetupUSD: 2.00}),
		withExisting(org("m6-eval"), kb("m6-eval-kb-baseline"), agent("m6-eval-agent-baseline"), file("sha-big")))
	_, err := env.svc.Setup(ctx, model.SetupInput{Variant: "baseline", Documents: env.docs})
	require.NoError(t, err, "the 300-page file is already ingested, so only docA (0.03 USD) is estimated")
}

func TestSetup_TheEstimateIncludesFilesWhoseIngestMustBeRetried(t *testing.T) {
	env := newSetupEnv(t, withDocs(docWithPages(300)), withConfig(config.EvalConfig{IngestUSDPerPage: 0.01, MaxSetupUSD: 2.00}),
		withExisting(org("m6-eval"), kb("m6-eval-kb-baseline"), agent("m6-eval-agent-baseline"), file("sha-big")))
	files := env.kbs.files[env.kbs.kbs[0].ID]
	files[0].Status = model.FileStatusFailed
	env.kbs.files[env.kbs.kbs[0].ID] = files
	_, err := env.svc.Setup(ctx, model.SetupInput{Variant: "baseline", Documents: env.docs})
	require.ErrorIs(t, err, errors.ErrEvalBudgetRefused)
	require.Empty(t, env.kbs.retried)
}

func TestSetup_ReportsFilesThatNeverBecomeReady(t *testing.T) {
	env := newSetupEnv(t, withDocs(docA, docB), withFileStuckIn(docB, "failed"))
	res, err := env.svc.Setup(ctx, model.SetupInput{Variant: "baseline", Documents: env.docs})
	require.ErrorIs(t, err, errors.ErrEvalSetupIncomplete)
	require.Equal(t, []string{docB.SHA256}, res.FailedSHA256)
	require.Equal(t, model.SetupFailed, env.doc(docB.SHA256))
	require.Equal(t, model.SetupReady, env.doc(docA.SHA256))
}

func TestSetup_RerunRetriesExistingFailedFileWithoutUploadingDuplicate(t *testing.T) {
	env := newSetupEnv(t, withDocs(docA), withFileStuckIn(docA, model.FileStatusFailed))
	_, err := env.svc.Setup(ctx, model.SetupInput{Variant: "baseline", Documents: env.docs})
	require.ErrorIs(t, err, errors.ErrEvalSetupIncomplete)
	_, err = env.svc.Setup(ctx, model.SetupInput{Variant: "baseline", Documents: env.docs})
	require.NoError(t, err)
	require.Len(t, env.kbs.retried, 1)
	require.Equal(t, []string{docA.SHA256}, env.kbs.uploaded)
	require.Equal(t, model.SetupReady, env.doc(docA.SHA256))
}

func TestSetup_WaitsForFilesStillInTheIngestPipelineAndGivesUpAtTheTimeout(t *testing.T) {
	env := newSetupEnv(t, withDocs(docA), withFileStuckIn(docA, "parsing"))
	slept := 0
	env.svc = NewSetupService(SetupDeps{Orgs: env.orgs, KBs: env.kbs, Agents: env.agents, State: env.store, Cfg: env.cfg,
		Poll:  PollPolicy{Interval: time.Second, Timeout: 3 * time.Second},
		Sleep: func(context.Context, time.Duration) error { slept++; return nil }, Now: stepClock(time.Second)})
	res, err := env.svc.Setup(ctx, model.SetupInput{Variant: "baseline", Documents: env.docs})
	require.ErrorIs(t, err, errors.ErrEvalSetupIncomplete)
	require.Empty(t, res.FailedSHA256, "a file still parsing is not failed, only unfinished: rerun resumes")
	require.Positive(t, slept)
	require.Equal(t, model.SetupCreated, env.doc(docA.SHA256))
}

// stepClock advances by step on every reading, so a timeout elapses without sleeping.
func stepClock(step time.Duration) func() time.Time {
	now := time.Date(2026, 10, 30, 0, 0, 0, 0, time.UTC)
	return func() time.Time {
		now = now.Add(step)
		return now
	}
}

func TestSetup_KBAndAgentCallsRunInTheEvalOrgsContext(t *testing.T) {
	env := newSetupEnv(t, withDocs(docA))
	_, err := env.svc.Setup(ctx, model.SetupInput{Variant: "baseline", Documents: env.docs})
	require.NoError(t, err)
	require.NotEmpty(t, env.kbs.orgSeen)
	for _, seen := range env.kbs.orgSeen {
		require.Equal(t, env.orgs.orgs[0].ID, seen, "KB calls carry the eval org's tenant, never the platform's")
	}
}
