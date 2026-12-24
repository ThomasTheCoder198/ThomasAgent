package service

import (
	"context"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/config"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/usage/model"
)

const (
	usageDay        = 24 * time.Hour
	usageDateLayout = time.RFC3339
	maxOrgIDLength  = 200

	// Query parameters named in validation errors.
	fieldFrom  = "from"
	fieldTo    = "to"
	fieldOrgID = "orgId"
)

// UsageReader is declared at the service boundary; its cross-tenant aggregate is only used by UsageService (R1).
type UsageReader interface {
	SummaryAcrossTenants(ctx context.Context, db postgres.DBTX, from, to time.Time, orgID string) (model.Summary, error)
}

type UsageService interface {
	Summary(ctx context.Context, from, to, orgID string) (model.Summary, error)
}

type UsageServiceImpl struct {
	db   postgres.DBTX
	repo UsageReader
	cfg  config.UsageConfig
	now  func() time.Time
}

func NewUsageService(db postgres.DBTX, repo UsageReader, cfg config.UsageConfig, now func() time.Time) UsageService {
	return &UsageServiceImpl{db: db, repo: repo, cfg: cfg, now: now}
}

func (s *UsageServiceImpl) Summary(ctx context.Context, fromRaw, toRaw, orgID string) (model.Summary, error) {
	if orgID != "" && !validOrgID(orgID) {
		return model.Summary{}, errors.FieldError(fieldOrgID, errors.FieldCodeInvalid)
	}
	from, to, err := usageRange(s.now(), s.cfg, fromRaw, toRaw)
	if err != nil {
		return model.Summary{}, err
	}
	summary, err := s.readSummary(ctx, from, to, orgID)
	if err != nil {
		return model.Summary{}, err
	}
	summary.From, summary.To = from, to
	return summary, nil
}

func (s *UsageServiceImpl) readSummary(ctx context.Context, from, to time.Time, orgID string) (model.Summary, error) {
	if s.db == nil {
		return s.repo.SummaryAcrossTenants(ctx, nil, from, to, orgID)
	}
	starter, ok := s.db.(interface {
		BeginTx(context.Context, pgx.TxOptions) (pgx.Tx, error)
	})
	if !ok {
		return model.Summary{}, errors.ErrInternalError
	}
	tx, err := starter.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return model.Summary{}, errors.ErrInternalError.WithCause(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	summary, err := s.repo.SummaryAcrossTenants(ctx, tx, from, to, orgID)
	if err != nil {
		// Checked before Commit: a failed statement aborts the tx, and Commit's rollback error would hide the cause.
		return model.Summary{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return model.Summary{}, errors.ErrInternalError.WithCause(err)
	}
	return summary, nil
}

func usageRange(now time.Time, cfg config.UsageConfig, fromRaw, toRaw string) (time.Time, time.Time, error) {
	if fromRaw == "" && toRaw == "" {
		to := now.UTC().Truncate(usageDay).Add(usageDay)
		return to.AddDate(0, 0, -cfg.DefaultRangeDays), to, nil
	}
	if fromRaw == "" {
		return time.Time{}, time.Time{}, errors.FieldError(fieldFrom, errors.FieldCodeRequired)
	}
	if toRaw == "" {
		return time.Time{}, time.Time{}, errors.FieldError(fieldTo, errors.FieldCodeRequired)
	}
	from, err := parseUsageTime(fieldFrom, fromRaw)
	if err != nil {
		return time.Time{}, time.Time{}, err
	}
	to, err := parseUsageTime(fieldTo, toRaw)
	if err != nil {
		return time.Time{}, time.Time{}, err
	}
	if !from.Before(to) {
		return time.Time{}, time.Time{}, errors.FieldError(fieldFrom, errors.FieldCodeInvalid)
	}
	if to.Sub(from) > time.Duration(cfg.MaxRangeDays)*usageDay {
		return time.Time{}, time.Time{}, errors.FieldError(fieldTo, errors.FieldCodeInvalid)
	}
	return from, to, nil
}

func parseUsageTime(field, raw string) (time.Time, error) {
	parsed, err := time.Parse(usageDateLayout, raw)
	if err != nil {
		return time.Time{}, errors.FieldError(field, errors.FieldCodeInvalid)
	}
	return parsed.UTC(), nil
}

func validOrgID(value string) bool {
	if !utf8.ValidString(value) || len(value) > maxOrgIDLength || strings.TrimSpace(value) != value {
		return false
	}
	for _, r := range value {
		if unicode.IsControl(r) {
			return false
		}
	}
	return true
}
