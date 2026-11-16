package service

import (
	"context"
	"sort"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	agentmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/agent/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/mcpserver/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/audit"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/tenant"
)

const testOrg = "org-a"

// fakeKeyRepo is an in-memory KeyRepo that honours the tenant in ctx like the SQL one, except GetByHash.
type fakeKeyRepo struct {
	keys      map[uuid.UUID]model.Key
	hashes    map[string]uuid.UUID
	usage     map[uuid.UUID]model.KeyUsage
	usageFrom time.Time
	touches   int
	locked    int
	hashReads int
	agents    map[uuid.UUID]bool // nil = every Agent exists
	now       func() time.Time
}

func newFakeKeyRepo(now func() time.Time) *fakeKeyRepo {
	return &fakeKeyRepo{keys: map[uuid.UUID]model.Key{}, hashes: map[string]uuid.UUID{}, usage: map[uuid.UUID]model.KeyUsage{}, now: now}
}

func (f *fakeKeyRepo) tenantOf(ctx context.Context) string {
	id, _ := tenant.ID(ctx)
	return id
}

func (f *fakeKeyRepo) LockAgent(_ context.Context, _ postgres.DBTX, agentID uuid.UUID) error {
	f.locked++
	if f.agents != nil && !f.agents[agentID] {
		return errors.ErrAgentNotFound
	}
	return nil
}

func (f *fakeKeyRepo) Insert(ctx context.Context, _ postgres.DBTX, k model.Key, hash []byte) (model.Key, error) {
	for _, other := range f.keys {
		if other.AgentID == k.AgentID && other.Name == k.Name {
			return model.Key{}, errors.ErrMCPKeyNameConflict
		}
	}
	k.TenantID, k.CreatedAt, k.UpdatedAt = f.tenantOf(ctx), f.now(), f.now()
	f.keys[k.ID] = k
	f.hashes[string(hash)] = k.ID
	return k, nil
}

func (f *fakeKeyRepo) ListByAgent(ctx context.Context, _ postgres.DBTX, agentID uuid.UUID, afterAt *time.Time, afterID string, limit int) ([]model.Key, error) {
	var out []model.Key
	for _, k := range f.keys {
		if k.AgentID != agentID || k.TenantID != f.tenantOf(ctx) {
			continue
		}
		if afterAt != nil && !olderThan(k, *afterAt, afterID) {
			continue
		}
		out = append(out, k)
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].CreatedAt.After(out[j].CreatedAt)
		}
		return out[i].ID.String() > out[j].ID.String()
	})
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

// olderThan is the keyset order of the SQL list: newest first, so "after" means strictly older.
func olderThan(k model.Key, at time.Time, id string) bool {
	return k.CreatedAt.Before(at) || (k.CreatedAt.Equal(at) && k.ID.String() < id)
}

func (f *fakeKeyRepo) Get(ctx context.Context, _ postgres.DBTX, agentID, keyID uuid.UUID, _ bool) (model.Key, error) {
	k, ok := f.keys[keyID]
	if !ok || k.AgentID != agentID || k.TenantID != f.tenantOf(ctx) {
		return model.Key{}, errors.ErrMCPKeyNotFound
	}
	return k, nil
}

func (f *fakeKeyRepo) Update(ctx context.Context, _ postgres.DBTX, k model.Key) (model.Key, error) {
	if _, err := f.Get(ctx, nil, k.AgentID, k.ID, true); err != nil {
		return model.Key{}, err
	}
	k.UpdatedAt = f.now()
	f.keys[k.ID] = k
	return k, nil
}

func (f *fakeKeyRepo) Revoke(ctx context.Context, _ postgres.DBTX, agentID, keyID uuid.UUID) (model.Key, error) {
	k, err := f.Get(ctx, nil, agentID, keyID, true)
	if err != nil {
		return model.Key{}, err
	}
	if k.RevokedAt == nil {
		at := f.now()
		k.RevokedAt = &at
	}
	f.keys[k.ID] = k
	return k, nil
}

func (f *fakeKeyRepo) CountActive(ctx context.Context, _ postgres.DBTX, agentID uuid.UUID) (int, error) {
	n := 0
	for _, k := range f.keys {
		if k.AgentID == agentID && k.TenantID == f.tenantOf(ctx) && k.RevokedAt == nil {
			n++
		}
	}
	return n, nil
}

func (f *fakeKeyRepo) GetByHash(_ context.Context, _ postgres.DBTX, hash []byte) (model.Key, error) {
	f.hashReads++
	id, ok := f.hashes[string(hash)]
	if !ok {
		return model.Key{}, errors.ErrMCPKeyNotFound
	}
	return f.keys[id], nil
}

func (f *fakeKeyRepo) TouchLastUsed(_ context.Context, _ postgres.DBTX, keyID uuid.UUID, olderThan time.Time) error {
	k := f.keys[keyID]
	if k.LastUsedAt != nil && !k.LastUsedAt.Before(olderThan) {
		return nil
	}
	at := f.now()
	k.LastUsedAt = &at
	f.keys[keyID] = k
	f.touches++
	return nil
}

func (f *fakeKeyRepo) UsageToday(_ context.Context, _ postgres.DBTX, ids []uuid.UUID, since time.Time) (map[uuid.UUID]model.KeyUsage, error) {
	f.usageFrom = since
	out := map[uuid.UUID]model.KeyUsage{}
	for _, id := range ids {
		if u, ok := f.usage[id]; ok {
			out[id] = u
		}
	}
	return out, nil
}

type fakeAgents struct{ known map[uuid.UUID]bool }

func (f fakeAgents) Get(_ context.Context, id uuid.UUID) (agentmodel.Agent, error) {
	if !f.known[id] {
		return agentmodel.Agent{}, errors.ErrAgentNotFound
	}
	return agentmodel.Agent{ID: id}, nil
}

type inlineTx struct{}

func (inlineTx) WithTransaction(_ context.Context, fn func(tx pgx.Tx) error) error { return fn(nil) }

type fakeAudit struct{ events []audit.Event }

func (f *fakeAudit) Record(_ context.Context, _ postgres.DBTX, e audit.Event) error {
	f.events = append(f.events, e)
	return nil
}

// seqReader yields a different byte stream per read so two generated secrets never collide.
type seqReader struct{ next byte }

func (r *seqReader) Read(p []byte) (int, error) {
	for i := range p {
		r.next += 7
		p[i] = r.next % 200
	}
	return len(p), nil
}
