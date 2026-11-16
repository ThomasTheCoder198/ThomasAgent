package main

import (
	"context"
	stderrors "errors"
	"net/http"
	"slices"
	"time"

	"github.com/gin-gonic/gin"
	"go.opentelemetry.io/otel/trace"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/httpx"
	widgetcontroller "github.com/thomasthecoder198/thomastheragx/backend-core/internal/widget/controller"
	widgetmiddleware "github.com/thomasthecoder198/thomastheragx/backend-core/internal/widget/middleware"
	widgetstatic "github.com/thomasthecoder198/thomastheragx/backend-core/internal/widget/static"
)

// widgetListenerDeps are what the widget listener's routes need besides their controllers.
type widgetListenerDeps struct {
	requestTimeout time.Duration
	// publicOrigin is CORE_WIDGET_PUBLIC_ORIGIN: the only origin the public API accepts calls from (R7c).
	publicOrigin  string
	authenticator widgetmiddleware.VisitorAuthenticator
	// tracer opens the chat route's server span (B2-4); nil leaves the route untraced.
	tracer trace.Tracer
}

const (
	// attrChannel and channelWidget mark the public chat route's server span, next to the run's own channel attribute.
	attrChannel   = "thomas.channel"
	channelWidget = "widget"
)

// registerWidgetListenerRoutes mounts the public widget surface. It lives on its own engine: that engine has no
// session, CSRF or /api/v1 route, so an operator cookie that reaches the widget host (cookies ignore ports) opens
// nothing there.
func registerWidgetListenerRoutes(engine *gin.Engine, c ControllerContainer, deps widgetListenerDeps) {
	static := engine.Group("/widget", httpx.LimitRequestDuration(deps.requestTimeout))
	static.GET("/loader.js", c.FrameController.HandleLoader)
	static.GET("/assets/:file", c.FrameController.HandleAsset)
	static.GET("/v1/frames/:key", c.FrameController.HandleFrame)
	public := engine.Group("/public/v1/widgets/:key", widgetmiddleware.SameOrigin(deps.publicOrigin))
	short := public.Group("", httpx.LimitRequestDuration(deps.requestTimeout))
	short.GET("/config", c.PublicWidgetController.HandleConfig)
	short.POST("/sessions", c.PublicWidgetController.HandleCreateSession)
	authed := short.Group("", widgetmiddleware.VisitorAuth(deps.authenticator))
	authed.PATCH("/visitor", c.PublicWidgetController.HandleSetIdentity)
	authed.DELETE("/visitor", c.PublicWidgetController.HandleEraseVisitor)
	authed.GET("/conversations", c.VisitorController.HandlePublicConversations)
	authed.GET("/conversations/:conversationId", c.VisitorController.HandlePublicTranscript)
	authed.GET("/conversations/:conversationId/messages", c.VisitorController.HandlePublicMessages)
	authed.GET("/conversations/:conversationId/sources/:n/preview", c.VisitorController.HandlePublicSourcePreview)
	authed.POST("/runs/:runId/stop", c.PublicChatController.HandleStop)
	// The chat stream lives as long as a run, so like the app's chat group it sits outside the request-duration limit; it
	// is traced like the app chat route (chat.run root span), with the channel on the server span.
	stream := public.Group("", httpx.TraceRequests(deps.tracer), httpx.TraceAttribute(attrChannel, channelWidget), widgetmiddleware.VisitorAuth(deps.authenticator))
	stream.POST("/chat", c.PublicChatController.HandleChat)
}

// widgetEngine builds the widget listener's engine, or nil when the widget is off. It shares the main listener's
// request id, access log, metrics and recovery middleware.
func (rt *coreRuntime) widgetEngine(controllers ControllerContainer, services ServiceContainer) *gin.Engine {
	if !rt.cfg.Widget.Enabled {
		return nil
	}
	engine := httpx.NewRouter(httpx.NewSlogErrorLogger(rt.log), widgetmiddleware.LogAccess(rt.log), httpx.RecordMetrics(rt.metrics))
	controllers.FrameController = widgetcontroller.NewFrameController(services.PublicWidgetService, widgetstatic.Assets(), rt.log)
	registerWidgetListenerRoutes(engine, controllers, widgetListenerDeps{
		requestTimeout: rt.cfg.HTTP.RequestTimeout, publicOrigin: rt.cfg.Widget.PublicOrigin, authenticator: services.PublicWidgetService,
		tracer: rt.tracer(),
	})
	return engine
}

// publicListener is a listener beside the main one (the widget's, the MCP server's); a nil engine means its feature is
// off and nothing listens on addr.
type publicListener struct {
	addr   string
	engine *gin.Engine
}

// serveListeners runs the main listener and every extra listener that has an engine. Any one failing stops the others,
// so a port clash cannot leave core half up.
func (rt *coreRuntime) serveListeners(ctx context.Context, mainHandler http.Handler, extras ...publicListener) error {
	active := slices.DeleteFunc(slices.Clone(extras), func(l publicListener) bool { return l.engine == nil })
	if len(active) == 0 {
		return rt.listenAndServe(ctx, rt.cfg.HTTPAddr, mainHandler)
	}
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	results := make(chan error, 1+len(active))
	go func() { results <- rt.listenAndServe(ctx, rt.cfg.HTTPAddr, mainHandler) }()
	for _, l := range active {
		go func() { results <- rt.listenAndServe(ctx, l.addr, l.engine) }()
	}
	first := <-results
	stop()
	errs := []error{first}
	for range active {
		errs = append(errs, <-results)
	}
	return stderrors.Join(errs...)
}
