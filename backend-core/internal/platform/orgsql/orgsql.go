// Package orgsql holds the SQL predicates over the organizations table that several domains must agree on.
package orgsql

// Live matches an organizations row aliased "o" that is neither soft-deleted nor being purged. Only such an org's data
// may be read or worked on outside its own delete and restore flows. The status literal stays inline (not a bind
// parameter) so it matches organization/model.RagxStatusDeleting and the planner sees it.
const Live = `o.deleted_at IS NULL AND o.ragx_status <> 'deleting'`
