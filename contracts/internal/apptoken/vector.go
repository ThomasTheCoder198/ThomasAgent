package apptoken

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
)

// Fixed values make the vector byte-for-byte reproducible: Ed25519 signatures are deterministic.
const (
	Algorithm                   = "EdDSA"
	TokenType                   = "thomas-app+jwt"
	Issuer                      = "thomas-core"
	Audience                    = "ragx"
	LeewaySeconds               = 10
	MaxLifetimeSeconds          = 60
	Now                   int64 = 1791000000
	TrustedKeyID                = "test-1"
	UntrustedKeyID              = "test-2"
	seedLabel                   = "thomas-app-token-test-key-"
	OrgID                       = "org-alpha"
	KnowledgeBaseID             = "8f14e45f-ceea-467a-9af2-7a1b2c3d4e5f"
	RequestID                   = "req_3f2b8c1e-9d4a-4b7e-8f21-0c6d5e4a3b21"
	baseJTI                     = "jti-0001"
	issuedBefore          int64 = 5
	expiresAfter          int64 = 55
	futureOffset          int64 = 5
	tooLongExpiry         int64 = 120
	ConversationID              = "1d48607e-cb02-4ac0-aa3e-9970236671df"
	ScopeAttachmentRead         = "attachment:read"
	ScopeAttachmentWrite        = "attachment:write"
	ScopeAttachmentSearch       = "tool:attachment_search"
	ScopeProvision              = "org:provision"
	ScopeRead                   = "kb:read"
	ScopeTool                   = "tool:kb_search"
	ChannelApp                  = "app"
	ChannelWidget               = "widget"
	ChannelMCP                  = "mcp"
	AgentID                     = "0b8e4d2c-1a3f-4e5d-8c7b-9a6f5e4d3c2b"
	CustomAppAudience           = "6f1c2a9e-3b7d-4c1a-9e2f-5d8b7a6c4e3f"
	ScopeCustomTool             = "tool:echo_time"
	VisitorID                   = "vis_7Kq2"
	MCPKeyID                    = "5c0e7a1d-2b4f-4d6a-9e3c-1f8a7b6d5c4e"
	extraInvalidCaseCount       = 2
	jsonIndent                  = "  "
)

const (
	ReasonMalformed       = "malformed"
	ReasonWrongAlgorithm  = "wrong_algorithm"
	ReasonWrongType       = "wrong_type"
	ReasonUnknownKid      = "unknown_kid"
	ReasonBadSignature    = "bad_signature"
	ReasonWrongIssuer     = "wrong_issuer"
	ReasonWrongAudience   = "wrong_audience"
	ReasonMissingClaim    = "missing_claim"
	ReasonInvalidClaim    = "invalid_claim"
	ReasonExpired         = "expired"
	ReasonNotYetValid     = "not_yet_valid"
	ReasonLifetimeTooLong = "lifetime_too_long"
)

type Header struct {
	Alg string `json:"alg"`
	Typ string `json:"typ"`
	Kid string `json:"kid"`
}

type Claims struct {
	Cv  string `json:"cv,omitempty"`
	Iss string `json:"iss,omitempty"`
	Aud string `json:"aud,omitempty"`
	Oid string `json:"oid,omitempty"`
	Kb  string `json:"kb,omitempty"`
	Ch  string `json:"ch,omitempty"`
	Aid string `json:"aid,omitempty"`
	Vid string `json:"vid,omitempty"`
	Scp string `json:"scp,omitempty"`
	Rid string `json:"rid,omitempty"`
	Jti string `json:"jti,omitempty"`
	Iat int64  `json:"iat,omitempty"`
	Exp int64  `json:"exp,omitempty"`
}

type Key struct {
	Kid            string `json:"kid"`
	PublicKey      string `json:"publicKey"`
	PrivateKeySeed string `json:"privateKeySeed"`
}

type ValidCase struct {
	Name   string `json:"name"`
	Token  string `json:"token"`
	Claims Claims `json:"claims"`
}

type InvalidCase struct {
	Name   string `json:"name"`
	Token  string `json:"token"`
	Reason string `json:"reason"`
}

type Vector struct {
	Attachment         []ValidCase   `json:"attachment"`
	AttachmentInvalid  []InvalidCase `json:"attachmentInvalid"`
	Algorithm          string        `json:"algorithm"`
	Type               string        `json:"type"`
	Issuer             string        `json:"issuer"`
	Audience           string        `json:"audience"`
	LeewaySeconds      int           `json:"leewaySeconds"`
	MaxLifetimeSeconds int           `json:"maxLifetimeSeconds"`
	Now                int64         `json:"now"`
	Keys               []Key         `json:"keys"`
	Valid              []ValidCase   `json:"valid"`
	Invalid            []InvalidCase `json:"invalid"`
	// CustomApp holds tokens for Custom Apps (aud = the App's id). ragx never reads this key.
	CustomApp []ValidCase `json:"customApp"`
	// CustomAppInvalid holds Custom App tokens that are signed correctly but carry an invalid channel/identity pair.
	CustomAppInvalid []InvalidCase `json:"customAppInvalid"`
}

type signingKey struct {
	kid     string
	private ed25519.PrivateKey
	seed    []byte
}

func keyFor(kid string) signingKey {
	seed := sha256.Sum256([]byte(seedLabel + kid))
	return signingKey{kid: kid, private: ed25519.NewKeyFromSeed(seed[:]), seed: seed[:]}
}

func segment(value any) (string, error) {
	raw, err := json.Marshal(value)
	if err != nil {
		return "", fmt.Errorf("marshal token segment: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(raw), nil
}

func sign(key signingKey, header Header, claims Claims) (string, error) {
	head, err := segment(header)
	if err != nil {
		return "", err
	}
	body, err := segment(claims)
	if err != nil {
		return "", err
	}
	input := head + "." + body
	return input + "." + base64.RawURLEncoding.EncodeToString(ed25519.Sign(key.private, []byte(input))), nil
}

func header(kid string) Header {
	return Header{Alg: Algorithm, Typ: TokenType, Kid: kid}
}

func baseClaims(scope string) Claims {
	return Claims{
		Iss: Issuer, Aud: Audience, Oid: OrgID, Scp: scope, Rid: RequestID, Jti: baseJTI,
		Iat: Now - issuedBefore, Exp: Now + expiresAfter,
	}
}

type claimEdit func(*Claims)

func edited(scope string, edit claimEdit) Claims {
	claims := baseClaims(scope)
	edit(&claims)
	return claims
}

type validInput struct {
	name   string
	claims Claims
}

func signValid(trusted signingKey, inputs []validInput) ([]ValidCase, error) {
	cases := make([]ValidCase, 0, len(inputs))
	for _, in := range inputs {
		token, err := sign(trusted, header(trusted.kid), in.claims)
		if err != nil {
			return nil, err
		}
		cases = append(cases, ValidCase{Name: in.name, Token: token, Claims: in.claims})
	}
	return cases, nil
}

// validCases is read by ragx's verifier test with aud=ragx: every entry must verify there. The last entry carries the
// Custom App claims (ch, aid) to prove ragx ignores claims it does not read.
func validCases(trusted signingKey) ([]ValidCase, error) {
	return signValid(trusted, []validInput{
		{"provision", baseClaims(ScopeProvision)},
		{"kb read", baseClaims(ScopeRead)},
		{"tool call carries kb", edited(ScopeTool, func(c *Claims) { c.Kb = KnowledgeBaseID })},
		{"expired inside leeway", edited(ScopeRead, func(c *Claims) { c.Exp = Now - LeewaySeconds + 1; c.Iat = c.Exp - MaxLifetimeSeconds })},
		{"ragx tool call with channel", edited(ScopeTool, func(c *Claims) { c.Kb = KnowledgeBaseID; c.Ch = ChannelApp; c.Aid = AgentID })},
	})
}

func customAppCases(trusted signingKey) ([]ValidCase, error) {
	call := func(c *Claims) { c.Aud = CustomAppAudience; c.Ch = ChannelApp; c.Aid = AgentID }
	return signValid(trusted, []validInput{
		{"custom app call", edited(ScopeCustomTool, call)},
		{"widget call", edited(ScopeCustomTool, func(c *Claims) { call(c); c.Ch = ChannelWidget; c.Vid = VisitorID })},
		{"mcp call", edited(ScopeCustomTool, func(c *Claims) { call(c); c.Ch = ChannelMCP; c.Vid = MCPKeyID })},
	})
}

// customAppInvalidCases carries tokens a Custom App must reject: the channel needs its identity claim (vid).
func customAppInvalidCases(trusted signingKey) ([]InvalidCase, error) {
	call := func(c *Claims) { c.Aud = CustomAppAudience; c.Aid = AgentID }
	inputs := []struct {
		name   string
		claims Claims
	}{
		{"mcp call without key id", edited(ScopeCustomTool, func(c *Claims) { call(c); c.Ch = ChannelMCP })},
		{"widget call without visitor id", edited(ScopeCustomTool, func(c *Claims) { call(c); c.Ch = ChannelWidget })},
	}
	cases := make([]InvalidCase, 0, len(inputs))
	for _, in := range inputs {
		token, err := sign(trusted, header(trusted.kid), in.claims)
		if err != nil {
			return nil, err
		}
		cases = append(cases, InvalidCase{Name: in.name, Token: token, Reason: ReasonMissingClaim})
	}
	return cases, nil
}

type invalidInput struct {
	name   string
	key    signingKey
	header Header
	claims Claims
	reason string
}

func invalidInputs(trusted, untrusted signingKey) []invalidInput {
	good := header(trusted.kid)
	return []invalidInput{
		{"expired", trusted, good, edited(ScopeRead, func(c *Claims) { c.Exp = Now - LeewaySeconds - 1; c.Iat = c.Exp - MaxLifetimeSeconds }), ReasonExpired},
		{"issued in the future", trusted, good, edited(ScopeRead, func(c *Claims) { c.Iat = Now + LeewaySeconds + futureOffset; c.Exp = c.Iat + MaxLifetimeSeconds }), ReasonNotYetValid},
		{"lifetime too long", trusted, good, edited(ScopeRead, func(c *Claims) { c.Exp = Now + tooLongExpiry }), ReasonLifetimeTooLong},
		{"unknown kid", untrusted, header(untrusted.kid), baseClaims(ScopeRead), ReasonUnknownKid},
		{"other key under trusted kid", untrusted, good, baseClaims(ScopeRead), ReasonBadSignature},
		{"wrong audience", trusted, good, edited(ScopeRead, func(c *Claims) { c.Aud = "other-app" }), ReasonWrongAudience},
		{"wrong issuer", trusted, good, edited(ScopeRead, func(c *Claims) { c.Iss = "someone-else" }), ReasonWrongIssuer},
		{"wrong type", trusted, Header{Alg: Algorithm, Typ: "JWT", Kid: trusted.kid}, baseClaims(ScopeRead), ReasonWrongType},
		{"missing org", trusted, good, edited(ScopeRead, func(c *Claims) { c.Oid = "" }), ReasonMissingClaim},
		{"missing scope", trusted, good, edited(ScopeRead, func(c *Claims) { c.Scp = "" }), ReasonMissingClaim},
		{"missing jti", trusted, good, edited(ScopeRead, func(c *Claims) { c.Jti = "" }), ReasonMissingClaim},
		{"org id with path characters", trusted, good, edited(ScopeRead, func(c *Claims) { c.Oid = "../org" }), ReasonInvalidClaim},
		{"forged request id", trusted, good, edited(ScopeRead, func(c *Claims) { c.Rid = "forged id" }), ReasonInvalidClaim},
	}
}

func invalidCases(trusted, untrusted signingKey) ([]InvalidCase, error) {
	inputs := invalidInputs(trusted, untrusted)
	cases := make([]InvalidCase, 0, len(inputs)+extraInvalidCaseCount)
	for _, in := range inputs {
		token, err := sign(in.key, in.header, in.claims)
		if err != nil {
			return nil, err
		}
		cases = append(cases, InvalidCase{Name: in.name, Token: token, Reason: in.reason})
	}
	unsigned, err := unsignedToken(trusted.kid)
	if err != nil {
		return nil, err
	}
	cases = append(cases,
		InvalidCase{Name: "alg none", Token: unsigned, Reason: ReasonWrongAlgorithm},
		InvalidCase{Name: "not a jwt", Token: "not-a-token", Reason: ReasonMalformed},
	)
	return cases, nil
}

func unsignedToken(kid string) (string, error) {
	head, err := segment(Header{Alg: "none", Typ: TokenType, Kid: kid})
	if err != nil {
		return "", err
	}
	body, err := segment(baseClaims(ScopeRead))
	if err != nil {
		return "", err
	}
	return head + "." + body + ".", nil
}

func Build() (Vector, error) {
	trusted, untrusted := keyFor(TrustedKeyID), keyFor(UntrustedKeyID)
	valid, err := validCases(trusted)
	if err != nil {
		return Vector{}, err
	}
	invalid, err := invalidCases(trusted, untrusted)
	if err != nil {
		return Vector{}, err
	}
	customApp, err := customAppCases(trusted)
	if err != nil {
		return Vector{}, err
	}
	customAppInvalid, err := customAppInvalidCases(trusted)
	if err != nil {
		return Vector{}, err
	}
	attachment, err := signValid(trusted, []validInput{{"attachment read carries conversation", edited(ScopeAttachmentRead, func(c *Claims) { c.Cv = ConversationID })}})
	if err != nil {
		return Vector{}, err
	}
	attachmentInvalid := make([]InvalidCase, 0, 2)
	for _, in := range []struct {
		name   string
		claims Claims
		reason string
	}{
		{"attachment read with invalid conversation", edited(ScopeAttachmentRead, func(c *Claims) { c.Cv = "not-a-uuid" }), ReasonInvalidClaim},
		{"attachment read without conversation", baseClaims(ScopeAttachmentRead), ReasonMissingClaim},
	} {
		token, err := sign(trusted, header(trusted.kid), in.claims)
		if err != nil {
			return Vector{}, err
		}
		attachmentInvalid = append(attachmentInvalid, InvalidCase{Name: in.name, Token: token, Reason: in.reason})
	}
	public, ok := trusted.private.Public().(ed25519.PublicKey)
	if !ok {
		return Vector{}, fmt.Errorf("unexpected public key type")
	}
	return Vector{
		Algorithm: Algorithm, Type: TokenType, Issuer: Issuer, Audience: Audience,
		LeewaySeconds: LeewaySeconds, MaxLifetimeSeconds: MaxLifetimeSeconds, Now: Now,
		Keys: []Key{{
			Kid: trusted.kid, PublicKey: base64.StdEncoding.EncodeToString(public),
			PrivateKeySeed: base64.StdEncoding.EncodeToString(trusted.seed),
		}},
		Attachment: attachment, AttachmentInvalid: attachmentInvalid,
		Valid: valid, Invalid: invalid, CustomApp: customApp, CustomAppInvalid: customAppInvalid,
	}, nil
}

// Render is the exact file content of contracts/app-token.json (two-space indent, trailing newline).
func Render() ([]byte, error) {
	vector, err := Build()
	if err != nil {
		return nil, err
	}
	var out bytes.Buffer
	encoder := json.NewEncoder(&out)
	encoder.SetEscapeHTML(false)
	encoder.SetIndent("", jsonIndent)
	if err := encoder.Encode(vector); err != nil {
		return nil, fmt.Errorf("encode app-token vector: %w", err)
	}
	return out.Bytes(), nil
}
