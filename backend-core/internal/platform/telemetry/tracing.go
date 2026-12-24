package telemetry

import (
	"context"
	"fmt"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	semconv "go.opentelemetry.io/otel/semconv/v1.26.0"
	"go.opentelemetry.io/otel/trace"
	"go.opentelemetry.io/otel/trace/noop"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/config"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/httpx"
)

const (
	// attrProjectName groups spans in Phoenix, as ragx's tracing does.
	attrProjectName = "openinference.project.name"
)

// Tracing is core's trace export (plan M2b B2-4). The provider is never installed globally: only spans core opens
// itself are exported, and Genkit's own spans stay in the process.
type Tracing struct {
	Provider trace.TracerProvider
	Shutdown func(context.Context) error
}

// SetupTracing exports spans over OTLP/HTTP to cfg.OTLPEndpoint, used as the complete URL (Phoenix:
// http://localhost:6006/v1/traces). An empty endpoint gives a no-op provider.
func SetupTracing(ctx context.Context, serviceName, env string, cfg config.TracesConfig) (Tracing, error) {
	if cfg.OTLPEndpoint == "" {
		return Tracing{Provider: noop.NewTracerProvider(), Shutdown: func(context.Context) error { return nil }}, nil
	}
	options := []otlptracehttp.Option{otlptracehttp.WithEndpointURL(cfg.OTLPEndpoint)}
	if cfg.APIKey != "" {
		options = append(options, otlptracehttp.WithHeaders(map[string]string{httpx.HeaderAuthorization: httpx.AuthSchemeBearer + " " + cfg.APIKey}))
	}
	exporter, err := otlptracehttp.New(ctx, options...)
	if err != nil {
		return Tracing{}, fmt.Errorf("trace exporter: %w", err)
	}
	res := resource.NewWithAttributes(semconv.SchemaURL, semconv.ServiceName(serviceName), semconv.DeploymentEnvironment(env),
		attribute.String(attrProjectName, cfg.Project))
	provider := sdktrace.NewTracerProvider(sdktrace.WithBatcher(exporter), sdktrace.WithResource(res))
	return Tracing{Provider: provider, Shutdown: provider.Shutdown}, nil
}
