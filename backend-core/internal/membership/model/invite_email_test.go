package model

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestInviteEmailTemplate_RendersVIAndENWithEscaping(t *testing.T) {
	expires := time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)
	data := InviteEmailData{
		OrgName:     `Acme <b>"Org"</b>`,
		InviterName: "Olivia\r\nOwner",
		Email:       "member@example.test",
		LoginURL:    "https://app.example.test/login",
		ExpiresAt:   expires,
	}

	en, err := InviteEmailTemplate.Render("en", data)
	require.NoError(t, err)
	require.Equal(t, `Olivia Owner invited you to join Acme <b>"Org"</b> on Thomas`, en.Subject)
	require.Contains(t, en.Text, "19 December 2026 (UTC)")
	require.Contains(t, en.Text, `Acme <b>"Org"</b>`)
	require.Contains(t, en.HTML, "Acme &lt;b&gt;&#34;Org&#34;&lt;/b&gt;")
	require.NotContains(t, en.HTML, "<b>")

	vi, err := InviteEmailTemplate.Render("fr", InviteEmailData{
		OrgName:   "ThomasOrg",
		Email:     "member@example.test",
		LoginURL:  "https://app.example.test/login",
		ExpiresAt: expires,
	})
	require.NoError(t, err)
	require.Equal(t, "Bạn được mời tham gia ThomasOrg trên Thomas", vi.Subject)
	require.Contains(t, vi.Text, "19/12/2026 (UTC)")
	require.Contains(t, vi.Text, "Đăng nhập với Google")
}
