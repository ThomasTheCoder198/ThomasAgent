// Package scopekey names the input keys that carry an org or KB. Core signs both into the token, so a model or a
// Custom App manifest must never choose them. It is its own package so that platform/ragx (which reads App manifests)
// and customapp/manifest (which checks them) can share one rule without importing each other.
package scopekey

import (
	"slices"
	"strings"
)

var keys = []string{"kbid", "kb_id", "orgid", "org_id", "tenantid", "tenant_id"}

// Is matches ignoring case, because a model may spell a key any way.
func Is(key string) bool { return slices.Contains(keys, strings.ToLower(key)) }
