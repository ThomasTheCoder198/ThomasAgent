package integration

import "github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/pagination"

// testListLimits are the bounds the shared list controllers get in the fixtures; the paging tests pass a small limit.
// testListLimitsPage reads a whole test list in one call.
var testListLimitsPage = pagination.Params{Limit: 100}

var testListLimits = pagination.Limits{Default: 100, Max: 200}
