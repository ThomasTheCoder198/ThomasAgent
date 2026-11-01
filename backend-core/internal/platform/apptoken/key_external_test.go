package apptoken_test

import (
	"crypto/ed25519"
	"encoding/base64"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/apptoken"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/config"
)

func TestParsePreviousPublicKeys(t *testing.T) {
	keys, err := apptoken.ParsePreviousPublicKeys("old-1=T4TuujHhkRerUA3YnFui/pUUtA2yyb7u0TTAiXVh5Xw=")
	require.NoError(t, err)
	require.Equal(t, "old-1", keys[0].ID)
	require.Len(t, keys[0].Key, ed25519.PublicKeySize)
	for _, bad := range []string{"old-1", "=abc", "old-1=notbase64!", "old-1=" + base64.StdEncoding.EncodeToString([]byte("short"))} {
		_, err := apptoken.ParsePreviousPublicKeys(bad)
		require.Error(t, err, bad)
	}
	empty, err := apptoken.ParsePreviousPublicKeys("")
	require.NoError(t, err)
	require.Empty(t, empty)
}

func TestParsePreviousPublicKeys_ManyEntriesAndStrictShape(t *testing.T) {
	first := base64.StdEncoding.EncodeToString(make([]byte, ed25519.PublicKeySize))
	second := base64.StdEncoding.EncodeToString([]byte("0123456789abcdef0123456789abcdef"))
	keys, err := apptoken.ParsePreviousPublicKeys(" old-1=" + first + " , old-2=" + second + " ")
	require.NoError(t, err)
	require.Len(t, keys, 2)
	require.Equal(t, "old-1", keys[0].ID)
	require.Equal(t, "old-2", keys[1].ID)

	blank, err := apptoken.ParsePreviousPublicKeys("   ")
	require.NoError(t, err)
	require.Empty(t, blank, "a blank value means no previous keys")

	for _, bad := range []string{"old-1=" + first + ",", ",old-1=" + first, "old-1=" + first + ",,old-2=" + second} {
		_, err := apptoken.ParsePreviousPublicKeys(bad)
		require.ErrorIs(t, err, errors.ErrAppPreviousPublicKeysInvalid, "an empty entry is a typo, not a key: %q", bad)
	}
	_, err = apptoken.ParsePreviousPublicKeys("old-1=notbase64!")
	require.ErrorIs(t, err, errors.ErrAppPreviousPublicKeysInvalid)
}

func newSignerWithKeys(t *testing.T, kid, previous string) (*apptoken.Signer, ed25519.PublicKey) {
	t.Helper()
	pub, key, err := ed25519.GenerateKey(nil)
	require.NoError(t, err)
	cfg := config.AppConfig{
		SigningKeyID: kid, TokenIssuer: "thomas-core", TokenAudience: "ragx", TokenTTL: time.Minute, PreviousPublicKeys: previous,
	}
	return apptoken.NewAppTokenSigner(key, cfg, func() time.Time { return time.Unix(1791000000, 0) }, func() string { return "jti-0001" }), pub
}

func encodedKey(t *testing.T) string {
	t.Helper()
	pub, _, err := ed25519.GenerateKey(nil)
	require.NoError(t, err)
	return base64.StdEncoding.EncodeToString(pub)
}

func TestPublicKeys_CurrentFirstThenPreviousInConfigOrder(t *testing.T) {
	previous := "old-1=" + encodedKey(t) + ",old-2=" + encodedKey(t)
	signer, current := newSignerWithKeys(t, "dev-2", previous)

	keys := signer.PublicKeys()
	require.Len(t, keys, 3)
	require.Equal(t, "dev-2", keys[0].ID)
	require.Equal(t, current, keys[0].Key, "the current public key is derived from the signing key")
	require.Equal(t, "old-1", keys[1].ID)
	require.Equal(t, "old-2", keys[2].ID)
}

func TestPublicKeys_DuplicateKidsAreRemovedAndTheCurrentKeyWins(t *testing.T) {
	stale := encodedKey(t)
	previous := "dev-2=" + stale + ",old-1=" + encodedKey(t) + ",old-1=" + encodedKey(t)
	signer, current := newSignerWithKeys(t, "dev-2", previous)

	keys := signer.PublicKeys()
	require.Len(t, keys, 2)
	require.Equal(t, "dev-2", keys[0].ID)
	require.Equal(t, current, keys[0].Key, "a previous entry with the current kid never replaces the current key")
	require.Equal(t, "old-1", keys[1].ID)
}

func TestPublicKeys_WithoutPreviousKeysIsJustTheCurrentOne(t *testing.T) {
	signer, current := newSignerWithKeys(t, "dev-1", "")
	require.Equal(t, []apptoken.PublicKey{{ID: "dev-1", Key: current}}, signer.PublicKeys())
}

func TestPublicKeys_ReturnsACopy(t *testing.T) {
	signer, current := newSignerWithKeys(t, "dev-1", "old-1="+encodedKey(t))
	keys := signer.PublicKeys()
	keys[0].Key[0] ^= 0xff
	keys[1] = apptoken.PublicKey{}
	require.Equal(t, current, signer.PublicKeys()[0].Key, "callers cannot change the keys the signer publishes")
	require.Equal(t, "old-1", signer.PublicKeys()[1].ID)
}
