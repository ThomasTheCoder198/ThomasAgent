package main

import (
	"net/http"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"

	attachmentcontroller "github.com/thomasthecoder198/thomastheragx/backend-core/internal/attachment/controller"
	googleclient "github.com/thomasthecoder198/thomastheragx/backend-core/internal/google/client"
	googlerepository "github.com/thomasthecoder198/thomastheragx/backend-core/internal/google/repository"
	googleservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/google/service"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/audit"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/outbound"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/redislock"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/vault"
)

// GoogleServices are the org's Google connection and the KB sources linked through it (M5 5.4). Both answer
// GOOGLE_NOT_CONNECTED, with a config-off detail, while CORE_GOOGLE_CLIENT_ID and _SECRET are unset.
type GoogleServices struct {
	Auth    googleservice.GoogleAuthService
	Sources googleservice.KBSourceService
}

// newGoogleHTTPClient is the transport of every Google call (OAuth and Drive): bounded by CORE_GOOGLE_HTTP_TIMEOUT and
// counted as `target="google"`. Google is a third party, so X-Request-Id is never forwarded (R17).
func (rt *coreRuntime) newGoogleHTTPClient() *http.Client {
	var recorder outbound.Recorder
	if rt.metrics != nil { // a nil *Metrics inside an interface would panic on the first call
		recorder = rt.metrics
	}
	return &http.Client{Transport: outbound.Instrument(http.DefaultTransport, outbound.TargetGoogle, recorder, false), Timeout: rt.cfg.Google.HTTPTimeout}
}

func (rt *coreRuntime) newGoogleAuthService(pool *pgxpool.Pool, redisClient *redis.Client, cipher *vault.Cipher, httpClient *http.Client) googleservice.GoogleAuthService {
	cfg := rt.cfg.Google
	oauth := googleclient.NewOAuthClient(googleclient.OAuthClientConfig{ClientID: cfg.ClientID, ClientSecret: cfg.ClientSecret, RedirectURL: cfg.RedirectURL,
		AuthURL: googleclient.GoogleAuthURL, TokenURL: googleclient.GoogleTokenURL, UserInfoURL: googleclient.GoogleUserInfoURL,
		RevokeURL: googleclient.GoogleRevokeURL, Timeout: cfg.HTTPTimeout}, httpClient, rt.log)
	return googleservice.NewGoogleAuthService(googleservice.AuthDeps{Tx: postgres.NewTransactor(pool), Connections: googlerepository.NewConnectionRepo(),
		States: googlerepository.NewOAuthStateRepo(), Sources: googlerepository.NewSourceRepo(), Secrets: vault.NewStore(cipher), OAuth: oauth,
		Locker: redislock.New(redisClient), Audit: audit.NewWriter(), Config: cfg, Log: rt.log, Now: time.Now})
}

func (rt *coreRuntime) newGoogleSourceDeps(pool *pgxpool.Pool, redisClient *redis.Client, auth googleservice.GoogleAuthService, httpClient *http.Client,
	importer googleservice.KBImporter) googleservice.SourceDeps {
	deps := googleservice.SourceDeps{Tx: postgres.NewTransactor(pool), Sources: googlerepository.NewSourceRepo(), Tokens: auth,
		Drive: googleclient.NewDriveClient(httpClient, googleclient.DriveAPIURL), Ragx: importer, Locker: redislock.New(redisClient),
		Audit: audit.NewWriter(), Config: rt.cfg.Google, Log: rt.log, Now: time.Now}
	if rt.metrics != nil {
		deps.Metrics = rt.metrics
	}
	return deps
}

// attachmentRecorder is the attachment controller's metric sink; without metrics it is nil, not a typed-nil interface.
func (rt *coreRuntime) attachmentRecorder() attachmentcontroller.RequestRecorder {
	if rt.metrics == nil {
		return nil
	}
	return rt.metrics
}

// newGoogleServices is what `core serve` mounts.
func (rt *coreRuntime) newGoogleServices(pool *pgxpool.Pool, redisClient *redis.Client, cipher *vault.Cipher, importer googleservice.KBImporter) GoogleServices {
	httpClient := rt.newGoogleHTTPClient()
	auth := rt.newGoogleAuthService(pool, redisClient, cipher, httpClient)
	return GoogleServices{Auth: auth, Sources: googleservice.NewKBSourceService(rt.newGoogleSourceDeps(pool, redisClient, auth, httpClient, importer))}
}
