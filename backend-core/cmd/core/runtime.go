package main

import (
	"context"
	stderrors "errors"
	"log/slog"
	"os"

	"go.opentelemetry.io/otel/trace"
	"go.opentelemetry.io/otel/trace/noop"

	attachmentcontroller "github.com/thomasthecoder198/thomastheragx/backend-core/internal/attachment/controller"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/calllog"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/config"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/logging"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/mailer"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/metrics"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/outbound"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/telemetry"
)

const coreTracerName = "github.com/thomasthecoder198/thomastheragx/backend-core"

type coreRuntime struct {
	cfg       config.Config
	log       *slog.Logger
	telemetry telemetry.Telemetry
	tracing   telemetry.Tracing
	metrics   *metrics.Metrics
}

func newCoreRuntime(ctx context.Context) (*coreRuntime, error) {
	cfg, err := config.Load()
	if err != nil {
		return nil, err
	}
	if err := mailer.ValidateProvider(cfg.Mail.Provider); err != nil {
		return nil, err
	}
	tel, err := telemetry.Setup(ctx, cfg.ServiceName, cfg.Environment, cfg.LogsOTLPEndpoint)
	if err != nil {
		return nil, err
	}
	tracing, err := telemetry.SetupTracing(ctx, cfg.ServiceName, cfg.Environment, cfg.Traces)
	if err != nil {
		_ = tel.Shutdown(ctx)
		return nil, err
	}
	log, err := logging.NewLogger(os.Stdout, cfg.LogLevel, cfg.ServiceName, cfg.Environment, tel.LogHandler)
	if err != nil {
		_ = tracing.Shutdown(ctx)
		_ = tel.Shutdown(ctx)
		return nil, err
	}
	return &coreRuntime{
		cfg:       cfg,
		telemetry: tel,
		tracing:   tracing,
		log:       log,
		metrics:   metrics.New(cfg.Metrics.HTTPBuckets, cfg.Metrics.LLMBuckets),
	}, nil
}

func (rt *coreRuntime) shutdownTelemetry() error {
	shutdownCtx, cancel := context.WithTimeout(context.Background(), rt.cfg.ShutdownTimeout)
	defer cancel()
	return stderrors.Join(rt.telemetry.Shutdown(shutdownCtx), rt.tracingShutdown(shutdownCtx))
}

// outboundRecorder is the metric sink of outbound calls. Without metrics it is a nil interface, because a nil *Metrics
// inside one would panic on the first call; llmRecorder and attachmentRecorder follow the same rule.
func (rt *coreRuntime) outboundRecorder() outbound.Recorder {
	if rt.metrics == nil {
		return nil
	}
	return rt.metrics
}

func (rt *coreRuntime) llmRecorder() calllog.LLMRecorder {
	if rt.metrics == nil {
		return nil
	}
	return rt.metrics
}

// attachmentRecorder is the attachment controller's metric sink.
func (rt *coreRuntime) attachmentRecorder() attachmentcontroller.RequestRecorder {
	if rt.metrics == nil {
		return nil
	}
	return rt.metrics
}

// tracingShutdown flushes the span batch; a runtime built without tracing (tests) has nothing to flush.
func (rt *coreRuntime) tracingShutdown(ctx context.Context) error {
	if rt.tracing.Shutdown == nil {
		return nil
	}
	return rt.tracing.Shutdown(ctx)
}

// tracer is the chat route's tracer; a runtime built without tracing (tests) gets a no-op one.
func (rt *coreRuntime) tracer() trace.Tracer {
	if rt.tracing.Provider == nil {
		return noop.NewTracerProvider().Tracer(coreTracerName)
	}
	return rt.tracing.Provider.Tracer(coreTracerName)
}
