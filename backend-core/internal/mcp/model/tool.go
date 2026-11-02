package model

import (
	"slices"
	"time"

	appmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/customapp/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/mcpx"
)

// DefaultPolicy is the policy a newly discovered tool starts with (R5): only a server's own read-only claim earns
// `auto`, and a destructive hint always wins over it. Everything else asks (M3a OD-2: no trust without a claim).
func DefaultPolicy(a *mcpx.ToolAnnotations) appmodel.Policy {
	if a == nil || a.ReadOnlyHint == nil || !*a.ReadOnlyHint {
		return appmodel.PolicyAsk
	}
	if a.DestructiveHint != nil && *a.DestructiveHint {
		return appmodel.PolicyAsk
	}
	return appmodel.PolicyAuto
}

// ModelToolNames maps every original tool name of one server to the name the model sees (R3). Names are taken in byte
// order, so the same set of tools always gets the same names, whatever order a server lists them in: a collision
// after sanitizing hands the hash suffix to the later name only.
func ModelToolNames(slug string, names []string) map[string]string {
	sorted := slices.Clone(names)
	slices.Sort(sorted)
	sorted = slices.Compact(sorted)
	taken := make(map[string]bool, len(sorted))
	out := make(map[string]string, len(sorted))
	for _, name := range sorted {
		modelName := ModelToolName(slug, name, taken)
		taken[modelName] = true
		out[name] = modelName
	}
	return out
}

// StatusForError turns a failed probe into the health status and catalog code stored on the server (R8): a server that
// cannot be reached or refuses the credentials say so, anything else is a plain error.
func StatusForError(err error) (Status, string) {
	code := string(errors.CodeOf(err))
	return StatusForCode(code), code
}

// StatusForCode is StatusForError for a caller that only kept the catalog code (a run remembers a dropped server by it).
func StatusForCode(code string) Status {
	switch errors.Code(code) {
	case errors.CodeMCPAuthRequired:
		return StatusAuthRequired
	case errors.CodeMCPUnavailable:
		return StatusUnreachable
	default:
		return StatusError
	}
}

// TestResult is the outcome of the connect-and-list probe; a failure is a normal answer, not an HTTP error, so the UI
// can show why.
type TestResult struct {
	OK        bool
	ToolCount int
	ErrorCode string
}

// ServerDetail is a server with the tools stored for it.
type ServerDetail struct {
	Server
	Tools []appmodel.ToolView
}

// StatusUpdate is what a probe records on the server row.
type StatusUpdate struct {
	Status        Status
	LastErrorCode string
	CheckedAt     time.Time
}
