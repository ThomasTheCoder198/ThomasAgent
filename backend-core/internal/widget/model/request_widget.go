package model

import (
	"context"
	"sync/atomic"

	"github.com/google/uuid"
)

type requestWidgetKey struct{}

// WithRequestWidget provides request-local log metadata, separate from the verified tenant and visitor claims.
func WithRequestWidget(ctx context.Context) context.Context {
	return context.WithValue(ctx, requestWidgetKey{}, &atomic.Pointer[uuid.UUID]{})
}

func RecordRequestWidget(ctx context.Context, id uuid.UUID) {
	if slot, ok := ctx.Value(requestWidgetKey{}).(*atomic.Pointer[uuid.UUID]); ok {
		slot.Store(&id)
	}
}

func RequestWidgetID(ctx context.Context) string {
	if slot, ok := ctx.Value(requestWidgetKey{}).(*atomic.Pointer[uuid.UUID]); ok {
		if id := slot.Load(); id != nil {
			return id.String()
		}
	}
	return ""
}
