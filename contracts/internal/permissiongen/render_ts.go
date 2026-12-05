package permissiongen

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// RenderTS emits the catalog for the web app. The layout is what Prettier (printWidth 110) keeps unchanged.
func RenderTS(catalog Catalog) string {
	var b strings.Builder
	fmt.Fprintf(&b, "// %s\n\n", generatedHeader)
	b.WriteString("export type LocalizedText = { vi: string; en: string };\n\n")
	b.WriteString("export const PERMISSION_ACTIONS = [\n")
	for _, action := range catalog.Actions {
		fmt.Fprintf(&b, "  { key: %q, label: %s },\n", action.Key, tsLocalized(action.Label))
	}
	b.WriteString("] as const;\n\nexport type PermissionAction = (typeof PERMISSION_ACTIONS)[number][\"key\"];\n\n")
	b.WriteString("export const PERMISSION_CODES = [\n")
	for _, code := range catalog.Codes() {
		fmt.Fprintf(&b, "  %q,\n", code)
	}
	b.WriteString("] as const;\n\nexport type PermissionCode = (typeof PERMISSION_CODES)[number];\n\n")
	b.WriteString("export type PermissionGroupKey = PermissionCode extends `${infer G}.${string}` ? G : never;\n\n")
	b.WriteString("export type PermissionGroup = {\n  key: PermissionGroupKey;\n  actions: readonly PermissionAction[];\n")
	b.WriteString("  label: LocalizedText;\n  description: LocalizedText;\n};\n\n")
	b.WriteString("export const PERMISSION_GROUPS: readonly PermissionGroup[] = [\n")
	for _, group := range catalog.Groups {
		fmt.Fprintf(&b, "  {\n    key: %q,\n    actions: %s,\n    label: %s,\n    description: %s,\n  },\n",
			group.Key, tsStrings(group.Actions), tsLocalized(group.Label), tsLocalized(group.Description))
	}
	b.WriteString("];\n\n")
	b.WriteString("export type PermissionPreset = { key: string; label: LocalizedText; permissions: readonly PermissionCode[] };\n\n")
	b.WriteString("export const PRESETS: readonly PermissionPreset[] = [\n")
	for _, preset := range catalog.Presets {
		fmt.Fprintf(&b, "  {\n    key: %q,\n    label: %s,\n    permissions: %s,\n  },\n",
			preset.Key, tsLocalized(preset.Label), tsStrings(preset.Permissions))
	}
	b.WriteString("];\n\n")
	b.WriteString("// Explicit dependencies only; the implied read of a group is added by normalize().\n")
	b.WriteString("export const REQUIRES: Readonly<Partial<Record<PermissionCode, readonly PermissionCode[]>>> = {\n")
	required := make([]string, 0, len(catalog.Requires))
	for code := range catalog.Requires {
		required = append(required, code)
	}
	sort.Strings(required)
	for _, code := range required {
		fmt.Fprintf(&b, "  %q: %s,\n", code, tsStrings(catalog.Requires[code]))
	}
	b.WriteString("};\n\n")
	b.WriteString("export const APP_PROXY_GROUPS: Readonly<Record<string, PermissionGroupKey>> = {\n")
	for _, entry := range catalog.AppProxy {
		fmt.Fprintf(&b, "  %q: %q,\n", entry.Prefix, entry.Group)
	}
	b.WriteString("};\n")
	return b.String()
}

func tsLocalized(text Localized) string {
	return fmt.Sprintf("{ vi: %s, en: %s }", strconv.Quote(text.VI), strconv.Quote(text.EN))
}

func tsStrings(values []string) string {
	quoted := make([]string, 0, len(values))
	for _, value := range values {
		quoted = append(quoted, strconv.Quote(value))
	}
	return "[" + strings.Join(quoted, ", ") + "]"
}
