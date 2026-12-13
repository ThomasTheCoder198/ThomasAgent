package permission

import (
	"sort"
	"strings"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
)

const (
	// permissionsField names the request field in a VALIDATION_FAILED answer.
	permissionsField = "permissions"
	// codeSeparator joins group and action in a code ("agents.read").
	codeSeparator = "."
)

// The actions of the catalog. Read is implied by every other action of the same group.
const (
	ActionRead   = "read"
	ActionCreate = "create"
	ActionUpdate = "update"
	ActionDelete = "delete"
)

// Set is a normalized collection of permission codes.
type Set map[Code]struct{}

var known = func() map[Code]struct{} {
	codes := make(map[Code]struct{}, len(All))
	for _, code := range All {
		codes[code] = struct{}{}
	}
	return codes
}()

// Compose is the code of an action in a group ("agents", "read" -> "agents.read"); it is not checked against the catalog.
func Compose(group, action string) Code { return Code(group + codeSeparator + action) }

// GroupOf returns the group part of a code ("agents.read" -> "agents").
func GroupOf(code Code) string {
	group, _, _ := strings.Cut(string(code), codeSeparator)
	return group
}

// ActionOf returns the action part of a code ("agents.read" -> "read").
func ActionOf(code Code) string {
	_, action, _ := strings.Cut(string(code), codeSeparator)
	return action
}

// Normalize validates codes and returns the closure: every non-read action brings the group's read (when the
// group has one) and the Requires of each code, transitively. Unknown codes are refused, so a stored set is
// always complete and a client cannot invent permissions.
func Normalize(codes []string) (Set, error) {
	set := make(Set, len(codes))
	queue := make([]Code, 0, len(codes))
	for _, raw := range codes {
		code := Code(raw)
		if _, ok := known[code]; !ok {
			return nil, errors.FieldError(permissionsField, errors.FieldCodeInvalid)
		}
		queue = append(queue, code)
	}
	for len(queue) > 0 {
		code := queue[len(queue)-1]
		queue = queue[:len(queue)-1]
		if _, seen := set[code]; seen {
			continue
		}
		set[code] = struct{}{}
		queue = append(queue, Requires[code]...)
		if ActionOf(code) != ActionRead {
			if read := Compose(GroupOf(code), ActionRead); isKnown(read) {
				queue = append(queue, read)
			}
		}
	}
	return set, nil
}

func isKnown(code Code) bool {
	_, ok := known[code]
	return ok
}

// Has reports whether the set holds code.
func (s Set) Has(code Code) bool {
	_, ok := s[code]
	return ok
}

// Covers reports whether s holds every code of other (the delegation rule: grant only what you have).
func (s Set) Covers(other Set) bool {
	for code := range other {
		if !s.Has(code) {
			return false
		}
	}
	return true
}

// Strings returns the codes sorted, the form stored in org_members.permissions.
func (s Set) Strings() []string {
	out := make([]string, 0, len(s))
	for code := range s {
		out = append(out, string(code))
	}
	sort.Strings(out)
	return out
}
