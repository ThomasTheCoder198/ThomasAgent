// Package client adapts outside APIs for auth; today that is Google's OpenID sign-in.
package client

import (
	"context"

	"golang.org/x/oauth2"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/auth/model"
	googleclient "github.com/thomasthecoder198/thomastheragx/backend-core/internal/google/client"
)

// oauthPort is the part of the shared Google OAuth client that sign-in uses.
type oauthPort interface {
	SignInURL(state, verifier string) string
	Exchange(ctx context.Context, code, verifier string) (*oauth2.Token, error)
	Identity(ctx context.Context, accessToken string) (googleclient.Identity, error)
}

// GoogleSignInClient turns an authorization code into the verified identity. It never returns or stores the Google
// token: sign-in needs the identity once.
type GoogleSignInClient struct {
	oauth oauthPort
}

func NewGoogleSignInClient(oauth oauthPort) *GoogleSignInClient {
	return &GoogleSignInClient{oauth: oauth}
}

func (c *GoogleSignInClient) NewVerifier() string { return oauth2.GenerateVerifier() }

func (c *GoogleSignInClient) AuthorizationURL(state, verifier string) string {
	return c.oauth.SignInURL(state, verifier)
}

func (c *GoogleSignInClient) Identity(ctx context.Context, code, verifier string) (model.GoogleIdentity, error) {
	token, err := c.oauth.Exchange(ctx, code, verifier)
	if err != nil {
		return model.GoogleIdentity{}, err
	}
	identity, err := c.oauth.Identity(ctx, token.AccessToken)
	if err != nil {
		return model.GoogleIdentity{}, err
	}
	return model.GoogleIdentity{Subject: identity.Subject, Email: identity.Email, EmailVerified: identity.EmailVerified, Name: identity.Name}, nil
}
