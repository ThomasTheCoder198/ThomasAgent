package service

import (
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/config"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/widget/model"
)

var tokenKey = strings.Repeat("k", config.MinimumSecretLength)

func tokenConfig() config.WidgetConfig {
	return config.WidgetConfig{TokenKey: tokenKey, TokenIssuer: "thomas-core-widget", TokenTTL: 15 * time.Minute}
}

func sampleClaims() model.VisitorClaims {
	return model.VisitorClaims{TenantID: "org-a", WidgetID: uuid.New(), AgentID: uuid.New(), VisitorID: "vis_0123456789abcdefghijkl", ParentOrigin: "http://127.0.0.1:8300", SessionID: uuid.New()}
}

func newTokens(now *time.Time) VisitorTokens {
	return NewVisitorTokens(tokenConfig(), func() time.Time { return *now }, func() string { return "jti-1" })
}

func TestVisitorTokens_RoundTrip(t *testing.T) {
	now := time.Date(2026, 11, 4, 10, 0, 0, 0, time.UTC)
	tokens := newTokens(&now)
	claims := sampleClaims()
	token, expires, err := tokens.Issue(claims)
	require.NoError(t, err)
	require.Equal(t, now.Add(15*time.Minute), expires)
	got, err := tokens.Verify(token)
	require.NoError(t, err)
	require.Equal(t, claims, got)

	parsed, _, err := jwt.NewParser().ParseUnverified(token, jwt.MapClaims{})
	require.NoError(t, err)
	require.Equal(t, "thomas-visitor+jwt", parsed.Header["typ"])
	require.Equal(t, "HS256", parsed.Header["alg"])
	m := parsed.Claims.(jwt.MapClaims)
	for _, name := range []string{"iss", "oid", "wid", "aid", "vid", "po", "sid", "iat", "exp", "jti"} {
		require.Contains(t, m, name)
	}
	require.NotContains(t, m, "org", "po is deliberately not named org")
}

func TestVisitorTokens_ExpiryHasNoLeeway(t *testing.T) {
	now := time.Date(2026, 11, 4, 10, 0, 0, 0, time.UTC)
	tokens := newTokens(&now)
	token, expires, err := tokens.Issue(sampleClaims())
	require.NoError(t, err)
	now = expires.Add(-time.Second)
	_, err = tokens.Verify(token)
	require.NoError(t, err)
	now = expires
	_, err = tokens.Verify(token)
	require.ErrorIs(t, err, errors.ErrVisitorTokenInvalid)
}

func signed(t *testing.T, method jwt.SigningMethod, key any, typ string, claims jwt.MapClaims) string {
	t.Helper()
	token := jwt.NewWithClaims(method, claims)
	if typ != "" {
		token.Header["typ"] = typ
	} else {
		delete(token.Header, "typ")
	}
	out, err := token.SignedString(key)
	require.NoError(t, err)
	return out
}

func TestVisitorTokens_RejectsEverythingElse(t *testing.T) {
	now := time.Date(2026, 11, 4, 10, 0, 0, 0, time.UTC)
	tokens := newTokens(&now)
	good, _, err := tokens.Issue(sampleClaims())
	require.NoError(t, err)
	parsed, _, err := jwt.NewParser().ParseUnverified(good, jwt.MapClaims{})
	require.NoError(t, err)
	base := parsed.Claims.(jwt.MapClaims)
	with := func(name string, value any) jwt.MapClaims {
		out := jwt.MapClaims{}
		for k, v := range base {
			out[k] = v
		}
		if value == nil {
			delete(out, name)
		} else {
			out[name] = value
		}
		return out
	}
	hs := []byte(tokenKey)
	cases := map[string]string{
		"empty":         "",
		"garbage":       "a.b.c",
		"wrong key":     signed(t, jwt.SigningMethodHS256, []byte(strings.Repeat("x", 32)), "thomas-visitor+jwt", base),
		"other alg":     signed(t, jwt.SigningMethodHS512, hs, "thomas-visitor+jwt", base),
		"alg none":      signed(t, jwt.SigningMethodNone, jwt.UnsafeAllowNoneSignatureType, "thomas-visitor+jwt", base),
		"wrong typ":     signed(t, jwt.SigningMethodHS256, hs, "JWT", base),
		"missing typ":   signed(t, jwt.SigningMethodHS256, hs, "", base),
		"wrong issuer":  signed(t, jwt.SigningMethodHS256, hs, "thomas-visitor+jwt", with("iss", "other")),
		"no exp":        signed(t, jwt.SigningMethodHS256, hs, "thomas-visitor+jwt", with("exp", nil)),
		"bad wid":       signed(t, jwt.SigningMethodHS256, hs, "thomas-visitor+jwt", with("wid", "nope")),
		"no oid":        signed(t, jwt.SigningMethodHS256, hs, "thomas-visitor+jwt", with("oid", "")),
		"no vid":        signed(t, jwt.SigningMethodHS256, hs, "thomas-visitor+jwt", with("vid", nil)),
		"no sid":        signed(t, jwt.SigningMethodHS256, hs, "thomas-visitor+jwt", with("sid", nil)),
		"nil sid":       signed(t, jwt.SigningMethodHS256, hs, "thomas-visitor+jwt", with("sid", uuid.Nil.String())),
		"no po":         signed(t, jwt.SigningMethodHS256, hs, "thomas-visitor+jwt", with("po", nil)),
		"issued ahead":  signed(t, jwt.SigningMethodHS256, hs, "thomas-visitor+jwt", with("iat", now.Add(time.Hour).Unix())),
		"tampered body": good[:strings.LastIndex(good, ".")-2] + "xx" + good[strings.LastIndex(good, "."):],
	}
	for name, token := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := tokens.Verify(token)
			require.ErrorIs(t, err, errors.ErrVisitorTokenInvalid)
		})
	}
}

func TestVisitorTokens_ShortKeyCannotIssue(t *testing.T) {
	now := time.Now()
	good, _, err := newTokens(&now).Issue(sampleClaims())
	require.NoError(t, err)
	parsed, _, err := jwt.NewParser().ParseUnverified(good, jwt.MapClaims{})
	require.NoError(t, err)
	cfg := tokenConfig()
	cfg.TokenKey = "short"
	tokens := NewVisitorTokens(cfg, func() time.Time { return now }, func() string { return "j" })
	_, _, err = tokens.Issue(sampleClaims())
	require.Error(t, err)
	// A correctly signed, otherwise valid token must still be refused when the verifier's key is too short.
	weak := signed(t, jwt.SigningMethodHS256, []byte(cfg.TokenKey), VisitorTokenType, parsed.Claims.(jwt.MapClaims))
	_, err = tokens.Verify(weak)
	require.ErrorIs(t, err, errors.ErrVisitorTokenInvalid)
}
