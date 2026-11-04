package middleware

import (
	"github.com/gin-gonic/gin"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/httpx"
)

const (
	headerFetchSite = "Sec-Fetch-Site"
	headerOrigin    = "Origin"
	fetchSameOrigin = "same-origin"
)

// SameOrigin refuses a public API call that does not come from the widget origin itself (R7c). The frame is served by
// the widget listener, so its own calls are same-origin; a script on a host page is not. A non-browser client sends
// neither header and gets through: it can lie about anything, which is what the rate limits and spend caps are for.
// No Access-Control-Allow-* header is ever written, so a browser never lets another origin read an answer.
func SameOrigin(publicOrigin string) gin.HandlerFunc {
	return func(c *gin.Context) {
		if !sameOrigin(c, publicOrigin) {
			httpx.Fail(c, errors.ErrWidgetOriginNotAllowed)
			return
		}
		c.Next()
	}
}

func sameOrigin(c *gin.Context, publicOrigin string) bool {
	if site := c.GetHeader(headerFetchSite); site != "" {
		return site == fetchSameOrigin
	}
	origin := c.GetHeader(headerOrigin)
	return origin == "" || origin == publicOrigin
}
