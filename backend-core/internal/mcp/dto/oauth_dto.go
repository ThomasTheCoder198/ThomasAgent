package dto

// OAuthStartResponse is the result of POST /mcp-servers/{id}/oauth/start: the URL the operator's browser visits to
// authorize core at the server's authorization server.
type OAuthStartResponse struct {
	AuthorizationURL string `json:"authorizationUrl"`
}
