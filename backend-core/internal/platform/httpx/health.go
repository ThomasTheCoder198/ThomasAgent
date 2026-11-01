package httpx

import (
	"context"
	"net/http"
	"sync"

	"github.com/gin-gonic/gin"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
)

const (
	LivenessPath                = "/healthz"
	ReadinessPath               = "/readyz"
	LivenessStatus              = "ok"
	ReadinessStatus             = "ready"
	DependencyUnreachableStatus = "unreachable"
)

type ReadinessDependency interface {
	// Ping must return when ctx is done so readiness can join every check.
	Ping(ctx context.Context) error
}

func MountHealth(r gin.IRoutes, deps map[string]ReadinessDependency) {
	r.GET(LivenessPath, func(c *gin.Context) {
		Success(c, http.StatusOK, map[string]string{"status": LivenessStatus})
	})
	r.GET(ReadinessPath, func(c *gin.Context) {
		failing := map[string]any{}
		ctx := c.Request.Context()
		var checks sync.WaitGroup
		var mu sync.Mutex
		for name, dep := range deps {
			checks.Add(1)
			go func() {
				defer checks.Done()
				if err := dep.Ping(ctx); err != nil {
					mu.Lock()
					failing[name] = DependencyUnreachableStatus
					mu.Unlock()
				}
			}()
		}
		checks.Wait()
		if len(failing) > 0 {
			Fail(c, errors.ErrProviderUnavailable.WithDetails(failing))
			return
		}
		Success(c, http.StatusOK, map[string]string{"status": ReadinessStatus})
	})
}
