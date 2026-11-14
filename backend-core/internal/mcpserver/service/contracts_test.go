package service

import (
	"github.com/modelcontextprotocol/go-sdk/auth"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/mcpserver/repository"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/ratelimit"
)

// Compile-time proofs that the real collaborators and go-sdk fit the ports declared here.
var (
	_ auth.TokenVerifier = (*MCPAuthServiceImpl)(nil).Verify
	_ FailureLimiter     = (*ratelimit.RedisLimiter)(nil)
	_ ratelimit.Limiter  = (*ratelimit.RedisLimiter)(nil)
	_ KeyAuthRepo        = repository.KeyRepo(nil)
	_ KeyUsageReader     = repository.KeyRepo(nil)
)
