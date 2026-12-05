package main

import (
	"context"

	authmiddleware "github.com/thomasthecoder198/thomastheragx/backend-core/internal/auth/middleware"
	authmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/auth/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	memberrepository "github.com/thomasthecoder198/thomastheragx/backend-core/internal/membership/repository"
	memberservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/membership/service"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/tenant"
)

// interimPrincipalReader builds the acting principal from the session user and, for a member, their active membership
// in the org of the request. It is REPLACED by B3's PrincipalFrom (the per-request principal loaded by its
// middleware); until then the members service is the only reader and RequireMember does not exist yet.
type interimPrincipalReader struct {
	members memberrepository.MemberRepo
}

func (r interimPrincipalReader) Principal(ctx context.Context) (memberservice.Principal, error) {
	user, ok := authmiddleware.UserFromContext(ctx)
	if !ok {
		return memberservice.Principal{}, errors.ErrUnauthenticated
	}
	if user.Kind == authmodel.KindPlatformAdmin {
		return memberservice.Principal{UserID: user.ID, Kind: user.Kind}, nil
	}
	orgID, err := tenant.ID(ctx)
	if err != nil {
		return memberservice.Principal{}, err
	}
	memberships, err := r.members.FindMembershipsAcrossTenants(ctx, user.ID)
	if err != nil {
		return memberservice.Principal{}, errors.Normalize(err)
	}
	for _, membership := range memberships {
		if membership.OrgID == orgID {
			return memberservice.Principal{UserID: user.ID, Kind: user.Kind, Permissions: membership.Permissions}, nil
		}
	}
	// A member of another org learns nothing about this one.
	return memberservice.Principal{}, errors.ErrNotFound
}
