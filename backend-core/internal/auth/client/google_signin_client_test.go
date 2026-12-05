package client

import (
	"context"
	stderrors "errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"golang.org/x/oauth2"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/auth/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	googleclient "github.com/thomasthecoder198/thomastheragx/backend-core/internal/google/client"
)

type fakeOAuth struct {
	exchangeErr, identityErr error
	gotToken                 string
}

func (f *fakeOAuth) SignInURL(state, verifier string) string { return state + "|" + verifier }
func (f *fakeOAuth) Exchange(_ context.Context, code, verifier string) (*oauth2.Token, error) {
	if f.exchangeErr != nil {
		return nil, f.exchangeErr
	}
	return &oauth2.Token{AccessToken: code + "+" + verifier, Expiry: time.Now().Add(time.Hour)}, nil
}
func (f *fakeOAuth) Identity(_ context.Context, token string) (googleclient.Identity, error) {
	f.gotToken = token
	return googleclient.Identity{Subject: "s", Email: "e@example.test", EmailVerified: true, Name: "N"}, f.identityErr
}

func TestGoogleSignInClient_ExchangesThenReadsIdentity(t *testing.T) {
	oauth := &fakeOAuth{}
	c := NewGoogleSignInClient(oauth)
	identity, err := c.Identity(context.Background(), "code", "verifier")
	require.NoError(t, err)
	require.Equal(t, model.GoogleIdentity{Subject: "s", Email: "e@example.test", EmailVerified: true, Name: "N"}, identity)
	require.Equal(t, "code+verifier", oauth.gotToken)
	require.Equal(t, "state|verifier", c.AuthorizationURL("state", "verifier"))
	require.NotEqual(t, c.NewVerifier(), c.NewVerifier())
}

func TestGoogleSignInClient_PassesFailuresThrough(t *testing.T) {
	_, err := NewGoogleSignInClient(&fakeOAuth{exchangeErr: errors.ErrGoogleOAuthFailed}).Identity(context.Background(), "c", "v")
	require.True(t, stderrors.Is(err, errors.ErrGoogleOAuthFailed))
	_, err = NewGoogleSignInClient(&fakeOAuth{identityErr: errors.ErrGoogleOAuthFailed}).Identity(context.Background(), "c", "v")
	require.True(t, stderrors.Is(err, errors.ErrGoogleOAuthFailed))
}
