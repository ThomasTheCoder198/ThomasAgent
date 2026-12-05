package repository

import (
	"cmp"
	"context"
	"encoding/json"
	stderrors "errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/conversation/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/tenant"
)

const (
	runColumns = `id, conversation_id, assistant_message_id, status, route, model_ref, error_code, input_tokens,
		output_tokens, deadline_at, started_at, finished_at, request_id, requested_model_id, locale, cost_usd::float8, resumed_from_run_id`
	// constraintOneActiveRun is the partial unique index of migration 20261017000001.
	constraintOneActiveRun = "uq_runs_one_active"
)

// RunRepo stores runs and their steps; every method scopes by the tenant in ctx.
type RunRepo interface {
	InsertRun(ctx context.Context, db postgres.DBTX, run model.Run) error
	// ExpireStale keeps a live executor through the finish window and reports how many rows it ended.
	ExpireStale(ctx context.Context, db postgres.DBTX, conversationID uuid.UUID, finishTimeout time.Duration) (int64, error)
	GetRun(ctx context.Context, db postgres.DBTX, id uuid.UUID) (model.Run, error)
	FinishRun(ctx context.Context, db postgres.DBTX, run model.Run) error
	InsertStep(ctx context.Context, db postgres.DBTX, step model.RunStep) error
	ListSteps(ctx context.Context, db postgres.DBTX, runID uuid.UUID) ([]model.RunStep, error)
	// LatestRun is the conversation's newest run, ok=false when it has none.
	LatestRun(ctx context.Context, db postgres.DBTX, conversationID uuid.UUID) (model.Run, bool, error)
	// ClaimRun takes the lease of a running, unclaimed run before its deadline; ok=false when the row did not change.
	ClaimRun(ctx context.Context, db postgres.DBTX, runID uuid.UUID, lease model.Lease, d time.Duration) (model.Run, bool, error)
	// CountVisitorRuns locks the visitor's row for the transaction, then counts the visitor's runs that are still live
	// (running, before their deadline), so two concurrent messages of one visitor cannot both start (R8). A visitor that
	// no longer exists is ErrVisitorNotFound.
	CountVisitorRuns(ctx context.Context, db postgres.DBTX, visitorID string) (int, error)
	// CountKeyRuns does the same for an MCP key: it locks the key's row for the transaction, then counts the key's live
	// runs, so two concurrent calls of one key cannot both pass the limit. A key that no longer exists is
	// ErrMCPKeyNotFound.
	CountKeyRuns(ctx context.Context, db postgres.DBTX, keyID uuid.UUID) (int, error)
	// ClaimState explains a refused claim from one read (amendment W5).
	ClaimState(ctx context.Context, db postgres.DBTX, runID uuid.UUID) (ClaimState, error)
	// RenewLease extends a live lease; ok=false when the token no longer holds one.
	RenewLease(ctx context.Context, db postgres.DBTX, lease model.Lease, d time.Duration) (bool, error)
	// InsertFencedStep writes a step only while the lease is live, holding the run row for the statement.
	InsertFencedStep(ctx context.Context, db postgres.DBTX, lease model.Lease, step model.RunStep) (bool, error)
	// FinishFencedRun writes the terminal state and clears the lease only while the lease is live.
	FinishFencedRun(ctx context.Context, db postgres.DBTX, lease model.Lease, run model.Run) (bool, error)
	// ParkFencedRun parks the run on an approval, fenced like FinishFencedRun: it stores the parked state, ends the lease
	// and keeps the totals. ok=false when the lease is no longer live.
	ParkFencedRun(ctx context.Context, db postgres.DBTX, lease model.Lease, run model.Run, parked json.RawMessage) (bool, error)
	// FailRun is the interrupted / queued-past-deadline transition; onlyIfExpired also needs a lapsed lease.
	FailRun(ctx context.Context, db postgres.DBTX, runID uuid.UUID, code string, onlyIfExpired bool) (bool, error)
	// ResumedBy is the run that continues the given one (M3a R1), nil when none does.
	ResumedBy(ctx context.Context, db postgres.DBTX, runID uuid.UUID) (*uuid.UUID, error)
	// FindParkedRun is the run of the conversation that waits for approval on this assistant message, ok=false when there
	// is none; forUpdate holds the row for the transaction (lock order: conversation, then run).
	FindParkedRun(ctx context.Context, db postgres.DBTX, conversationID uuid.UUID, assistantMessageID string, forUpdate bool) (model.Run, bool, error)
	// LockParkedRun holds the run's row FOR UPDATE while it still waits for approval, ok=false when it does not (consumed,
	// stopped, expired or superseded meanwhile). Lock order: conversation, then run.
	LockParkedRun(ctx context.Context, db postgres.DBTX, conversationID, runID uuid.UUID) (model.Run, bool, error)
	// CancelParked ends a parked run `cancelled` with errorCode ("" for a Stop or a new message) and drops its parked state;
	// a run that is not awaiting approval is RUN_NOT_ACTIVE.
	CancelParked(ctx context.Context, db postgres.DBTX, runID uuid.UUID, errorCode string) error
	// SupersedeParked cancels every parked run of the conversation in one statement and returns what it cancelled.
	SupersedeParked(ctx context.Context, db postgres.DBTX, conversationID uuid.UUID) ([]model.SupersededRun, error)
	// ParkedState is the run's parked state (runs.pending_approval); nil when the run has none.
	ParkedState(ctx context.Context, db postgres.DBTX, runID uuid.UUID) (json.RawMessage, error)
	// MarkResumed turns a parked run into `resumed` once its decisions are consumed (R1); anything else is RUN_NOT_ACTIVE.
	MarkResumed(ctx context.Context, db postgres.DBTX, runID uuid.UUID) error
	// ClearParkedState drops runs.pending_approval of the run a continuation ended (R1, I6).
	ClearParkedState(ctx context.Context, db postgres.DBTX, runID uuid.UUID) error
	// PeakInputTokens is the largest input_tokens of a model step in the conversation's latest finished run, 0 when
	// there is none.
	PeakInputTokens(ctx context.Context, db postgres.DBTX, conversationID uuid.UUID) (int64, error)
}

type runRepo struct{}

func NewRunRepo() RunRepo { return runRepo{} }

// InsertRun proves the conversation belongs to the tenant in ctx: another org's conversation is CONVERSATION_NOT_FOUND.
func (runRepo) InsertRun(ctx context.Context, db postgres.DBTX, run model.Run) error {
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return err
	}
	tag, err := db.Exec(ctx, `INSERT INTO runs (id, tenant_id, conversation_id, assistant_message_id, status, route, model_ref, deadline_at, request_id,
			requested_model_id, locale, resumed_from_run_id)
		SELECT $1, c.tenant_id, c.id, $4, $5, $6, $7, $8, $9, $10, $11, $12 FROM conversations c WHERE c.id = $3 AND c.tenant_id = $2`,
		run.ID, tenantID, run.ConversationID, run.AssistantMessageID, run.Status, run.Route, run.ModelRef, run.DeadlineAt, run.RequestID,
		run.RequestedModelID, cmp.Or(run.Locale, model.LocaleVI), run.ResumedFromRunID)
	var pgErr *pgconn.PgError
	if stderrors.As(err, &pgErr) && pgErr.ConstraintName == constraintOneActiveRun {
		return errors.ErrRunAlreadyActive
	}
	if err != nil {
		return fmt.Errorf("insert run: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return errors.ErrConversationNotFound
	}
	return nil
}

func (runRepo) ExpireStale(ctx context.Context, db postgres.DBTX, conversationID uuid.UUID, finishTimeout time.Duration) (int64, error) {
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return 0, err
	}
	// A lapsed lease means the executor is gone; a live lease can still save a partial answer until the finish window closes.
	// A continuation that dies here clears its parent's parked state in the same statement (R1, I6); the count is the
	// runs this ended, not the parents cleared.
	var ended int64
	err = db.QueryRow(ctx, `WITH done AS (UPDATE runs SET status = $3,
			error_code = CASE WHEN lease_token IS NOT NULL AND lease_until <= now() THEN $4 ELSE $5 END,
			finished_at = now(), lease_token = NULL, lease_until = NULL
			WHERE conversation_id = $1 AND tenant_id = $2 AND status = 'running'
					AND ((lease_token IS NOT NULL AND lease_until <= now()) OR deadline_at + make_interval(secs => $6::float8) < now())
			RETURNING id, resumed_from_run_id),
		parent AS (UPDATE runs SET pending_approval = NULL
			WHERE tenant_id = $2 AND id IN (SELECT resumed_from_run_id FROM done WHERE resumed_from_run_id IS NOT NULL))
		SELECT count(*) FROM done`,
		conversationID, tenantID, model.RunStatusFailed, string(errors.CodeRunInterrupted), string(errors.CodeRunDeadlineExceeded), finishTimeout.Seconds()).Scan(&ended)
	if err != nil {
		return 0, fmt.Errorf("expire stale runs: %w", err)
	}
	return ended, nil
}

// GetRun answers RUN_NOT_ACTIVE for another tenant's run as well as a missing one, so a run id never leaks.
func (runRepo) GetRun(ctx context.Context, db postgres.DBTX, id uuid.UUID) (model.Run, error) {
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return model.Run{}, err
	}
	var run model.Run
	err = scanRun(db.QueryRow(ctx, `SELECT `+runColumns+` FROM runs WHERE id = $1 AND tenant_id = $2`, id, tenantID), &run)
	if stderrors.Is(err, pgx.ErrNoRows) {
		return model.Run{}, errors.ErrRunNotActive
	}
	if err != nil {
		return model.Run{}, fmt.Errorf("get run: %w", err)
	}
	return run, nil
}

func scanRun(row pgx.Row, run *model.Run) error {
	return row.Scan(&run.ID, &run.ConversationID, &run.AssistantMessageID, &run.Status, &run.Route, &run.ModelRef, &run.ErrorCode,
		&run.InputTokens, &run.OutputTokens, &run.DeadlineAt, &run.StartedAt, &run.FinishedAt, &run.RequestID,
		&run.RequestedModelID, &run.Locale, &run.CostUSD, &run.ResumedFromRunID)
}

// FinishRun writes the terminal state once; a run that is no longer running is RUN_NOT_ACTIVE.
func (runRepo) FinishRun(ctx context.Context, db postgres.DBTX, run model.Run) error {
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return err
	}
	tag, err := db.Exec(ctx, `UPDATE runs SET status = $3, route = $4, model_ref = $5, error_code = $6, input_tokens = $7,
		output_tokens = $8, finished_at = now(), lease_token = NULL, lease_until = NULL WHERE id = $1 AND tenant_id = $2 AND status = 'running'`,
		run.ID, tenantID, run.Status, run.Route, run.ModelRef, run.ErrorCode, run.InputTokens, run.OutputTokens)
	if err != nil {
		return fmt.Errorf("finish run: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return errors.ErrRunNotActive
	}
	return nil
}

// InsertStep proves the run belongs to the tenant in ctx: another org's run is RUN_NOT_ACTIVE, like GetRun.
func (runRepo) InsertStep(ctx context.Context, db postgres.DBTX, step model.RunStep) error {
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return err
	}
	detail := step.Detail
	if len(detail) == 0 {
		detail = []byte(`{}`)
	}
	tag, err := db.Exec(ctx, `INSERT INTO run_steps (run_id, step, tenant_id, kind, name, outcome, error_code, input_tokens,
		output_tokens, duration_ms, started_at, detail)
		SELECT r.id, $2, r.tenant_id, $4, $5, $6, $7, $8, $9, $10, $11, $12 FROM runs r WHERE r.id = $1 AND r.tenant_id = $3`,
		step.RunID, step.Step, tenantID, step.Kind, step.Name, step.Outcome, step.ErrorCode, step.InputTokens,
		step.OutputTokens, step.DurationMS, step.StartedAt, detail)
	if err != nil {
		return fmt.Errorf("insert run step: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return errors.ErrRunNotActive
	}
	return nil
}

func (runRepo) PeakInputTokens(ctx context.Context, db postgres.DBTX, conversationID uuid.UUID) (int64, error) {
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return 0, err
	}
	var peak int64
	err = db.QueryRow(ctx, `SELECT COALESCE(MAX(s.input_tokens), 0) FROM run_steps s
		WHERE s.tenant_id = $2 AND s.kind = $3 AND s.run_id = (
			SELECT r.id FROM runs r WHERE r.conversation_id = $1 AND r.tenant_id = $2 AND r.status <> $4
			ORDER BY r.finished_at DESC NULLS LAST, r.started_at DESC LIMIT 1)`,
		conversationID, tenantID, model.StepKindModel, model.RunStatusRunning).Scan(&peak)
	if err != nil {
		return 0, fmt.Errorf("peak input tokens: %w", err)
	}
	return peak, nil
}

// ClaimState is what a refused claim reads back; lease times are compared with the database clock.
type ClaimState struct {
	Found        bool
	Status       model.RunStatus
	LeaseHeld    bool
	LeaseLapsed  bool
	PastDeadline bool
	DeadlineAt   time.Time
}

// ClaimRun is the attempt-unique claim: a fresh token per attempt, tenant and conversation owner both checked.
func (runRepo) ClaimRun(ctx context.Context, db postgres.DBTX, runID uuid.UUID, lease model.Lease, d time.Duration) (model.Run, bool, error) {
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return model.Run{}, false, err
	}
	o, err := ownerOf(ctx)
	if err != nil {
		return model.Run{}, false, err
	}
	var run model.Run
	var queuedSeconds float64
	err = db.QueryRow(ctx, `UPDATE runs SET lease_owner = $4, lease_token = $5, lease_until = now() + make_interval(secs => $6::float8)
		WHERE id = $1 AND tenant_id = $2 AND status = 'running' AND lease_token IS NULL AND deadline_at > now()
			AND EXISTS (SELECT 1 FROM conversations c WHERE c.id = runs.conversation_id AND c.tenant_id = $2 AND (c.user_id::text = $3 OR c.visitor_id = $3 OR c.visitor_id || ':' || c.widget_session_id::text = $3 OR c.mcp_key_id::text = $3))
		RETURNING `+runColumns+`, EXTRACT(EPOCH FROM now() - started_at)::float8`,
		runID, tenantID, o.key, lease.Owner, lease.Token, d.Seconds()).Scan(
		&run.ID, &run.ConversationID, &run.AssistantMessageID, &run.Status, &run.Route, &run.ModelRef, &run.ErrorCode,
		&run.InputTokens, &run.OutputTokens, &run.DeadlineAt, &run.StartedAt, &run.FinishedAt, &run.RequestID, &run.RequestedModelID, &run.Locale, &run.CostUSD, &run.ResumedFromRunID, &queuedSeconds)
	if stderrors.Is(err, pgx.ErrNoRows) {
		return model.Run{}, false, nil
	}
	if err != nil {
		return model.Run{}, false, fmt.Errorf("claim run: %w", err)
	}
	run.QueuedFor = time.Duration(queuedSeconds * float64(time.Second))
	return run, true, nil
}

func (runRepo) ClaimState(ctx context.Context, db postgres.DBTX, runID uuid.UUID) (ClaimState, error) {
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return ClaimState{}, err
	}
	state := ClaimState{Found: true}
	err = db.QueryRow(ctx, `SELECT status, lease_token IS NOT NULL, COALESCE(lease_until <= now(), false), deadline_at <= now(), deadline_at
		FROM runs WHERE id = $1 AND tenant_id = $2`, runID, tenantID).Scan(&state.Status, &state.LeaseHeld, &state.LeaseLapsed, &state.PastDeadline, &state.DeadlineAt)
	if stderrors.Is(err, pgx.ErrNoRows) {
		return ClaimState{}, nil
	}
	if err != nil {
		return ClaimState{}, fmt.Errorf("read claim state: %w", err)
	}
	return state, nil
}

func (runRepo) RenewLease(ctx context.Context, db postgres.DBTX, lease model.Lease, d time.Duration) (bool, error) {
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return false, err
	}
	tag, err := db.Exec(ctx, `UPDATE runs SET lease_until = now() + make_interval(secs => $4::float8)
		WHERE id = $1 AND tenant_id = $2 AND lease_token = $3 AND status = 'running' AND lease_until > now()`,
		lease.RunID, tenantID, lease.Token, d.Seconds())
	if err != nil {
		return false, fmt.Errorf("renew lease: %w", err)
	}
	return tag.RowsAffected() == 1, nil
}

// InsertFencedStep takes the run row lock for the statement, so it serializes with the expiry transition.
func (runRepo) InsertFencedStep(ctx context.Context, db postgres.DBTX, lease model.Lease, step model.RunStep) (bool, error) {
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return false, err
	}
	detail := step.Detail
	if len(detail) == 0 {
		detail = []byte(`{}`)
	}
	tag, err := db.Exec(ctx, `INSERT INTO run_steps (run_id, step, tenant_id, kind, name, outcome, error_code, input_tokens,
		output_tokens, duration_ms, started_at, detail)
		SELECT r.id, $3, r.tenant_id, $5, $6, $7, $8, $9, $10, $11, $12, $13 FROM runs r
		WHERE r.id = $1 AND r.tenant_id = $2 AND r.lease_token = $4 AND r.status = 'running' AND r.lease_until > now()
		FOR UPDATE OF r`,
		lease.RunID, tenantID, step.Step, lease.Token, step.Kind, step.Name, step.Outcome, step.ErrorCode, step.InputTokens,
		step.OutputTokens, step.DurationMS, step.StartedAt, detail)
	if err != nil {
		return false, fmt.Errorf("insert fenced run step: %w", err)
	}
	return tag.RowsAffected() == 1, nil
}

// ListSteps returns the tenant's run steps in logical step order.
func (runRepo) ListSteps(ctx context.Context, db postgres.DBTX, runID uuid.UUID) ([]model.RunStep, error) {
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := db.Query(ctx, `SELECT run_id, step, kind, name, outcome, error_code, input_tokens, output_tokens,
		duration_ms, started_at, COALESCE(detail, '{}'::jsonb)
		FROM run_steps WHERE run_id=$1 AND tenant_id=$2 ORDER BY step`, runID, tenantID)
	if err != nil {
		return nil, fmt.Errorf("list run steps: %w", err)
	}
	defer rows.Close()
	steps := make([]model.RunStep, 0)
	for rows.Next() {
		var step model.RunStep
		if err := rows.Scan(&step.RunID, &step.Step, &step.Kind, &step.Name, &step.Outcome, &step.ErrorCode, &step.InputTokens, &step.OutputTokens, &step.DurationMS, &step.StartedAt, &step.Detail); err != nil {
			return nil, fmt.Errorf("scan run step: %w", err)
		}
		if len(step.Detail) == 0 {
			step.Detail = []byte(`{}`)
		}
		steps = append(steps, step)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate run steps: %w", err)
	}
	return steps, nil
}

func (runRepo) FinishFencedRun(ctx context.Context, db postgres.DBTX, lease model.Lease, run model.Run) (bool, error) {
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return false, err
	}
	tag, err := db.Exec(ctx, `UPDATE runs SET status = $4, route = $5, model_ref = $6, error_code = $7, input_tokens = $8,
		output_tokens = $9, cost_usd = $10, finished_at = now(), lease_token = NULL, lease_until = NULL
		WHERE id = $1 AND tenant_id = $2 AND lease_token = $3 AND status = 'running' AND lease_until > now()`,
		lease.RunID, tenantID, lease.Token, run.Status, run.Route, run.ModelRef, run.ErrorCode, run.InputTokens, run.OutputTokens, run.CostUSD)
	if err != nil {
		return false, fmt.Errorf("finish fenced run: %w", err)
	}
	return tag.RowsAffected() == 1, nil
}

func (runRepo) ParkFencedRun(ctx context.Context, db postgres.DBTX, lease model.Lease, run model.Run, parked json.RawMessage) (bool, error) {
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return false, err
	}
	tag, err := db.Exec(ctx, `UPDATE runs SET status = $4, route = $5, model_ref = $6, error_code = '', input_tokens = $7,
		output_tokens = $8, cost_usd = $9, pending_approval = $10, finished_at = now(), lease_token = NULL, lease_until = NULL
		WHERE id = $1 AND tenant_id = $2 AND lease_token = $3 AND status = 'running' AND lease_until > now()`,
		lease.RunID, tenantID, lease.Token, model.RunStatusAwaitingApproval, run.Route, run.ModelRef, run.InputTokens, run.OutputTokens, run.CostUSD, parked)
	if err != nil {
		return false, fmt.Errorf("park run: %w", err)
	}
	return tag.RowsAffected() == 1, nil
}

func (runRepo) FailRun(ctx context.Context, db postgres.DBTX, runID uuid.UUID, code string, onlyIfExpired bool) (bool, error) {
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return false, err
	}
	// A continuation that fails clears its parent's parked state in the same statement (R1, I6). The result is the count
	// of runs this ended, so flipped keeps its meaning.
	done := `UPDATE runs SET status = 'failed', error_code = $3, finished_at = now(), lease_token = NULL, lease_until = NULL
		WHERE id = $1 AND tenant_id = $2 AND status = 'running'`
	if onlyIfExpired {
		done += ` AND lease_token IS NOT NULL AND lease_until <= now()`
	}
	query := `WITH done AS (` + done + ` RETURNING id, resumed_from_run_id),
		parent AS (UPDATE runs SET pending_approval = NULL
			WHERE tenant_id = $2 AND id IN (SELECT resumed_from_run_id FROM done WHERE resumed_from_run_id IS NOT NULL))
		SELECT count(*) FROM done`
	var ended int64
	if err := db.QueryRow(ctx, query, runID, tenantID, code).Scan(&ended); err != nil {
		return false, fmt.Errorf("fail run: %w", err)
	}
	return ended == 1, nil
}

func (runRepo) FindParkedRun(ctx context.Context, db postgres.DBTX, conversationID uuid.UUID, assistantMessageID string, forUpdate bool) (model.Run, bool, error) {
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return model.Run{}, false, err
	}
	query := `SELECT ` + runColumns + ` FROM runs WHERE conversation_id = $1 AND tenant_id = $2 AND assistant_message_id = $3
		AND status = 'awaiting_approval'`
	if forUpdate {
		query += ` FOR UPDATE`
	}
	var run model.Run
	err = scanRun(db.QueryRow(ctx, query, conversationID, tenantID, assistantMessageID), &run)
	if stderrors.Is(err, pgx.ErrNoRows) {
		return model.Run{}, false, nil
	}
	if err != nil {
		return model.Run{}, false, fmt.Errorf("find parked run: %w", err)
	}
	return run, true, nil
}

func (runRepo) LockParkedRun(ctx context.Context, db postgres.DBTX, conversationID, runID uuid.UUID) (model.Run, bool, error) {
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return model.Run{}, false, err
	}
	var run model.Run
	err = scanRun(db.QueryRow(ctx, `SELECT `+runColumns+` FROM runs WHERE id = $1 AND conversation_id = $2 AND tenant_id = $3
		AND status = 'awaiting_approval' FOR UPDATE`, runID, conversationID, tenantID), &run)
	if stderrors.Is(err, pgx.ErrNoRows) {
		return model.Run{}, false, nil
	}
	if err != nil {
		return model.Run{}, false, fmt.Errorf("lock parked run: %w", err)
	}
	return run, true, nil
}

// CancelParked keeps finished_at: the park already stamped the moment the run stopped working, and the wait that
// followed is not run time.
func (runRepo) CancelParked(ctx context.Context, db postgres.DBTX, runID uuid.UUID, errorCode string) error {
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return err
	}
	tag, err := db.Exec(ctx, `UPDATE runs SET status = $3, error_code = $4, pending_approval = NULL
		WHERE id = $1 AND tenant_id = $2 AND status = 'awaiting_approval'`, runID, tenantID, model.RunStatusCancelled, errorCode)
	if err != nil {
		return fmt.Errorf("cancel parked run: %w", err)
	}
	if tag.RowsAffected() != 1 {
		return errors.ErrRunNotActive
	}
	return nil
}

func (runRepo) SupersedeParked(ctx context.Context, db postgres.DBTX, conversationID uuid.UUID) ([]model.SupersededRun, error) {
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := db.Query(ctx, `UPDATE runs SET status = $3, pending_approval = NULL
		WHERE conversation_id = $1 AND tenant_id = $2 AND status = 'awaiting_approval' RETURNING id, assistant_message_id`,
		conversationID, tenantID, model.RunStatusCancelled)
	if err != nil {
		return nil, fmt.Errorf("supersede parked runs: %w", err)
	}
	defer rows.Close()
	superseded := make([]model.SupersededRun, 0)
	for rows.Next() {
		var run model.SupersededRun
		if err := rows.Scan(&run.ID, &run.AssistantMessageID); err != nil {
			return nil, fmt.Errorf("scan superseded run: %w", err)
		}
		superseded = append(superseded, run)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate superseded runs: %w", err)
	}
	return superseded, nil
}

func (runRepo) ResumedBy(ctx context.Context, db postgres.DBTX, runID uuid.UUID) (*uuid.UUID, error) {
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	var next uuid.UUID
	err = db.QueryRow(ctx, `SELECT id FROM runs WHERE resumed_from_run_id = $1 AND tenant_id = $2`, runID, tenantID).Scan(&next)
	if stderrors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read resumed-by run: %w", err)
	}
	return &next, nil
}

func (runRepo) ParkedState(ctx context.Context, db postgres.DBTX, runID uuid.UUID) (json.RawMessage, error) {
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	var state json.RawMessage
	err = db.QueryRow(ctx, `SELECT pending_approval FROM runs WHERE id = $1 AND tenant_id = $2`, runID, tenantID).Scan(&state)
	if stderrors.Is(err, pgx.ErrNoRows) {
		return nil, errors.ErrRunNotActive
	}
	if err != nil {
		return nil, fmt.Errorf("read parked state: %w", err)
	}
	return state, nil
}

func (runRepo) MarkResumed(ctx context.Context, db postgres.DBTX, runID uuid.UUID) error {
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return err
	}
	tag, err := db.Exec(ctx, `UPDATE runs SET status = $3 WHERE id = $1 AND tenant_id = $2 AND status = 'awaiting_approval'`,
		runID, tenantID, model.RunStatusResumed)
	if err != nil {
		return fmt.Errorf("mark run resumed: %w", err)
	}
	if tag.RowsAffected() != 1 {
		return errors.ErrRunNotActive
	}
	return nil
}

func (runRepo) ClearParkedState(ctx context.Context, db postgres.DBTX, runID uuid.UUID) error {
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return err
	}
	if _, err := db.Exec(ctx, `UPDATE runs SET pending_approval = NULL WHERE id = $1 AND tenant_id = $2`, runID, tenantID); err != nil {
		return fmt.Errorf("clear parked state: %w", err)
	}
	return nil
}

func (runRepo) LatestRun(ctx context.Context, db postgres.DBTX, conversationID uuid.UUID) (model.Run, bool, error) {
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return model.Run{}, false, err
	}
	var run model.Run
	err = scanRun(db.QueryRow(ctx, `SELECT `+runColumns+` FROM runs WHERE conversation_id = $1 AND tenant_id = $2
		ORDER BY started_at DESC, id DESC LIMIT 1`, conversationID, tenantID), &run)
	if stderrors.Is(err, pgx.ErrNoRows) {
		return model.Run{}, false, nil
	}
	if err != nil {
		return model.Run{}, false, fmt.Errorf("latest run: %w", err)
	}
	return run, true, nil
}

func (runRepo) CountVisitorRuns(ctx context.Context, db postgres.DBTX, visitorID string) (int, error) {
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return 0, err
	}
	// Acquire the lock in its own statement: a count in the locking statement would retain the snapshot from before
	// a concurrent BeginRun committed, even after waiting for its visitor lock.
	var locked string
	err = db.QueryRow(ctx, `SELECT id FROM widget_visitors WHERE id = $1 AND tenant_id = $2 FOR UPDATE`, visitorID, tenantID).Scan(&locked)
	if stderrors.Is(err, pgx.ErrNoRows) {
		return 0, errors.ErrVisitorNotFound
	}
	if err != nil {
		return 0, fmt.Errorf("lock visitor for run: %w", err)
	}
	var live int
	err = db.QueryRow(ctx, `SELECT count(*) FROM runs r JOIN conversations c ON c.id = r.conversation_id
		WHERE c.tenant_id = $2 AND c.visitor_id = $1 AND r.status = 'running' AND r.deadline_at > now()`, visitorID, tenantID).Scan(&live)
	if err != nil {
		return 0, fmt.Errorf("count visitor runs: %w", err)
	}
	return live, nil
}

func (runRepo) CountKeyRuns(ctx context.Context, db postgres.DBTX, keyID uuid.UUID) (int, error) {
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return 0, err
	}
	// The lock has its own statement for the reason given at CountVisitorRuns.
	var locked uuid.UUID
	err = db.QueryRow(ctx, `SELECT id FROM agent_mcp_keys WHERE id = $1 AND tenant_id = $2 FOR UPDATE`, keyID, tenantID).Scan(&locked)
	if stderrors.Is(err, pgx.ErrNoRows) {
		return 0, errors.ErrMCPKeyNotFound
	}
	if err != nil {
		return 0, fmt.Errorf("lock mcp key for run: %w", err)
	}
	var live int
	err = db.QueryRow(ctx, `SELECT count(*) FROM runs r JOIN conversations c ON c.id = r.conversation_id
		WHERE c.tenant_id = $2 AND c.mcp_key_id = $1 AND r.status = 'running' AND r.deadline_at > now()`, keyID, tenantID).Scan(&live)
	if err != nil {
		return 0, fmt.Errorf("count mcp key runs: %w", err)
	}
	return live, nil
}
