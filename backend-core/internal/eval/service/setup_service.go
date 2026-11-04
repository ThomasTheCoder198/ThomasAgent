package service

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"

	agentmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/agent/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/eval/model"
	orgmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/organization/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/config"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/tenant"
)

const (
	// defaultPollInterval and defaultPollTimeout bound the wait for ingest after the uploads; a rerun resumes a
	// timed-out setup, so the timeout only bounds one sitting.
	defaultPollInterval = 5 * time.Second
	defaultPollTimeout  = 30 * time.Minute
)

// SetupService creates the eval org, KB and Agent by stable keys and uploads the documents by sha256, resuming
// from whatever already exists (R8). It never recreates a parent.
type SetupService interface {
	Setup(ctx context.Context, in model.SetupInput) (model.SetupResult, error)
}

// OrgAdmin is declared here, where it is consumed; organizationservice.OrganizationService satisfies it.
type OrgAdmin interface {
	ListOrganizations(ctx context.Context) ([]orgmodel.Organization, error)
	CreateOrganization(ctx context.Context, input orgmodel.OrganizationInput) (orgmodel.Organization, error)
	ProvisionOrganization(ctx context.Context, id string) (orgmodel.Organization, error)
}

// AgentAdmin is satisfied by agentservice.AgentService; the tenant (the eval org) comes from ctx.
type AgentAdmin interface {
	// ListAll is every agent of the org, not a page: setup looks one up by name.
	ListAll(ctx context.Context) ([]agentmodel.Agent, error)
	Create(ctx context.Context, in agentmodel.AgentInput) (agentmodel.Agent, error)
}

// KBAdmin is the ragx KB and file API through core's proxy (client.KBClient); the org comes from ctx.
type KBAdmin interface {
	ListKBs(ctx context.Context) ([]model.KB, error)
	CreateKB(ctx context.Context, name string) (model.KB, error)
	ListFiles(ctx context.Context, kbID uuid.UUID) ([]model.KBFile, error)
	Upload(ctx context.Context, kbID uuid.UUID, doc model.Document) error
	RetryFile(ctx context.Context, kbID, fileID uuid.UUID) error
}

// SetupStateStore keeps docs/golden/setup-state.json; util.SnapshotStore is the file implementation.
type SetupStateStore interface {
	Load() (model.SetupSnapshot, error)
	Save(model.SetupSnapshot) error
}

// PollPolicy bounds the wait for ingest.
type PollPolicy struct{ Interval, Timeout time.Duration }

type SetupDeps struct {
	Orgs   OrgAdmin
	KBs    KBAdmin
	Agents AgentAdmin
	State  SetupStateStore
	Cfg    config.EvalConfig
	Poll   PollPolicy
	// Sleep and Now are seams: tests never sleep.
	Sleep func(context.Context, time.Duration) error
	Now   func() time.Time
}

type SetupServiceImpl struct {
	deps      SetupDeps
	estimator Estimator
}

func NewSetupService(deps SetupDeps) SetupService {
	if deps.Poll == (PollPolicy{}) {
		deps.Poll = PollPolicy{Interval: defaultPollInterval, Timeout: defaultPollTimeout}
	}
	if deps.Sleep == nil {
		deps.Sleep = sleepContext
	}
	if deps.Now == nil {
		deps.Now = time.Now
	}
	return &SetupServiceImpl{deps: deps, estimator: NewEstimator(deps.Cfg)}
}

func sleepContext(ctx context.Context, d time.Duration) error {
	select {
	case <-time.After(d):
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// found is what already exists under the stable keys; a nil/zero member means absent.
type found struct {
	org   *orgmodel.Organization
	kb    *model.KB
	agent *agentmodel.Agent
	files []model.KBFile
}

func (s *SetupServiceImpl) Setup(ctx context.Context, in model.SetupInput) (model.SetupResult, error) {
	snapshot, err := s.deps.State.Load()
	if err != nil {
		return model.SetupResult{}, err
	}
	existing, err := s.locate(ctx, in.Variant)
	if err != nil {
		return model.SetupResult{}, err
	}
	// The ingest estimate comes before anything is created or uploaded; only files not yet in the KB count.
	if err := s.checkIngestBudget(in.Documents, existing.files); err != nil {
		return model.SetupResult{}, err
	}
	run := &setupRun{svc: s, in: in, snapshot: snapshot, found: existing}
	return run.execute(ctx)
}

// locate reads what exists, by name, without changing anything.
func (s *SetupServiceImpl) locate(ctx context.Context, variant string) (found, error) {
	orgs, err := s.deps.Orgs.ListOrganizations(ctx)
	if err != nil {
		return found{}, err
	}
	var out found
	for i := range orgs {
		if orgs[i].Name == model.OrgName {
			out.org = &orgs[i]
			break
		}
	}
	if out.org == nil {
		return out, nil
	}
	orgCtx := tenant.WithID(ctx, out.org.ID)
	if err := s.locateInOrg(orgCtx, variant, &out); err != nil {
		return found{}, err
	}
	return out, nil
}

func (s *SetupServiceImpl) locateInOrg(orgCtx context.Context, variant string, out *found) error {
	kbs, err := s.deps.KBs.ListKBs(orgCtx)
	if err != nil {
		return err
	}
	for i := range kbs {
		if kbs[i].Name == model.KBNamePrefix+variant {
			out.kb = &kbs[i]
			break
		}
	}
	if out.kb != nil {
		if out.files, err = s.deps.KBs.ListFiles(orgCtx, out.kb.ID); err != nil {
			return err
		}
	}
	agents, err := s.deps.Agents.ListAll(orgCtx)
	if err != nil {
		return err
	}
	for i := range agents {
		if agents[i].Name == model.AgentNamePrefix+variant {
			out.agent = &agents[i]
			break
		}
	}
	return nil
}

func (s *SetupServiceImpl) checkIngestBudget(docs []model.Document, files []model.KBFile) error {
	pages := 0
	byHash := fileBySHA(files)
	for _, doc := range docs {
		if file, present := byHash[doc.SHA256]; !present || file.Status == model.FileStatusFailed {
			pages += doc.Pages
		}
	}
	if estimate := s.estimator.Ingest(pages); estimate > s.deps.Cfg.MaxSetupUSD {
		return refusal(fmt.Sprintf("ingest estimate %.4f USD for %d pages exceeds eval.max_setup_usd %.4f", estimate, pages, s.deps.Cfg.MaxSetupUSD))
	}
	return nil
}

func fileBySHA(files []model.KBFile) map[string]model.KBFile {
	byHash := make(map[string]model.KBFile, len(files))
	for _, file := range files {
		byHash[file.SHA256] = file
	}
	return byHash
}

// setupRun is one Setup call: what was found, what the snapshot says and what this run created.
type setupRun struct {
	svc      *SetupServiceImpl
	in       model.SetupInput
	snapshot model.SetupSnapshot
	found    found
	orgCtx   context.Context
	result   model.SetupResult
}

func (r *setupRun) execute(ctx context.Context) (model.SetupResult, error) {
	org, err := r.ensureOrg(ctx)
	if err != nil {
		return model.SetupResult{}, err
	}
	r.result.OrgID = org.ID
	r.orgCtx = tenant.WithID(ctx, org.ID)
	kb, err := r.ensureKB()
	if err != nil {
		return r.result, err
	}
	r.result.KBID = kb.ID.String()
	agent, err := r.ensureAgent(kb.ID)
	if err != nil {
		return r.result, err
	}
	r.result.AgentID = agent.ID.String()
	if err := r.upload(kb.ID); err != nil {
		return r.result, err
	}
	return r.result, r.waitReady(ctx, kb.ID)
}

// ensureOrg finds the org by its stable name; a half-provisioned one is provisioned, never recreated.
func (r *setupRun) ensureOrg(ctx context.Context) (orgmodel.Organization, error) {
	deps := r.svc.deps
	org := r.found.org
	switch {
	case org == nil:
		external := r.in.ExternalParsing
		created, err := deps.Orgs.CreateOrganization(ctx, orgmodel.OrganizationInput{Name: model.OrgName, ExternalParsing: &external})
		if err != nil {
			return orgmodel.Organization{}, err
		}
		org = &created
	case org.RagxStatus != orgmodel.RagxStatusReady:
		provisioned, err := deps.Orgs.ProvisionOrganization(ctx, org.ID)
		if err != nil {
			return orgmodel.Organization{}, err
		}
		org = &provisioned
	}
	r.snapshot.Org = orgState(*org)
	return *org, deps.State.Save(r.snapshot)
}

func orgState(org orgmodel.Organization) model.SetupState {
	if org.RagxStatus == orgmodel.RagxStatusReady {
		return model.SetupReady
	}
	return model.SetupCreated
}

func (r *setupRun) ensureKB() (model.KB, error) {
	kb := r.found.kb
	if kb == nil {
		created, err := r.svc.deps.KBs.CreateKB(r.orgCtx, model.KBNamePrefix+r.in.Variant)
		if err != nil {
			return model.KB{}, err
		}
		kb = &created
	}
	r.snapshot.KB[r.in.Variant] = model.SetupReady
	return *kb, r.svc.deps.State.Save(r.snapshot)
}

func (r *setupRun) ensureAgent(kbID uuid.UUID) (agentmodel.Agent, error) {
	agent := r.found.agent
	if agent == nil {
		created, err := r.svc.deps.Agents.Create(r.orgCtx, agentmodel.AgentInput{Name: model.AgentNamePrefix + r.in.Variant, KBID: kbID})
		if err != nil {
			return agentmodel.Agent{}, err
		}
		agent = &created
	}
	r.snapshot.Agent[r.in.Variant] = model.SetupReady
	return *agent, r.svc.deps.State.Save(r.snapshot)
}

// upload sends each document the KB does not hold yet (by sha256) and stops at the first failure, so a rerun picks
// up exactly there. The documents before it keep their state.
func (r *setupRun) upload(kbID uuid.UUID) error {
	files, err := r.svc.deps.KBs.ListFiles(r.orgCtx, kbID)
	if err != nil {
		return err
	}
	byHash := fileBySHA(files)
	for _, doc := range r.in.Documents {
		if file, present := byHash[doc.SHA256]; present {
			if err := r.retryFailed(kbID, doc, file); err != nil {
				return err
			}
			continue
		}
		if err := r.svc.deps.KBs.Upload(r.orgCtx, kbID, doc); err != nil {
			r.snapshot.Docs[doc.SHA256] = model.SetupFailed
			return r.stopAfterFailure(kbID, err)
		}
		r.snapshot.Docs[doc.SHA256] = model.SetupCreated
		if err := r.svc.deps.State.Save(r.snapshot); err != nil {
			return err
		}
	}
	return nil
}

func (r *setupRun) retryFailed(kbID uuid.UUID, doc model.Document, file model.KBFile) error {
	if file.Status != model.FileStatusFailed {
		return nil
	}
	if err := r.svc.deps.KBs.RetryFile(r.orgCtx, kbID, file.ID); err != nil {
		return r.stopAfterFailure(kbID, err)
	}
	r.snapshot.Docs[doc.SHA256] = model.SetupCreated
	return r.svc.deps.State.Save(r.snapshot)
}

// stopAfterFailure records what the uploads before the failure became (one read), then reports the failure.
func (r *setupRun) stopAfterFailure(kbID uuid.UUID, cause error) error {
	if _, _, err := r.refresh(kbID); err != nil {
		return err
	}
	return cause
}

// refresh updates every document's state from the KB's files once and returns how many are ready, failed and
// still in the pipeline. A document the KB does not hold keeps the state the snapshot has.
func (r *setupRun) refresh(kbID uuid.UUID) (ready, failed int, err error) {
	files, err := r.svc.deps.KBs.ListFiles(r.orgCtx, kbID)
	if err != nil {
		return 0, 0, err
	}
	byHash := fileBySHA(files)
	r.result.FailedSHA256 = nil
	for _, doc := range r.in.Documents {
		file, present := byHash[doc.SHA256]
		switch {
		case !present:
			continue
		case file.Ready():
			r.snapshot.Docs[doc.SHA256] = model.SetupReady
			ready++
		case file.Status == model.FileStatusFailed:
			r.snapshot.Docs[doc.SHA256] = model.SetupFailed
			r.result.FailedSHA256 = append(r.result.FailedSHA256, doc.SHA256)
			failed++
		default:
			r.snapshot.Docs[doc.SHA256] = model.SetupCreated
		}
	}
	return ready, failed, r.svc.deps.State.Save(r.snapshot)
}

// waitReady polls until every document is ready or failed, or the timeout passes. A file that is still in the
// pipeline at the timeout is unfinished, not failed: the rerun resumes it.
func (r *setupRun) waitReady(ctx context.Context, kbID uuid.UUID) error {
	deps := r.svc.deps
	deadline := deps.Now().Add(deps.Poll.Timeout)
	for {
		ready, failed, err := r.refresh(kbID)
		if err != nil {
			return err
		}
		if ready+failed == len(r.in.Documents) {
			return incompleteIf(failed)
		}
		if !deps.Now().Before(deadline) {
			return errors.ErrEvalSetupIncomplete
		}
		if err := deps.Sleep(ctx, deps.Poll.Interval); err != nil {
			return err
		}
	}
}

func incompleteIf(failed int) error {
	if failed > 0 {
		return errors.ErrEvalSetupIncomplete
	}
	return nil
}
