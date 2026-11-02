package main

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"
	tcredis "github.com/testcontainers/testcontainers-go/modules/redis"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/config"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/logging"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/telemetry"
	"github.com/thomasthecoder198/thomastheragx/backend-core/migrations"
)

func TestApplication_DatabaseFailuresLogDiagnosticsOnce(t *testing.T) {
	for _, operation := range []string{"migrate", "open"} {
		t.Run(operation, func(t *testing.T) {
			var output bytes.Buffer
			log, logErr := logging.NewLogger(&output, "info", "core-test", "test", nil)
			require.NoError(t, logErr)
			a := &coreRuntime{
				cfg: config.Config{DatabaseURL: "postgres://nobody:secret-password@127.0.0.1:1/none?connect_timeout=1"},
				log: log,
			}
			var err error
			if operation == "migrate" {
				err = a.applyMigrations(context.Background(), nil)
			} else {
				_, err = a.openPostgres(context.Background())
			}
			require.Error(t, err)
			lines := bytes.Split(bytes.TrimSpace(output.Bytes()), []byte("\n"))
			require.Len(t, lines, 1, "a dependency failure is logged exactly once")
			var record map[string]any
			require.NoError(t, json.Unmarshal(lines[0], &record))
			require.Equal(t, "ERROR", record["level"])
			require.Equal(t, "INTERNAL_ERROR", record["error_code"])
			require.Contains(t, record["error"], "127.0.0.1")
			require.NotContains(t, record, "trace_id")
			require.NotContains(t, output.String(), "secret-password")
			require.NotContains(t, output.String(), "postgres://")
		})
	}
}

func TestRealMain_Helper(t *testing.T) {
	if os.Getenv("CORE_TEST_REAL_MAIN") != "1" {
		return
	}
	os.Args = []string{"core"}
	if command := os.Getenv("CORE_TEST_COMMAND"); command != "" {
		os.Args = append(os.Args, command)
	}
	os.Exit(runProcess())
}

func TestProcess_ReportsUsageBeforeLoadingConfiguration(t *testing.T) {
	for _, command := range []string{"", "unknown"} {
		t.Run(command, func(t *testing.T) {
			t.Setenv("CORE_TEST_REAL_MAIN", "1")
			t.Setenv("CORE_TEST_COMMAND", command)
			t.Setenv("CORE_SHUTDOWN_TIMEOUT", "invalid-duration")
			process := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestRealMain_Helper$")
			output, err := process.CombinedOutput()
			var exitErr *exec.ExitError
			require.ErrorAs(t, err, &exitErr)
			require.Equal(t, exitFailure, exitErr.ExitCode())
			require.Contains(t, string(output), usageMessage)
			require.NotContains(t, string(output), "invalid-duration")
			require.NotContains(t, string(output), "error_code")
			if command != "" {
				require.Contains(t, string(output), `unknown command "`+command+`"`)
			}
		})
	}
}

func TestRealMain_LogsDatabaseFailureOnce(t *testing.T) {
	for _, command := range []string{"migrate", "serve", workerCommand, outboxRelayCommand} {
		t.Run(command, func(t *testing.T) {
			setIdentityEnv(t)
			t.Setenv("CORE_TEST_REAL_MAIN", "1")
			t.Setenv("CORE_TEST_COMMAND", command)
			t.Setenv("CORE_DATABASE_URL", "postgres://nobody:secret-password@127.0.0.1:1/none?connect_timeout=1")
			t.Setenv("CORE_REDIS_URL", "redis://127.0.0.1:1")
			t.Setenv("CORE_LOGS_OTLP_ENDPOINT", "")
			process := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestRealMain_Helper$")
			output, err := process.CombinedOutput()
			var exitErr *exec.ExitError
			require.ErrorAs(t, err, &exitErr)
			require.Equal(t, exitFailure, exitErr.ExitCode())
			lines := strings.Split(strings.TrimSpace(string(output)), "\n")
			if command == outboxRelayCommand {
				require.Len(t, lines, 2, string(output))
				var warning map[string]any
				require.NoError(t, json.Unmarshal([]byte(lines[0]), &warning))
				require.Equal(t, "outbox-relay command is deprecated; use worker", warning["msg"])
				lines = lines[1:]
			} else {
				require.Len(t, lines, 1, string(output))
			}
			var record map[string]any
			require.NoError(t, json.Unmarshal([]byte(lines[0]), &record))
			require.NotEmpty(t, record["error"])
			require.NotContains(t, string(output), "postgres://")
			require.NotContains(t, string(output), "secret-password")
		})
	}
}

func TestSanitizeDependencyError_RemovesCredentials(t *testing.T) {
	for _, fixture := range []struct{ dsn, password string }{
		{"postgres://nobody:secret-password@localhost/none", "secret-password"},
		{"postgres://nobody:secret%2Fpassword@localhost/none", "secret/password"},
		{"host=localhost user=nobody password=secret-password dbname=none", "secret-password"},
	} {
		t.Run(fixture.dsn, func(t *testing.T) {
			err := errors.New("connection failed: " + fixture.dsn + "; " + fixture.password + "; dial refused")
			clean := sanitizeDependencyError(err, fixture.dsn)
			require.Contains(t, clean.Error(), "dial refused")
			require.NotContains(t, clean.Error(), fixture.dsn)
			require.NotContains(t, clean.Error(), "postgres://")
			require.NotContains(t, clean.Error(), fixture.password)
		})
	}
}

func TestCoreRuntime_TelemetryShutdownHasDeadline(t *testing.T) {
	a := &coreRuntime{
		cfg: config.Config{ShutdownTimeout: 20 * time.Millisecond},
		telemetry: telemetry.Telemetry{Shutdown: func(ctx context.Context) error {
			deadline, ok := ctx.Deadline()
			require.True(t, ok)
			require.WithinDuration(t, time.Now().Add(20*time.Millisecond), deadline, 10*time.Millisecond)
			<-ctx.Done()
			return ctx.Err()
		}},
	}
	require.ErrorIs(t, a.shutdownTelemetry(), context.DeadlineExceeded)
}

type cancelOnListeningWriter struct {
	bytes.Buffer
	cancel context.CancelFunc
}

func (w *cancelOnListeningWriter) Write(line []byte) (int, error) {
	n, err := w.Buffer.Write(line)
	if bytes.Contains(line, []byte("core listening")) {
		w.cancel()
	}
	return n, err
}

func TestServe_ListeningLogUsesSharedFields(t *testing.T) {
	ctx := t.Context()
	database, err := tcpostgres.Run(ctx, "postgres:18.6-alpine",
		tcpostgres.WithDatabase("core"), tcpostgres.WithUsername("core"), tcpostgres.WithPassword("core"), tcpostgres.BasicWaitStrategies())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, database.Terminate(context.Background())) })
	databaseURL, err := database.ConnectionString(ctx, "sslmode=disable")
	require.NoError(t, err)
	require.NoError(t, postgres.Migrate(ctx, databaseURL, migrations.FS, postgres.Up))
	redis, err := tcredis.Run(ctx, "redis:8.10.2")
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, redis.Terminate(context.Background())) })
	redisURL, err := redis.ConnectionString(ctx)
	require.NoError(t, err)
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	output := &cancelOnListeningWriter{cancel: cancel}
	log, err := logging.NewLogger(output, "info", "core-test", "test", nil)
	require.NoError(t, err)
	a := &coreRuntime{
		cfg: config.Config{
			DatabaseURL: databaseURL, RedisURL: redisURL, HTTPAddr: "127.0.0.1:0", ShutdownTimeout: time.Second,
			Vault: config.VaultConfig{KeyID: "v1", MasterKey: testVaultMasterKey},
			Auth:  config.AuthConfig{OwnerEmail: "owner@example.com", OwnerPassword: "correct horse battery", SessionTTL: time.Hour, LoginMaxAttempts: 10, LoginWindow: time.Minute, MinPasswordLength: 12},
			HTTP:  config.HTTPConfig{MaxBodyBytes: 1 << 10, RequestTimeout: time.Second},
			App: config.AppConfig{SigningKey: testSigningKeyPEM(t), SigningKeyID: "test-1", TokenIssuer: "thomas-core",
				TokenAudience: "ragx", TokenTTL: time.Minute},
			Ragx: config.RagxConfig{URL: "http://127.0.0.1:1", ConnectTimeout: time.Second, RequestTimeout: time.Second,
				ResponseHeaderTimeout: time.Second, MaxErrorBodyBytes: 1 << 10, MaxResponseBytes: 1 << 10, ProvisionAttempts: 1},
			CustomApp:                config.CustomAppConfig{MaxTimeout: time.Second, ConnectTimeout: time.Second},
			MCP:                      config.MCPConfig{ConnectTimeout: time.Second, ToolTimeout: time.Second, MaxResponseBytes: 1 << 10},
			Composio:                 config.ComposioConfig{Timeout: time.Second},
			ProviderHTTPTimeout:      time.Second,
			ProviderMaxResponseBytes: config.DefaultProviderMaxResponseBytes,
			ProviderBreaker:          config.BreakerConfig{FailureThreshold: 5, OpenTimeout: time.Second, HalfOpenMaxCalls: 1},
		},
		log: log,
	}
	require.NoError(t, a.serveHTTP(ctx))
	var record map[string]any
	require.NoError(t, json.Unmarshal(output.Bytes(), &record))
	require.Equal(t, "core listening", record["msg"])
	require.Equal(t, "core-test", record["service"])
	require.NotContains(t, record, "trace_id")
}

func TestHealthcheck_DoesNotOpenDependencies(t *testing.T) {
	setIdentityEnv(t)
	t.Setenv("CORE_DATABASE_URL", "postgres://invalid:invalid@127.0.0.1:1/none")
	t.Setenv("CORE_REDIS_URL", "redis://127.0.0.1:1")
	t.Setenv("CORE_LOGS_OTLP_ENDPOINT", "")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "/healthz", r.URL.Path)
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()
	t.Setenv("CORE_HTTP_ADDR", strings.TrimPrefix(server.URL, "http://127.0.0.1"))
	require.NoError(t, executeCommand(context.Background(), "healthcheck", nil))
}

func TestHealthcheck_RejectsUnhealthyStatus(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer server.Close()
	require.ErrorContains(t, checkHTTPHealth(context.Background(), strings.TrimPrefix(server.URL, "http://127.0.0.1")), "503")
}

// testVaultMasterKey is the base64 of 32 ASCII bytes.
const testVaultMasterKey = "MDEyMzQ1Njc4OWFiY2RlZjAxMjM0NTY3ODlhYmNkZWY="

// setIdentityEnv sets the variables that config requires on top of the database and Redis URLs.
func setIdentityEnv(t *testing.T) {
	t.Helper()
	t.Setenv("CORE_VAULT_MASTER_KEY", testVaultMasterKey)
	t.Setenv("CORE_AUTH_LOGIN_LIMITER_KEY", "test-login-limiter-key-with-at-least-32-characters")
	t.Setenv("CORE_APP_SIGNING_KEY", testSigningKeyPEM(t))
}

// testSigningKeyPEM is a throwaway PKCS#8 Ed25519 key; serve refuses to start without one.
func testSigningKeyPEM(t *testing.T) string {
	t.Helper()
	_, key, err := ed25519.GenerateKey(nil)
	require.NoError(t, err)
	der, err := x509.MarshalPKCS8PrivateKey(key)
	require.NoError(t, err)
	return string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}))
}
