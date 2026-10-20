package service

import (
	"context"
	"log/slog"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	convmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/conversation/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/config"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/logging"
)

const (
	fieldText = "text"

	logSteerRequested = "chat steer requested"
)

// ActiveRunReader is the part of ChatStore the steer endpoint uses (the consumer declares it, rule 2). ActiveRun is
// scoped to the caller's tenant and user, and answers RUN_NOT_ACTIVE for a run that is missing, another org's,
// another user's or finished, so none of them can be told apart (Q8).
type ActiveRunReader interface {
	ActiveRun(ctx context.Context, runID uuid.UUID) (convmodel.Run, error)
}

// SteerPusher queues a steer text for the worker that runs the run, on any replica (control.Bus.Steer).
type SteerPusher interface {
	Steer(ctx context.Context, runID uuid.UUID, text string, maxPending int, until time.Time) error
}

// SteerService accepts a steer text for a run that is running in the caller's org (R17).
type SteerService interface {
	Steer(ctx context.Context, runID uuid.UUID, text string) error
}

type SteerServiceImpl struct {
	runs ActiveRunReader
	bus  SteerPusher
	cfg  config.ChatConfig
	log  *slog.Logger
}

func NewSteerService(runs ActiveRunReader, bus SteerPusher, cfg config.ChatConfig, log *slog.Logger) SteerService {
	return &SteerServiceImpl{runs: runs, bus: bus, cfg: cfg, log: log}
}

// Steer checks the text, proves the run is the caller's and still running, then queues the text. The tenant never
// reaches the bus: the tenant-scoped ActiveRun lookup is what keeps one org from steering another's run (rule 11).
func (s *SteerServiceImpl) Steer(ctx context.Context, runID uuid.UUID, text string) (err error) {
	// A steer has its own request id; run_id joins it to the run's trail (W9). The text is content and is never logged.
	started := time.Now()
	defer func() {
		s.log.InfoContext(ctx, logSteerRequested, logging.FieldRunID, runID, logging.FieldErrorCode, codeOf(err),
			logging.FieldDurationMS, time.Since(started).Milliseconds())
	}()
	text = strings.TrimSpace(text)
	if text == "" {
		return errors.FieldError(fieldText, errors.FieldCodeRequired)
	}
	if utf8.RuneCountInString(text) > s.cfg.SteerMaxRunes {
		return errors.FieldError(fieldText, errors.FieldCodeInvalid)
	}
	run, err := s.runs.ActiveRun(ctx, runID)
	if err != nil {
		return err
	}
	// The text can matter only while the run lives, which is until deadline_at plus the finish timeout (as the stop key).
	return s.bus.Steer(ctx, runID, text, s.cfg.SteerMaxPending, run.DeadlineAt.Add(s.cfg.FinishTimeout))
}
