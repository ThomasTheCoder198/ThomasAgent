package visitorctx_test

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/visitorctx"
)

func TestVisitorRoundTripsThroughContext(t *testing.T) {
	_, ok := visitorctx.From(context.Background())
	require.False(t, ok)
	want := visitorctx.Visitor{ID: "vis_abc", WidgetID: uuid.New()}
	got, ok := visitorctx.From(visitorctx.With(context.Background(), want))
	require.True(t, ok)
	require.Equal(t, want, got)
	_, ok = visitorctx.From(visitorctx.With(context.Background(), visitorctx.Visitor{}))
	require.False(t, ok, "an empty visitor is no visitor")
}

func TestHashIsAShortStablePrefixThatHidesTheID(t *testing.T) {
	h := visitorctx.Hash("vis_abc")
	require.Len(t, h, 16)
	require.Equal(t, h, visitorctx.Hash("vis_abc"))
	require.NotEqual(t, h, visitorctx.Hash("vis_abd"))
	require.NotContains(t, h, "vis_")
}
