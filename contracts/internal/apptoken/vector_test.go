package apptoken

import (
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

const vectorPath = "../../app-token.json"

func TestRender_MatchesCommittedVector(t *testing.T) {
	rendered, err := Render()
	require.NoError(t, err)
	committed, err := os.ReadFile(vectorPath)
	require.NoError(t, err, "run task gen to create app-token.json")
	require.Equal(t, string(committed), string(rendered), "app-token.json is stale: run task gen")
}

func TestBuild_ValidTokensVerifyWithTrustedKey(t *testing.T) {
	vector, err := Build()
	require.NoError(t, err)
	require.Len(t, vector.Keys, 1)
	publicKey, err := base64.StdEncoding.DecodeString(vector.Keys[0].PublicKey)
	require.NoError(t, err)
	for _, valid := range append(append([]ValidCase{}, vector.Valid...), vector.CustomApp...) {
		parts := strings.Split(valid.Token, ".")
		require.Len(t, parts, 3, valid.Name)
		signature, err := base64.RawURLEncoding.DecodeString(parts[2])
		require.NoError(t, err, valid.Name)
		require.True(t, ed25519.Verify(publicKey, []byte(parts[0]+"."+parts[1]), signature), valid.Name)
	}
}

func TestBuild_EveryInvalidCaseNamesOneReason(t *testing.T) {
	vector, err := Build()
	require.NoError(t, err)
	reasons := map[string]bool{}
	for _, invalid := range vector.Invalid {
		require.NotEmpty(t, invalid.Reason, invalid.Name)
		reasons[invalid.Reason] = true
	}
	for _, reason := range []string{
		ReasonMalformed, ReasonWrongAlgorithm, ReasonWrongType, ReasonUnknownKid, ReasonBadSignature,
		ReasonWrongIssuer, ReasonWrongAudience, ReasonMissingClaim, ReasonInvalidClaim, ReasonExpired,
		ReasonNotYetValid, ReasonLifetimeTooLong,
	} {
		require.True(t, reasons[reason], "no invalid case for %s", reason)
	}
}

func payloadJSON(t *testing.T, token string) string {
	t.Helper()
	raw, err := base64.RawURLEncoding.DecodeString(strings.Split(token, ".")[1])
	require.NoError(t, err)
	return string(raw)
}

// ragx's verifier test runs every valid[] entry with aud=ragx; a Custom App token there would fail it.
func TestBuild_ValidEntriesAreRagxTokensAndCustomAppEntriesAreNot(t *testing.T) {
	vector, err := Build()
	require.NoError(t, err)
	names := make([]string, 0, len(vector.Valid))
	for _, valid := range vector.Valid {
		names = append(names, valid.Name)
		require.Equal(t, Audience, valid.Claims.Aud, valid.Name)
	}
	require.Equal(t, []string{"provision", "kb read", "tool call carries kb", "expired inside leeway", "ragx tool call with channel"}, names)
	withChannel := vector.Valid[len(vector.Valid)-1]
	require.Equal(t, ChannelApp, withChannel.Claims.Ch)
	require.Equal(t, AgentID, withChannel.Claims.Aid)
	require.Equal(t, KnowledgeBaseID, withChannel.Claims.Kb)

	require.Len(t, vector.CustomApp, 3)
	for _, custom := range vector.CustomApp {
		require.Equal(t, CustomAppAudience, custom.Claims.Aud, custom.Name)
		require.Equal(t, ScopeCustomTool, custom.Claims.Scp, custom.Name)
		require.Empty(t, custom.Claims.Kb, custom.Name)
	}
	widget := vector.CustomApp[1]
	require.Equal(t, "widget call", widget.Name)
	require.Equal(t, ChannelWidget, widget.Claims.Ch)
	require.Equal(t, VisitorID, widget.Claims.Vid)
	require.Empty(t, vector.CustomApp[0].Claims.Vid)
	mcp := vector.CustomApp[2]
	require.Equal(t, "mcp call", mcp.Name)
	require.Equal(t, ChannelMCP, mcp.Claims.Ch)
	require.Equal(t, MCPKeyID, mcp.Claims.Vid)
}

func TestBuild_CustomAppInvalidCasesNeedTheirIdentityClaim(t *testing.T) {
	vector, err := Build()
	require.NoError(t, err)
	require.Len(t, vector.CustomAppInvalid, 2)
	for _, invalid := range vector.CustomAppInvalid {
		require.Equal(t, ReasonMissingClaim, invalid.Reason, invalid.Name)
		require.NotContains(t, payloadJSON(t, invalid.Token), `"vid"`, invalid.Name)
	}
	require.Contains(t, payloadJSON(t, vector.CustomAppInvalid[0].Token), `"ch":"mcp"`)
}

// The payload field order is part of the contract: iss, aud, oid, kb, ch, aid, vid, scp, rid, jti, iat, exp.
func TestBuild_CustomAppPayloadKeepsTheContractFieldOrder(t *testing.T) {
	vector, err := Build()
	require.NoError(t, err)
	require.Equal(t,
		`{"iss":"thomas-core","aud":"`+CustomAppAudience+`","oid":"org-alpha","ch":"widget","aid":"`+AgentID+`",`+
			`"vid":"vis_7Kq2","scp":"tool:echo_time","rid":"`+RequestID+`","jti":"jti-0001","iat":1790999995,"exp":1791000055}`,
		payloadJSON(t, vector.CustomApp[1].Token))
}

// Appending entries must not change a single byte of the entries ragx already tests against.
func TestBuild_ExistingValidTokensKeepTheirBytes(t *testing.T) {
	vector, err := Build()
	require.NoError(t, err)
	plain := vector.Valid[:4]
	for _, valid := range plain {
		var fields map[string]json.RawMessage
		require.NoError(t, json.Unmarshal([]byte(payloadJSON(t, valid.Token)), &fields), valid.Name)
		for _, absent := range []string{"ch", "aid", "vid"} {
			require.NotContains(t, fields, absent, valid.Name)
		}
	}
}
