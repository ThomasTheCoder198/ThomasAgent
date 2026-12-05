package service

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	membermodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/membership/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/organization/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/organization/repository"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/audit"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/pagination"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/ragx"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/retry"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/tenant"
)

// RagxProvisioner is the one ragx call this service makes (satisfied by *ragx.Caller).
type RagxProvisioner interface {
	ProvisionOrg(ctx context.Context, name string, externalParsing bool, settingsVersion int64) (ragx.Org, error)
}

type OrganizationService interface {
	// ListOrganizations returns every org (internal callers: eval setup); the API pages with ListOrganizationsPage.
	ListOrganizations(ctx context.Context) ([]model.Organization, error)
	ListOrganizationsPage(ctx context.Context, params pagination.Params, q string, deleted ...bool) (pagination.Page[model.Organization], error)
	// ListOrganizationsPageForMember pages only the live orgs where the user holds an active membership (spec §6.1).
	ListOrganizationsPageForMember(ctx context.Context, userID uuid.UUID, params pagination.Params, q string) (pagination.Page[model.Organization], error)
	GetOrganization(ctx context.Context, id string) (model.Organization, error)
	CreateOrganization(ctx context.Context, input model.OrganizationInput) (model.Organization, error)
	UpdateOrganization(ctx context.Context, id string, patch model.OrganizationPatch) (model.Organization, error)
	ProvisionOrganization(ctx context.Context, id string) (model.Organization, error)
	DeleteOrganization(ctx context.Context, id, confirmName string) (model.Organization, error)
	RestoreOrganization(ctx context.Context, id string) (model.Organization, error)
}

// MemberOrgLister reads a user's active memberships across orgs; membership.MembershipDirectory satisfies it. It is
// declared here by its consumer (rule 2).
type MemberOrgLister interface {
	ListForUser(ctx context.Context, userID uuid.UUID) ([]membermodel.Member, error)
}

type OrganizationServiceImpl struct {
	memberOrgs MemberOrgLister
	pool       *pgxpool.Pool
	repo       repository.OrganizationRepo
	ragx       RagxProvisioner
	policy     retry.Policy
	newID      func() string
	retention  time.Duration
	now        func() time.Time
	stopper    OrganizationWorkStopper
}

type OrganizationWorkStopper interface {
	StopOrganization(context.Context, string) error
}
type OrganizationOption func(*OrganizationServiceImpl)

func WithDeletionRetention(retention time.Duration, now func() time.Time) OrganizationOption {
	return func(s *OrganizationServiceImpl) { s.retention = retention; s.now = now }
}

// WithMemberOrgs lets ListOrganizationsPageForMember find the orgs of a member.
func WithMemberOrgs(lister MemberOrgLister) OrganizationOption {
	return func(s *OrganizationServiceImpl) { s.memberOrgs = lister }
}

func WithWorkStopper(stopper OrganizationWorkStopper) OrganizationOption {
	return func(s *OrganizationServiceImpl) { s.stopper = stopper }
}

func NewOrganizationService(pool *pgxpool.Pool, repo repository.OrganizationRepo, provisioner RagxProvisioner, policy retry.Policy, newID func() string, options ...OrganizationOption) OrganizationService {
	s := &OrganizationServiceImpl{pool: pool, repo: repo, ragx: provisioner, policy: policy, newID: newID, now: time.Now}
	for _, option := range options {
		option(s)
	}
	return s
}

const (
	fieldExternalParsing = "externalParsing"
	fieldBody            = "body"
)

// isOrgID refuses anything core did not generate, including the platform tenant, before touching the database.
func isOrgID(id string) bool {
	_, err := uuid.Parse(id)
	return err == nil
}

func (s *OrganizationServiceImpl) ListOrganizations(ctx context.Context) ([]model.Organization, error) {
	return s.repo.ListOrganizations(ctx, s.pool)
}

func (s *OrganizationServiceImpl) ListOrganizationsPage(ctx context.Context, params pagination.Params, q string, deleted ...bool) (pagination.Page[model.Organization], error) {
	var after *pagination.Position
	if params.Cursor != "" {
		pos, err := pagination.Decode(params.Cursor)
		if err != nil {
			return pagination.Page[model.Organization]{}, err
		}
		after = &pos
	}
	rows, err := s.repo.ListOrganizationsPage(ctx, s.pool, after, pagination.SearchPattern(q), params.Fetch(), deleted...)
	if err != nil {
		return pagination.Page[model.Organization]{}, errors.Normalize(err)
	}
	return pagination.Trim(rows, params, func(o model.Organization) string { return pagination.Encode(o.Name, o.ID) }), nil
}

func (s *OrganizationServiceImpl) ListOrganizationsPageForMember(ctx context.Context, userID uuid.UUID, params pagination.Params, q string) (pagination.Page[model.Organization], error) {
	if s.memberOrgs == nil {
		return pagination.Page[model.Organization]{}, errors.ErrForbidden
	}
	var after *pagination.Position
	if params.Cursor != "" {
		pos, err := pagination.Decode(params.Cursor)
		if err != nil {
			return pagination.Page[model.Organization]{}, err
		}
		after = &pos
	}
	memberships, err := s.memberOrgs.ListForUser(ctx, userID)
	if err != nil {
		return pagination.Page[model.Organization]{}, errors.Normalize(err)
	}
	ids := make([]string, 0, len(memberships))
	for _, m := range memberships {
		ids = append(ids, m.OrgID)
	}
	rows, err := s.repo.ListOrganizationsPageForIDs(ctx, s.pool, ids, after, pagination.SearchPattern(q), params.Fetch())
	if err != nil {
		return pagination.Page[model.Organization]{}, errors.Normalize(err)
	}
	return pagination.Trim(rows, params, func(o model.Organization) string { return pagination.Encode(o.Name, o.ID) }), nil
}

func (s *OrganizationServiceImpl) GetOrganization(ctx context.Context, id string) (model.Organization, error) {
	if !isOrgID(id) {
		return model.Organization{}, errors.ErrNotFound
	}
	return s.repo.GetOrganization(ctx, s.pool, id)
}

func (s *OrganizationServiceImpl) CreateOrganization(ctx context.Context, input model.OrganizationInput) (model.Organization, error) {
	name, err := model.NormalizeName(input.Name)
	if err != nil {
		return model.Organization{}, err
	}
	if input.ExternalParsing == nil {
		return model.Organization{}, errors.FieldError(fieldExternalParsing, errors.FieldCodeRequired)
	}
	var created model.Organization
	err = postgres.WithTransaction(ctx, s.pool, func(tx pgx.Tx) error {
		org, err := s.repo.InsertOrganization(ctx, tx, s.newID(), model.Settings{Name: name, ExternalParsing: *input.ExternalParsing})
		if err != nil {
			return err
		}
		created = org
		return s.audit(ctx, tx, auditActionCreate, org.ID)
	})
	if err != nil {
		return model.Organization{}, err
	}
	return s.provision(ctx, created) // committed first: never hold a transaction across the ragx call
}

func (s *OrganizationServiceImpl) UpdateOrganization(ctx context.Context, id string, patch model.OrganizationPatch) (model.Organization, error) {
	if patch.Name == nil && patch.ExternalParsing == nil {
		return model.Organization{}, errors.FieldError(fieldBody, errors.FieldCodeRequired)
	}
	if !isOrgID(id) {
		return model.Organization{}, errors.ErrNotFound
	}
	org, changed, err := s.savePatch(ctx, id, patch)
	if err != nil {
		return model.Organization{}, err
	}
	if !changed || org.RagxStatus != model.RagxStatusReady {
		return org, nil // ruling P2: only a changed, ready org is synced; provision sends the rest later
	}
	return s.provision(ctx, org)
}

// savePatch writes the merged settings and their audit row in one transaction. When nothing changes it writes
// nothing and returns the current row.
func (s *OrganizationServiceImpl) savePatch(ctx context.Context, id string, patch model.OrganizationPatch) (model.Organization, bool, error) {
	var saved model.Organization
	changed := false
	err := postgres.WithTransaction(ctx, s.pool, func(tx pgx.Tx) error {
		current, err := s.repo.GetOrganizationForUpdate(ctx, tx, id)
		if err != nil {
			return err
		}
		if current.DeletedAt != nil || current.RagxStatus == model.RagxStatusDeleting {
			return errors.ErrOrgDeleting
		}
		saved = current
		settings, err := mergeSettings(current.Settings, patch)
		if err != nil || settings == current.Settings {
			return err
		}
		if saved, err = s.repo.UpdateSettings(ctx, tx, id, settings); err != nil {
			return err
		}
		changed = true
		return s.audit(ctx, tx, auditActionUpdate, id)
	})
	return saved, changed, err
}

// mergeSettings applies the fields the patch names; the name goes through the same rule as on create.
func mergeSettings(current model.Settings, patch model.OrganizationPatch) (model.Settings, error) {
	if patch.Name != nil {
		name, err := model.NormalizeName(*patch.Name)
		if err != nil {
			return model.Settings{}, err
		}
		current.Name = name
	}
	if patch.ExternalParsing != nil {
		current.ExternalParsing = *patch.ExternalParsing
	}
	return current, nil
}

func (s *OrganizationServiceImpl) ProvisionOrganization(ctx context.Context, id string) (model.Organization, error) {
	org, err := s.GetOrganization(ctx, id)
	if err != nil {
		return model.Organization{}, err
	}
	if err := postgres.WithTransaction(ctx, s.pool, func(tx pgx.Tx) error { return s.audit(ctx, tx, auditActionProvision, org.ID) }); err != nil {
		return model.Organization{}, err
	}
	return s.provision(ctx, org)
}

// provision sends the settings the row held when the caller committed and records ragx's answer. A ragx error
// becomes the org's state, never this call's error: the row exists, so the caller always gets its real state
// (spec §14.4). Only a failed state write is an error.
func (s *OrganizationServiceImpl) provision(ctx context.Context, org model.Organization) (model.Organization, error) {
	if org.DeletedAt != nil || org.RagxStatus == model.RagxStatusDeleting {
		return model.Organization{}, errors.ErrOrgDeleting
	}
	connection, err := s.pool.Acquire(ctx)
	if err != nil {
		return model.Organization{}, err
	}
	defer connection.Release()
	deletion := repository.NewDeletionRepo()
	if err := deletion.LockProvision(ctx, connection, org.ID); err != nil {
		return model.Organization{}, err
	}
	defer func() { _ = deletion.UnlockProvision(context.WithoutCancel(ctx), connection, org.ID) }()
	current, err := s.repo.GetOrganization(ctx, connection, org.ID)
	if err != nil {
		return model.Organization{}, err
	}
	if current.DeletedAt != nil || current.RagxStatus == model.RagxStatusDeleting {
		return model.Organization{}, errors.ErrOrgDeleting
	}
	// Ruling P4: a closed browser tab must not leave the outcome unrecorded; each attempt has its own ragx timeout.
	detached := context.WithoutCancel(ctx)
	sentVersion := org.SettingsVersion
	var answer ragx.Org
	err = retry.Do(tenant.WithID(detached, org.ID), s.policy, func(callCtx context.Context) error {
		var callErr error
		answer, callErr = s.ragx.ProvisionOrg(callCtx, org.Name, org.ExternalParsing, sentVersion)
		return callErr
	})
	if err != nil {
		return s.repo.MarkSyncFailed(detached, s.pool, org.ID, sentVersion, errors.CodeOf(err))
	}
	return s.repo.MarkSynced(detached, s.pool, org.ID, answer.SettingsVersion, answer.DefaultKbId)
}

func (s *OrganizationServiceImpl) audit(ctx context.Context, tx pgx.Tx, action, id string) error {
	return audit.Record(ctx, tx, audit.Event{Actor: auditActorOwner, Action: action, TargetType: auditTargetOrganization, TargetID: id})
}
