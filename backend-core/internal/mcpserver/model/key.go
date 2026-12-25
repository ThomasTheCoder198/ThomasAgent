// Package model holds the MCP key: the bearer credential an outside app uses to call one Agent's MCP endpoint.
package model

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"math/big"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/base62"
)

const (
	// SecretPrefix and SecretRandomLength give the secret format `mcp_` + 32 base62 characters (190 bits).
	SecretPrefix       = "mcp_"
	SecretRandomLength = 32
	SecretLength       = len(SecretPrefix) + SecretRandomLength
	// PrefixLength is how much of the secret is stored and shown so operators can tell keys apart.
	PrefixLength = 8

	// Bounds match the CHECK constraints of agent_mcp_keys (migration 20261116000001).
	RatePerMinuteMin = 1
	RatePerMinuteMax = 600
	// USD precision matches numeric(12,4): four decimals, eight integer digits.
	usdDecimalPlaces = 4
	usdMax           = 99_999_999.9999

	// JSON field names, used in field errors and in the audit list of changed fields (never their values).
	FieldName          = "name"
	FieldRatePerMinute = "ratePerMinute"
	FieldDailyCapUSD   = "dailyCapUsd"
	FieldExpiresAt     = "expiresAt"
)

// KeyStatus is derived from the revocation and expiry times; it is never stored.
type KeyStatus string

const (
	KeyActive  KeyStatus = "active"
	KeyExpired KeyStatus = "expired"
	KeyRevoked KeyStatus = "revoked"
)

// Key is one MCP key of an Agent. The secret and its hash are not part of it: the secret exists only in the response
// that created it, and the hash only in the table.
type Key struct {
	ID, AgentID   uuid.UUID
	TenantID      string
	Name          string
	Prefix        string
	RatePerMinute *int
	DailyCapUSD   *float64
	ExpiresAt     *time.Time
	RevokedAt     *time.Time
	LastUsedAt    *time.Time
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

// Status is revoked before expired: a revoked key stays revoked after its expiry passes.
func (k Key) Status(now time.Time) KeyStatus {
	switch {
	case k.RevokedAt != nil:
		return KeyRevoked
	case k.ExpiresAt != nil && !k.ExpiresAt.After(now):
		return KeyExpired
	default:
		return KeyActive
	}
}

// KeyUsage is what a key used since a point in time: runs it started and the cost of their LLM calls.
type KeyUsage struct {
	Calls    int
	SpendUSD float64
}

// KeyView is a key as the operator API reads it: the stored settings plus what is derived from them.
type KeyView struct {
	Key           Key
	Status        KeyStatus
	CallsToday    int
	SpendTodayUSD float64
}

// NewSecret draws a secret from random (crypto/rand in production) and returns it with its stored prefix.
func NewSecret(random io.Reader) (secret, prefix string, err error) {
	suffix, err := base62.Random(random, SecretRandomLength)
	if err != nil {
		return "", "", fmt.Errorf("read random bytes for an MCP key: %w", err)
	}
	secret = SecretPrefix + suffix
	return secret, secret[:PrefixLength], nil
}

// HashSecret is the SHA-256 the table stores. The secret carries enough entropy that a plain hash resists guessing,
// and a plain hash lets authentication find the key by one indexed lookup.
func HashSecret(secret string) []byte {
	sum := sha256.Sum256([]byte(secret))
	return sum[:]
}

// IsSecretFormat reports whether s has the secret format; it does not say a key owns it.
func IsSecretFormat(s string) bool {
	random, ok := strings.CutPrefix(s, SecretPrefix)
	return ok && len(random) == SecretRandomLength && base62.Is(random)
}

// KeyInput is the operator's settings for a new key; nil limits mean the platform default (rate) or none (cap, expiry).
type KeyInput struct {
	Name          string
	RatePerMinute *int
	DailyCapUSD   *float64
	ExpiresAt     *time.Time
}

// Optional is a JSON field that tells "absent" (keep) from "null" (clear) from a value (set).
type Optional[T any] struct {
	Present bool
	Value   *T
}

// UnmarshalJSON runs only when the field is in the body; null leaves Value nil.
func (o *Optional[T]) UnmarshalJSON(data []byte) error {
	o.Present = true
	return json.Unmarshal(data, &o.Value)
}

// KeyPatch is a partial update; a nil Name keeps the name.
type KeyPatch struct {
	Name          *string
	RatePerMinute Optional[int]
	DailyCapUSD   Optional[float64]
	ExpiresAt     Optional[time.Time]
}

// NormalizeInput trims and validates in, in place. Every error names a field and never echoes a submitted value.
func NormalizeInput(in *KeyInput, now time.Time, maxNameRunes int) error {
	name, err := normalizeName(in.Name, maxNameRunes)
	if err != nil {
		return err
	}
	in.Name = name
	if err := checkRate(in.RatePerMinute); err != nil {
		return err
	}
	if in.DailyCapUSD, err = normalizeCap(in.DailyCapUSD); err != nil {
		return err
	}
	return checkExpiry(in.ExpiresAt, now)
}

// ApplyPatch returns the key with the patch applied and validated; fields the patch does not carry are kept, and
// only a carried expiry is checked against now (an old key keeps its past expiry while it is renamed).
func (k Key) ApplyPatch(p KeyPatch, now time.Time, maxNameRunes int) (Key, error) {
	if p.Name != nil {
		name, err := normalizeName(*p.Name, maxNameRunes)
		if err != nil {
			return Key{}, err
		}
		k.Name = name
	}
	if p.RatePerMinute.Present {
		if err := checkRate(p.RatePerMinute.Value); err != nil {
			return Key{}, err
		}
		k.RatePerMinute = p.RatePerMinute.Value
	}
	if p.DailyCapUSD.Present {
		capUSD, err := normalizeCap(p.DailyCapUSD.Value)
		if err != nil {
			return Key{}, err
		}
		k.DailyCapUSD = capUSD
	}
	if p.ExpiresAt.Present {
		if err := checkExpiry(p.ExpiresAt.Value, now); err != nil {
			return Key{}, err
		}
		k.ExpiresAt = p.ExpiresAt.Value
	}
	return k, nil
}

func normalizeName(raw string, maxRunes int) (string, error) {
	name := strings.TrimSpace(raw)
	switch {
	case name == "":
		return "", errors.FieldError(FieldName, errors.FieldCodeRequired)
	case utf8.RuneCountInString(name) > maxRunes:
		return "", errors.FieldError(FieldName, errors.FieldCodeInvalid)
	}
	return name, nil
}

func checkRate(rate *int) error {
	if rate != nil && (*rate < RatePerMinuteMin || *rate > RatePerMinuteMax) {
		return errors.FieldError(FieldRatePerMinute, errors.FieldCodeInvalid)
	}
	return nil
}

func checkExpiry(expiresAt *time.Time, now time.Time) error {
	if expiresAt != nil && !expiresAt.After(now) {
		return errors.FieldError(FieldExpiresAt, errors.FieldCodeInvalid)
	}
	return nil
}

// normalizeCap rounds a cap to the numeric(12,4) scale and refuses what rounds to zero, which the table's CHECK
// (> 0) would also refuse.
func normalizeCap(value *float64) (*float64, error) {
	if value == nil {
		return nil, nil
	}
	if math.IsNaN(*value) || math.IsInf(*value, 0) || *value <= 0 || *value > usdMax {
		return nil, errors.FieldError(FieldDailyCapUSD, errors.FieldCodeInvalid)
	}
	// Round the decimal representation, like PostgreSQL numeric, rather than multiplying a binary float:
	// 0.00015 * 10000 falls below 1.5 and would silently lower the operator's cap.
	decimal, _ := new(big.Rat).SetString(strconv.FormatFloat(*value, 'f', -1, 64))
	rounded, err := strconv.ParseFloat(decimal.FloatString(usdDecimalPlaces), 64)
	if err != nil {
		return nil, errors.ErrInternalError.WithCause(err)
	}
	if rounded <= 0 {
		return nil, errors.FieldError(FieldDailyCapUSD, errors.FieldCodeInvalid)
	}
	return &rounded, nil
}

// ChangedFields names the settings that differ, sorted; the audit row carries names only, never a value.
func ChangedFields(before, after Key) []string {
	changed := []string{}
	for _, c := range []struct {
		name string
		same bool
	}{
		{FieldName, before.Name == after.Name},
		{FieldRatePerMinute, equalPointers(before.RatePerMinute, after.RatePerMinute)},
		{FieldDailyCapUSD, equalPointers(before.DailyCapUSD, after.DailyCapUSD)},
		{FieldExpiresAt, equalTimes(before.ExpiresAt, after.ExpiresAt)},
	} {
		if !c.same {
			changed = append(changed, c.name)
		}
	}
	slices.Sort(changed)
	return changed
}

func equalPointers[T comparable](a, b *T) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

func equalTimes(a, b *time.Time) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a.Equal(*b)
}

// LogFieldKeyID is the log field that names the key of a call.
const LogFieldKeyID = "mcp_key_id"
