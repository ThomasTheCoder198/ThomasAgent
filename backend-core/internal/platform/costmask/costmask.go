// Package costmask removes money from what a member without usage.read receives (RBAC D12). The server omits the
// field; the UI never has to hide it.
package costmask

import (
	"bytes"
	"encoding/json"
)

const (
	partTypeKey   = "type"
	partDataKey   = "data"
	partTypeUsage = "data-usage"
	costKey       = "costUsd"
	// usageMarker is the cheap pre-check: a payload that never names the part is returned untouched.
	usageMarker = partTypeUsage
	emptyParts  = "[]"
)

// Cost is a priced amount in a response. Hidden drops the key (with `omitzero`); otherwise it marshals as the amount,
// or null when nothing was priced, which is not the same as free. A nil USD with Hidden false keeps the existing wire
// shape for the admin.
type Cost struct {
	USD    *float64
	Hidden bool
}

// Mask returns the cost for a caller that may see money when seeMoney is true, and a hidden one otherwise.
func Mask(usd *float64, seeMoney bool) Cost { return Cost{USD: usd, Hidden: !seeMoney} }

// Amount is Mask for a measured amount that is never unknown (a daily spend sum): a visible one marshals as the number,
// exactly as the plain float64 did.
func Amount(usd float64, seeMoney bool) Cost { return Mask(&usd, seeMoney) }

// IsZero makes `json:",omitzero"` drop a hidden cost.
func (c Cost) IsZero() bool { return c.Hidden }

// MarshalJSON writes the amount, or null.
func (c Cost) MarshalJSON() ([]byte, error) { return json.Marshal(c.USD) }

// UnmarshalJSON reads the amount, so a client or test can decode the same shape.
func (c *Cost) UnmarshalJSON(raw []byte) error {
	c.Hidden = false
	return json.Unmarshal(raw, &c.USD)
}

// StripUsagePart removes costUsd from a data-usage part and reports whether it changed anything.
func StripUsagePart(part map[string]any) bool {
	if part[partTypeKey] != partTypeUsage {
		return false
	}
	data, ok := part[partDataKey].(map[string]any)
	if !ok {
		return false
	}
	if _, has := data[costKey]; !has {
		return false
	}
	delete(data, costKey)
	return true
}

// StripFrame is a chat.FrameFilter: it removes costUsd from an encoded data-usage chunk and passes every other chunk
// through byte for byte. A chunk that names the usage part but cannot be read back is dropped, never sent with a price.
func StripFrame(frame []byte) ([]byte, bool) {
	if !bytes.Contains(frame, []byte(usageMarker)) {
		return frame, true
	}
	var part map[string]any
	if err := json.Unmarshal(frame, &part); err != nil {
		return nil, false
	}
	if !StripUsagePart(part) {
		return frame, true
	}
	out, err := json.Marshal(part)
	return out, err == nil
}

// StripParts removes costUsd from the data-usage parts of a stored message. Parts with no usage part come back
// untouched; parts that cannot be read are replaced by an empty list rather than shown with a price.
func StripParts(parts json.RawMessage) json.RawMessage {
	if !bytes.Contains(parts, []byte(usageMarker)) {
		return parts
	}
	var list []map[string]any
	if err := json.Unmarshal(parts, &list); err != nil {
		return json.RawMessage(emptyParts)
	}
	changed := false
	for _, part := range list {
		changed = StripUsagePart(part) || changed
	}
	if !changed {
		return parts
	}
	out, err := json.Marshal(list)
	if err != nil {
		return json.RawMessage(emptyParts)
	}
	return out
}
