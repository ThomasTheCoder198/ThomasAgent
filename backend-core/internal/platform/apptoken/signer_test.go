package apptoken

import (
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/config"
)

const vectorPath = "../../../../contracts/app-token.json"

func TestToolScope(t *testing.T) {
	require.Equal(t, Scope("tool:kb_search"), ToolScope("kb_search"))
}

type vectorCase struct {
	Name   string         `json:"name"`
	Token  string         `json:"token"`
	Claims map[string]any `json:"claims"`
}

type vectorFile struct {
	Issuer   string `json:"issuer"`
	Audience string `json:"audience"`
	Keys     []struct {
		Kid            string `json:"kid"`
		PublicKey      string `json:"publicKey"`
		PrivateKeySeed string `json:"privateKeySeed"`
	} `json:"keys"`
	Valid      []vectorCase `json:"valid"`
	CustomApp  []vectorCase `json:"customApp"`
	Attachment []vectorCase `json:"attachment"`
}

func loadVector(t *testing.T) vectorFile {
	t.Helper()
	raw, err := os.ReadFile(vectorPath)
	require.NoError(t, err)
	var v vectorFile
	require.NoError(t, json.Unmarshal(raw, &v))
	return v
}

func decodeSegment(t *testing.T, segment string) map[string]any {
	t.Helper()
	raw, err := base64.RawURLEncoding.DecodeString(segment)
	require.NoError(t, err)
	var out map[string]any
	require.NoError(t, json.Unmarshal(raw, &out))
	return out
}

func claimString(claims map[string]any, key string) string {
	value, _ := claims[key].(string)
	return value
}

const testRequestID = "req_3f2b8c1e-9d4a-4b7e-8f21-0c6d5e4a3b21"

// newTestSigner signs with the vector's key and clock; its configured audience is ragx's.
func newTestSigner(t *testing.T) *Signer {
	t.Helper()
	vector := loadVector(t)
	seed, err := base64.StdEncoding.DecodeString(vector.Keys[0].PrivateKeySeed)
	require.NoError(t, err)
	cfg := config.AppConfig{
		SigningKeyID: vector.Keys[0].Kid, TokenIssuer: "thomas-core", TokenAudience: "ragx", TokenTTL: 60 * time.Second,
	}
	return NewAppTokenSigner(ed25519.NewKeyFromSeed(seed), cfg,
		func() time.Time { return time.Unix(1791000000, 0) }, func() string { return "jti-0001" })
}

// decodePayload returns the payload's raw JSON, so the field order is visible (a map would lose it).
func decodePayload(t *testing.T, token string) []byte {
	t.Helper()
	raw, err := base64.RawURLEncoding.DecodeString(strings.Split(token, ".")[1])
	require.NoError(t, err)
	return raw
}

// The vector's header is alg,typ,kid; golang-jwt writes header keys sorted, so headers are compared as JSON objects.
// The payload follows the vector's field order exactly and must match byte for byte.
func TestSign_MatchesTheSharedVector(t *testing.T) {
	vector := loadVector(t)
	seed, err := base64.StdEncoding.DecodeString(vector.Keys[0].PrivateKeySeed)
	require.NoError(t, err)
	publicKey, err := base64.StdEncoding.DecodeString(vector.Keys[0].PublicKey)
	require.NoError(t, err)
	cases := append(append(append([]vectorCase{}, vector.Valid...), vector.CustomApp...), vector.Attachment...)
	require.NotEmpty(t, vector.CustomApp, "the vector must carry the customApp entries")
	require.NotEmpty(t, vector.Attachment, "the vector must carry the attachment entries")
	for _, valid := range cases {
		t.Run(valid.Name, func(t *testing.T) {
			iat := int64(valid.Claims["iat"].(float64))
			exp := int64(valid.Claims["exp"].(float64))
			// An audience in the claims is the caller's (a Custom App's); the configured one is ragx's.
			cfg := config.AppConfig{
				SigningKeyID: vector.Keys[0].Kid, TokenIssuer: vector.Issuer, TokenAudience: vector.Audience,
				TokenTTL: time.Duration(exp-iat) * time.Second,
			}
			signer := NewAppTokenSigner(ed25519.NewKeyFromSeed(seed), cfg,
				func() time.Time { return time.Unix(iat, 0) }, func() string { return claimString(valid.Claims, "jti") })
			token, err := signer.Sign(Claims{
				OrgID: claimString(valid.Claims, "oid"), KnowledgeBaseID: claimString(valid.Claims, "kb"),
				Scope: Scope(claimString(valid.Claims, "scp")), RequestID: claimString(valid.Claims, "rid"),
				Audience: customAudience(valid.Claims, vector.Audience), Channel: claimString(valid.Claims, "ch"),
				AgentID: claimString(valid.Claims, "aid"), VisitorID: claimString(valid.Claims, "vid"),
				ConversationID: claimString(valid.Claims, "cv"),
			})
			require.NoError(t, err)
			got, want := strings.Split(token, "."), strings.Split(valid.Token, ".")
			require.Len(t, got, 3)
			require.Equal(t, decodeSegment(t, want[0]), decodeSegment(t, got[0]))
			require.Equal(t, want[1], got[1], "payload bytes must match the vector")
			signature, err := base64.RawURLEncoding.DecodeString(got[2])
			require.NoError(t, err)
			require.True(t, ed25519.Verify(publicKey, []byte(got[0]+"."+got[1]), signature))
		})
	}
}

func TestSign_RejectsMissingOrgScopeOrRequestID(t *testing.T) {
	_, key, err := ed25519.GenerateKey(nil)
	require.NoError(t, err)
	signer := NewAppTokenSigner(key, config.AppConfig{SigningKeyID: "k", TokenIssuer: "i", TokenAudience: "a", TokenTTL: time.Minute},
		time.Now, func() string { return "jti" })
	valid := Claims{OrgID: "org-1", Scope: ScopeKBRead, RequestID: "req_3f2b8c1e-9d4a-4b7e-8f21-0c6d5e4a3b21"}
	for name, claims := range map[string]Claims{
		"no org":         {Scope: valid.Scope, RequestID: valid.RequestID},
		"platform org":   {OrgID: "default", Scope: valid.Scope, RequestID: valid.RequestID},
		"no scope":       {OrgID: valid.OrgID, RequestID: valid.RequestID},
		"no request id":  {OrgID: valid.OrgID, Scope: valid.Scope},
		"bad request id": {OrgID: valid.OrgID, Scope: valid.Scope, RequestID: "forged\nid"},
	} {
		_, err := signer.Sign(claims)
		require.ErrorIs(t, err, errors.ErrAppTokenClaimsInvalid, name)
	}
	_, err = signer.Sign(valid)
	require.NoError(t, err)
}

func TestIssue_ReturnsTheTokenAndTheJTIItSigned(t *testing.T) {
	_, key, err := ed25519.GenerateKey(nil)
	require.NoError(t, err)
	signer := NewAppTokenSigner(key, config.AppConfig{SigningKeyID: "k", TokenIssuer: "i", TokenAudience: "a", TokenTTL: time.Minute},
		time.Now, func() string { return "jti-issued" })
	claims := Claims{OrgID: "org-a", Scope: ScopeKBRead, RequestID: "req_3f2b8c1e-9d4a-4b7e-8f21-0c6d5e4a3b21"}
	issued, err := signer.Issue(claims)
	require.NoError(t, err)
	require.Equal(t, "jti-issued", issued.ID)
	require.Equal(t, "jti-issued", claimString(decodeSegment(t, strings.Split(issued.Token, ".")[1]), "jti"))
	token, err := signer.Sign(claims)
	require.NoError(t, err)
	require.Len(t, strings.Split(token, "."), 3)
}

// customAudience is empty for ragx tokens (the signer then uses its configured audience) and the App's id otherwise.
func customAudience(claims map[string]any, ragxAudience string) string {
	if aud := claimString(claims, "aud"); aud != ragxAudience {
		return aud
	}
	return ""
}

func TestIssue_CustomAppClaims(t *testing.T) {
	s := newTestSigner(t)
	issued, err := s.Issue(Claims{
		OrgID: "org-alpha", Scope: ToolScope("echo_time"), RequestID: testRequestID,
		Audience: "6f1c2a9e-3b7d-4c1a-9e2f-5d8b7a6c4e3f", Channel: ChannelApp,
		AgentID: "0b8e4d2c-1a3f-4e5d-8c7b-9a6f5e4d3c2b",
	})
	require.NoError(t, err)
	payload := decodePayload(t, issued.Token)
	require.Equal(t,
		`{"iss":"thomas-core","aud":"6f1c2a9e-3b7d-4c1a-9e2f-5d8b7a6c4e3f","oid":"org-alpha","ch":"app",`+
			`"aid":"0b8e4d2c-1a3f-4e5d-8c7b-9a6f5e4d3c2b","scp":"tool:echo_time","rid":"`+testRequestID+`",`+
			`"jti":"jti-0001","iat":1791000000,"exp":1791000060}`, string(payload))
}

func TestIssue_RagxTokenUnchangedWithoutNewClaims(t *testing.T) {
	s := newTestSigner(t)
	issued, err := s.Issue(Claims{OrgID: "org-alpha", Scope: ScopeKBRead, RequestID: testRequestID})
	require.NoError(t, err)
	require.NotContains(t, string(decodePayload(t, issued.Token)), `"ch"`)
	require.Contains(t, string(decodePayload(t, issued.Token)), `"aud":"ragx"`)
}

func TestIssue_ChannelClaimRules(t *testing.T) {
	s := newTestSigner(t)
	base := Claims{OrgID: "org-alpha", Scope: ToolScope("t"), RequestID: testRequestID, Audience: "a"}
	for name, c := range map[string]Claims{
		"widget without vid": withChannel(base, ChannelWidget, ""),
		"mcp without vid":    withChannel(base, ChannelMCP, ""),
		"app with vid":       withChannel(base, ChannelApp, "vis_1"),
		"unknown channel":    withChannel(base, "email", ""),
		"vid without ch":     withChannel(base, "", "vis_1"),
		"aid not a uuid":     func() Claims { c := withChannel(base, ChannelApp, ""); c.AgentID = "agent-1"; return c }(),
	} {
		_, err := s.Issue(c)
		require.ErrorIs(t, err, errors.ErrInternalError, name)
		require.ErrorIs(t, err, errors.ErrAppTokenClaimsInvalid, name)
	}
	ok := withChannel(base, ChannelWidget, "vis_7Kq2")
	_, err := s.Issue(ok)
	require.NoError(t, err)
}

func TestSigner_MCPChannelNeedsVid(t *testing.T) {
	s := newTestSigner(t)
	base := Claims{OrgID: "org-alpha", Scope: ToolScope("t"), RequestID: testRequestID, Audience: "a"}

	_, err := s.Issue(withChannel(base, ChannelMCP, ""))
	require.ErrorIs(t, err, errors.ErrAppTokenClaimsInvalid)

	keyID := "0b6f7a52-6b0e-4d52-9d16-5b0f4d0a6a11"
	issued, err := s.Issue(withChannel(base, ChannelMCP, keyID))
	require.NoError(t, err)
	payload := string(decodePayload(t, issued.Token))
	require.Contains(t, payload, `"ch":"mcp"`)
	require.Contains(t, payload, `"vid":"`+keyID+`"`)
}

func withChannel(c Claims, ch, vid string) Claims { c.Channel, c.VisitorID = ch, vid; return c }

func TestSigner_ConversationClaim(t *testing.T) {
	s := newTestSigner(t)
	const conversationID = "1d48607e-cb02-4ac0-aa3e-9970236671df"
	issued, err := s.Issue(Claims{OrgID: "org-alpha", Scope: ScopeAttachmentRead, RequestID: testRequestID, ConversationID: conversationID})
	require.NoError(t, err)
	payload := string(decodePayload(t, issued.Token))
	require.True(t, strings.HasPrefix(payload, `{"cv":"`+conversationID+`","iss"`), payload)
	require.NotContains(t, payload, `"kb"`)

	plain, err := s.Issue(Claims{OrgID: "org-alpha", Scope: ScopeKBRead, RequestID: testRequestID})
	require.NoError(t, err)
	require.NotContains(t, string(decodePayload(t, plain.Token)), `"cv"`)

	for name, bad := range map[string]string{
		"not a uuid": "not-a-uuid", "upper case": strings.ToUpper(conversationID),
		"braced": "{" + conversationID + "}", "urn": "urn:uuid:" + conversationID,
	} {
		_, err := s.Issue(Claims{OrgID: "org-alpha", Scope: ScopeAttachmentRead, RequestID: testRequestID, ConversationID: bad})
		require.ErrorIs(t, err, errors.ErrAppTokenClaimsInvalid, name)
	}
}
