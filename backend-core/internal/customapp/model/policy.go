package model

// Policy is the operator's per-tool switch (spec §6.2).
type Policy string

const (
	PolicyAuto Policy = "auto"
	PolicyAsk  Policy = "ask"
	PolicyOff  Policy = "off"
)

// DefaultPolicy trusts only the author's readOnly claim for auto; anything that may change data asks first (OD-2).
func DefaultPolicy(def ToolDef) Policy {
	if def.ReadOnly {
		return PolicyAuto
	}
	return PolicyAsk
}
