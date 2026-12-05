// Package permissiongen turns permissions.json into Go and TypeScript code.
package permissiongen

import (
	"bytes"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
)

const supportedVersion = 1

var keyPattern = regexp.MustCompile(`^[a-z][a-z0-9]*(_[a-z0-9]+)*$`)
var prefixPattern = regexp.MustCompile(`^[a-z][a-z0-9-]*$`)

type Localized struct {
	VI string `json:"vi"`
	EN string `json:"en"`
}

type Action struct {
	Key   string    `json:"key"`
	Label Localized `json:"label"`
}

type Group struct {
	Key         string    `json:"key"`
	Actions     []string  `json:"actions"`
	Label       Localized `json:"label"`
	Description Localized `json:"description"`
}

type Preset struct {
	Key         string    `json:"key"`
	Label       Localized `json:"label"`
	Permissions []string  `json:"permissions"`
}

type ProxyPrefix struct {
	Prefix string `json:"prefix"`
	Group  string `json:"group"`
}

type Catalog struct {
	Schema   string              `json:"$schema"`
	Version  int                 `json:"version"`
	Actions  []Action            `json:"actions"`
	Groups   []Group             `json:"groups"`
	Requires map[string][]string `json:"requires"`
	Presets  []Preset            `json:"presets"`
	AppProxy []ProxyPrefix       `json:"appProxy"`
}

// Codes lists every permission code in catalog order (group order, then the group's action order).
func (c Catalog) Codes() []string {
	var codes []string
	for _, group := range c.Groups {
		for _, action := range group.Actions {
			codes = append(codes, group.Key+"."+action)
		}
	}
	return codes
}

func Parse(raw []byte) (Catalog, error) {
	var catalog Catalog
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&catalog); err != nil {
		return Catalog{}, fmt.Errorf("parse permissions: %w", err)
	}
	if catalog.Version != supportedVersion {
		return Catalog{}, fmt.Errorf("unsupported permissions version %d", catalog.Version)
	}
	actions, err := validateActions(catalog.Actions)
	if err != nil {
		return Catalog{}, err
	}
	if err := validateGroups(catalog.Groups, actions); err != nil {
		return Catalog{}, err
	}
	known := make(map[string]bool)
	for _, code := range catalog.Codes() {
		known[code] = true
	}
	if err := validateRequires(catalog.Requires, known); err != nil {
		return Catalog{}, err
	}
	if err := validatePresets(catalog.Presets, known); err != nil {
		return Catalog{}, err
	}
	if err := validateAppProxy(catalog.AppProxy, catalog.Groups); err != nil {
		return Catalog{}, err
	}
	return catalog, nil
}

func validateActions(actions []Action) (map[string]bool, error) {
	seen := make(map[string]bool, len(actions))
	for _, action := range actions {
		if !keyPattern.MatchString(action.Key) {
			return nil, fmt.Errorf("action %q must be lower snake case", action.Key)
		}
		if seen[action.Key] {
			return nil, fmt.Errorf("duplicate action %s", action.Key)
		}
		if err := requireLocalized("action "+action.Key+" label", action.Label); err != nil {
			return nil, err
		}
		seen[action.Key] = true
	}
	if len(seen) == 0 {
		return nil, fmt.Errorf("actions must not be empty")
	}
	return seen, nil
}

func validateGroups(groups []Group, actions map[string]bool) error {
	seen := make(map[string]bool, len(groups))
	for _, group := range groups {
		if !keyPattern.MatchString(group.Key) {
			return fmt.Errorf("group %q must be lower snake case", group.Key)
		}
		if seen[group.Key] {
			return fmt.Errorf("duplicate group %s", group.Key)
		}
		seen[group.Key] = true
		if len(group.Actions) == 0 {
			return fmt.Errorf("group %s has no actions", group.Key)
		}
		inGroup := make(map[string]bool, len(group.Actions))
		for _, action := range group.Actions {
			if !actions[action] {
				return fmt.Errorf("group %s: unknown action %q", group.Key, action)
			}
			if inGroup[action] {
				return fmt.Errorf("group %s: duplicate action %s", group.Key, action)
			}
			inGroup[action] = true
		}
		if err := requireLocalized("group "+group.Key+" label", group.Label); err != nil {
			return err
		}
		if err := requireLocalized("group "+group.Key+" description", group.Description); err != nil {
			return err
		}
	}
	if len(seen) == 0 {
		return fmt.Errorf("groups must not be empty")
	}
	return nil
}

func validateRequires(requires map[string][]string, known map[string]bool) error {
	for code, needed := range requires {
		if !known[code] {
			return fmt.Errorf("requires: unknown code %s", code)
		}
		for _, dependency := range needed {
			if !known[dependency] {
				return fmt.Errorf("requires %s: unknown code %s", code, dependency)
			}
			if dependency == code {
				return fmt.Errorf("requires %s: depends on itself", code)
			}
		}
	}
	return nil
}

func validatePresets(presets []Preset, known map[string]bool) error {
	seen := make(map[string]bool, len(presets))
	for _, preset := range presets {
		if !keyPattern.MatchString(preset.Key) {
			return fmt.Errorf("preset %q must be lower snake case", preset.Key)
		}
		if seen[preset.Key] {
			return fmt.Errorf("duplicate preset %s", preset.Key)
		}
		seen[preset.Key] = true
		if err := requireLocalized("preset "+preset.Key+" label", preset.Label); err != nil {
			return err
		}
		for _, code := range preset.Permissions {
			if !known[code] {
				return fmt.Errorf("preset %s: unknown code %s", preset.Key, code)
			}
		}
	}
	return nil
}

func validateAppProxy(entries []ProxyPrefix, groups []Group) error {
	groupKeys := make(map[string]bool, len(groups))
	for _, group := range groups {
		groupKeys[group.Key] = true
	}
	seen := make(map[string]bool, len(entries))
	for _, entry := range entries {
		if !prefixPattern.MatchString(entry.Prefix) {
			return fmt.Errorf("appProxy prefix %q must be lower kebab case", entry.Prefix)
		}
		if seen[entry.Prefix] {
			return fmt.Errorf("duplicate appProxy prefix %s", entry.Prefix)
		}
		seen[entry.Prefix] = true
		if !groupKeys[entry.Group] {
			return fmt.Errorf("appProxy %s: unknown group %s", entry.Prefix, entry.Group)
		}
	}
	return nil
}

func requireLocalized(what string, text Localized) error {
	if strings.TrimSpace(text.VI) == "" || strings.TrimSpace(text.EN) == "" {
		return fmt.Errorf("%s: vi and en are required", what)
	}
	return nil
}
