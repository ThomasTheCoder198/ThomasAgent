package service

import (
	"context"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/appproxy/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/httpx"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/ragx"
)

// Forwarder is satisfied by *ragx.Caller.
type Forwarder interface {
	Forward(ctx context.Context, in ragx.ForwardRequest) (ragx.ForwardResponse, error)
}

type AppProxyService interface {
	Forward(ctx context.Context, call model.AppCall) (model.AppResponse, error)
}

type AppProxyServiceImpl struct {
	forwarder Forwarder
}

func NewAppProxyService(forwarder Forwarder) AppProxyService {
	return &AppProxyServiceImpl{forwarder: forwarder}
}

// Forward checks what the browser asked for and forwards it with a scope taken from the method. The org is
// already in ctx (RequireOrg); the token's oid comes only from there.
func (s *AppProxyServiceImpl) Forward(ctx context.Context, call model.AppCall) (model.AppResponse, error) {
	path, ok := model.CanonicalAppPath(call.Path)
	if !ok {
		return model.AppResponse{}, errors.ErrNotFound
	}
	scope, ok := model.ScopeFor(call.Method)
	if !ok {
		return model.AppResponse{}, errors.ErrMethodNotAllowed
	}
	if call.IdempotencyKey != "" && !httpx.ValidIdempotencyKey(call.IdempotencyKey) {
		return model.AppResponse{}, errors.FieldError(httpx.HeaderIdempotencyKey, errors.FieldCodeInvalid)
	}
	res, err := s.forwarder.Forward(ctx, ragx.ForwardRequest{
		Method: call.Method, Path: path, RawQuery: call.RawQuery, Route: call.Route, ContentType: call.ContentType,
		IdempotencyKey: call.IdempotencyKey, AcceptLanguage: call.AcceptLanguage, Body: call.Body, Scope: scope,
	})
	if err != nil {
		return model.AppResponse{}, err
	}
	return model.AppResponse{Status: res.Status, ContentType: res.ContentType, Body: res.Body}, nil
}
