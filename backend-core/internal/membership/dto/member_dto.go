// Package dto holds the JSON request and response types of the members API.
package dto

import (
	"time"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/membership/model"
)

// InviteRequest is the body of POST /orgs/{orgId}/members. Permissions must be present (an empty list is allowed);
// Locale is the language of the invitation email and defaults to the Accept-Language header.
type InviteRequest struct {
	Email       string   `json:"email"`
	Permissions []string `json:"permissions"`
	Locale      string   `json:"locale"`
}

// UpdateRequest is the body of PATCH /orgs/{orgId}/members/{memberId}.
type UpdateRequest struct {
	Permissions []string `json:"permissions"`
}

// MemberResponse is one member or pending invitation. Status is the effective one: invited, active or expired.
type MemberResponse struct {
	ID              string     `json:"id"`
	Email           string     `json:"email"`
	DisplayName     string     `json:"displayName"`
	Permissions     []string   `json:"permissions"`
	Status          string     `json:"status"`
	InvitedBy       string     `json:"invitedBy"`
	InvitedAt       time.Time  `json:"invitedAt"`
	InviteExpiresAt time.Time  `json:"inviteExpiresAt"`
	JoinedAt        *time.Time `json:"joinedAt"`
	EmailStatus     string     `json:"emailStatus"`
	EmailSentAt     *time.Time `json:"emailSentAt"`
}

// NewMemberResponse maps a member; now decides whether a pending invitation has expired.
func NewMemberResponse(m model.Member, now time.Time) MemberResponse {
	return MemberResponse{
		ID: m.ID.String(), Email: m.Email, DisplayName: m.DisplayName, Permissions: m.Permissions.Strings(),
		Status: m.EffectiveStatus(now), InvitedBy: m.InvitedBy.String(), InvitedAt: m.InvitedAt, InviteExpiresAt: m.InviteExpiresAt,
		JoinedAt: m.JoinedAt, EmailStatus: m.EmailStatus, EmailSentAt: m.EmailSentAt,
	}
}

// NewMemberResponses maps a page of members.
func NewMemberResponses(members []model.Member, now time.Time) []MemberResponse {
	out := make([]MemberResponse, 0, len(members))
	for _, m := range members {
		out = append(out, NewMemberResponse(m, now))
	}
	return out
}

// ResendRequest is the optional body of POST /orgs/{orgId}/members/{memberId}/resend.
type ResendRequest struct {
	Locale string `json:"locale"`
}
