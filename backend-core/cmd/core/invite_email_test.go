package main

import (
	"testing"

	"github.com/stretchr/testify/require"

	apperrors "github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
)

func TestNewCoreRuntime_RejectsUnknownMailProvider(t *testing.T) {
	setIdentityEnv(t)
	t.Setenv("CORE_DATABASE_URL", "postgres://u:p@127.0.0.1:5432/thomas")
	t.Setenv("CORE_REDIS_URL", "redis://127.0.0.1:6379/0")
	t.Setenv("CORE_LOGS_OTLP_ENDPOINT", "")
	t.Setenv("CORE_MAIL_PROVIDER", "sendgrid")

	_, err := newCoreRuntime(t.Context())
	require.ErrorIs(t, err, apperrors.ErrMailProviderUnknown)
}

func TestInviteEmailConsumer_ReturnsNilWhenDisabled(t *testing.T) {
	rt := &coreRuntime{}
	consumer, handler, err := rt.inviteEmailConsumer(t.Context(), nil, nil)
	require.NoError(t, err)
	require.Nil(t, consumer)
	require.Nil(t, handler)
}
