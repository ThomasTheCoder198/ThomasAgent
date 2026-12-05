package dto

import "github.com/thomasthecoder198/thomastheragx/backend-core/internal/auth/model"

type UserResponse struct {
	ID          string `json:"id"`
	Email       string `json:"email"`
	DisplayName string `json:"displayName"`
}

func NewUserResponse(user model.User) UserResponse {
	return UserResponse{ID: user.ID.String(), Email: user.Email, DisplayName: user.DisplayName}
}

// MembershipResponse is one org the user belongs to with the normalized permission codes held there.
type MembershipResponse struct {
	OrgID       string   `json:"orgId"`
	Permissions []string `json:"permissions"`
}

// MeResponse tells the web app who is signed in and what to show. The platform admin has no memberships: they hold
// every permission in every org. Core stays the authority; the UI only hides what the user cannot do.
type MeResponse struct {
	User        UserResponse         `json:"user"`
	Kind        string               `json:"kind"`
	Memberships []MembershipResponse `json:"memberships"`
}
