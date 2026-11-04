package pagination

import (
	"slices"
	"strings"
)

func comparePosition(a, b Position) int {
	if compared := strings.Compare(a.Key, b.Key); compared != 0 {
		return compared
	}
	return strings.Compare(a.ID, b.ID)
}

// FromSlice pages collections already materialized by manifest/aggregate readers without changing their internal APIs.
func FromSlice[T any](items []T, params Params, positionOf func(T) Position) (Page[T], error) {
	var after *Position
	if params.Cursor != "" {
		position, err := Decode(params.Cursor)
		if err != nil {
			return Page[T]{}, err
		}
		after = &position
	}
	ordered := slices.Clone(items)
	slices.SortFunc(ordered, func(a, b T) int { return comparePosition(positionOf(a), positionOf(b)) })
	start := 0
	if after != nil {
		for start < len(ordered) && comparePosition(positionOf(ordered[start]), *after) <= 0 {
			start++
		}
	}
	rows := ordered[start:min(start+params.Fetch(), len(ordered))]
	return Trim(rows, params, func(item T) string { position := positionOf(item); return Encode(position.Key, position.ID) }), nil
}
