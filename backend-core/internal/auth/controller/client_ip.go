package controller

import "net/http"

// clientIP is the address the login limiter counts; the proxy-trust rules live in httpx.
func (c *AuthController) clientIP(req *http.Request) string {
	return c.clientIPs.Resolve(req)
}
