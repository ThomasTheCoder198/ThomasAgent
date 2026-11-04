package model

import (
	"bytes"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestNewVisitorIDAndCredential(t *testing.T) {
	id, err := NewVisitorID(bytes.NewReader(bytes.Repeat([]byte{1, 70, 130, 200}, 40)))
	require.NoError(t, err)
	require.Regexp(t, `^vis_[0-9A-Za-z]{22}$`, id)
	require.True(t, IsVisitorID(id))
	for _, bad := range []string{"", "vis_", "vis_short", "VIS_" + strings.Repeat("a", 22), "vis_" + strings.Repeat("a", 21) + "-"} {
		require.False(t, IsVisitorID(bad), bad)
	}

	credential, err := NewCredential(bytes.NewReader(bytes.Repeat([]byte{7}, CredentialBytes)))
	require.NoError(t, err)
	require.Len(t, credential, 43, "32 random bytes in unpadded base64url")
	_, err = NewCredential(bytes.NewReader([]byte{1}))
	require.Error(t, err)
}

func TestCredentialMatchesComparesTheStoredHash(t *testing.T) {
	hash := HashCredential("secret")
	require.Len(t, hash, 32)
	require.True(t, CredentialMatches(hash, "secret"))
	require.False(t, CredentialMatches(hash, "secret2"))
	require.False(t, CredentialMatches(hash, ""))
	require.False(t, CredentialMatches(nil, "secret"))
}

func TestNormalizeIdentity(t *testing.T) {
	name, email, err := NormalizeIdentity("  Lan Anh ", " Lan@Example.com ")
	require.NoError(t, err)
	require.Equal(t, "Lan Anh", name)
	require.Equal(t, "Lan@Example.com", email)

	long := strings.Repeat("a", 243) + "@b.example" // 253 runes
	_, _, err = NormalizeIdentity("x", long)
	require.NoError(t, err)
	for _, tc := range []struct{ name, email string }{
		{"", "a@b.co"},
		{"   ", "a@b.co"},
		{strings.Repeat("ê", IdentityNameMaxRunes+1), "a@b.co"},
		{"x", ""},
		{"x", "not-an-email"},
		{"x", "Tên <a@b.co>"},
		{"x", "a@b.co, c@d.co"},
		{"x", strings.Repeat("a", IdentityEmailMaxRunes) + "@b.co"},
	} {
		_, _, err := NormalizeIdentity(tc.name, tc.email)
		require.Error(t, err, "%q %q", tc.name, tc.email)
	}
	_, _, err = NormalizeIdentity(strings.Repeat("ê", IdentityNameMaxRunes), "a@b.co")
	require.NoError(t, err, "the limit counts runes, not bytes")
}

func TestVisitorHasIdentity(t *testing.T) {
	s := "x"
	require.False(t, Visitor{}.HasIdentity())
	require.False(t, Visitor{Name: &s}.HasIdentity())
	require.True(t, Visitor{Name: &s, Email: &s}.HasIdentity())
}
