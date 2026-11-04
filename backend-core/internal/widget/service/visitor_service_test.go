package service

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	convmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/conversation/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/pagination"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/widget/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/widget/repository"
)

type visitorFake struct {
	repository.VisitorRepo
	calls    []string
	stopErr  error
	eraseErr error
}

func (f *visitorFake) Get(context.Context, postgres.DBTX, uuid.UUID, string, bool) (model.Visitor, error) {
	f.calls = append(f.calls, "lock")
	return model.Visitor{}, nil
}
func (f *visitorFake) Running(context.Context, postgres.DBTX, uuid.UUID, string) ([]convmodel.Run, error) {
	f.calls = append(f.calls, "running")
	return []convmodel.Run{{ID: uuid.New(), DeadlineAt: time.Now().Add(time.Minute)}}, nil
}
func (f *visitorFake) Stop(context.Context, uuid.UUID, time.Time) error {
	f.calls = append(f.calls, "stop")
	return f.stopErr
}
func (f *visitorFake) Erase(context.Context, postgres.DBTX, uuid.UUID, string) error {
	f.calls = append(f.calls, "erase")
	return f.eraseErr
}
func TestVisitorEraseStopsBeforeDeleteAndAuditsOnlyHash(t *testing.T) {
	for _, failure := range []string{"", "stop", "erase"} {
		t.Run(failure, func(t *testing.T) {
			base := newFixture(t)
			_, err := base.svc.Put(base.ctx, base.agent, input())
			require.NoError(t, err)
			fake := &visitorFake{}
			if failure == "stop" {
				fake.stopErr = errors.ErrInternalError
			}
			if failure == "erase" {
				fake.eraseErr = errors.ErrInternalError
			}
			writer := &fakeAudit{}
			svc := NewVisitorService(VisitorServiceParams{Tx: inlineTx{}, Widgets: base.repo, Visitors: fake, Stopper: fake, Audit: writer, FinishTimeout: time.Second})
			err = svc.Erase(base.ctx, base.agent, "vis_0123456789abcdefghijkl")
			if failure != "" {
				require.Error(t, err)
				require.Empty(t, writer.events)
				if failure == "stop" {
					require.Equal(t, []string{"lock", "running", "stop"}, fake.calls)
				}
				return
			}
			require.NoError(t, err)
			require.Equal(t, []string{"lock", "running", "stop", "erase"}, fake.calls)
			require.Len(t, writer.events, 1)
			require.Equal(t, "widget.visitor.erased", writer.events[0].Action)
			require.Equal(t, "operator", writer.events[0].Actor)
			require.Len(t, writer.events[0].Metadata["vidHash"], 16)
			require.NotContains(t, writer.events[0].TargetID, "vis_")
		})
	}
}

func TestVisitorCursorRoundTripAndRejectsMalformed(t *testing.T) {
	at := time.Date(2026, 11, 4, 12, 0, 0, 123, time.UTC)
	id := "vis_0123456789abcdefghijkl"
	cursor := pagination.EncodeTime(at, id)
	got, gotID, err := decodeVisitorCursor(cursor)
	require.NoError(t, err)
	require.Equal(t, at, got)
	require.Equal(t, id, gotID)
	for _, bad := range []string{"!", "YWJj", pagination.EncodeTime(at, "other")} {
		_, _, err = decodeVisitorCursor(bad)
		require.Error(t, err)
	}
}
