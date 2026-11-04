package main

import (
	"context"
	stderrors "errors"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/httpx"
	widgetcontroller "github.com/thomasthecoder198/thomastheragx/backend-core/internal/widget/controller"
	widgetmiddleware "github.com/thomasthecoder198/thomastheragx/backend-core/internal/widget/middleware"
	widgetstatic "github.com/thomasthecoder198/thomastheragx/backend-core/internal/widget/static"
)

// listenerCount is the main listener plus the widget listener.
const listenerCount = 2

// widgetListenerDeps are what the widget listener's routes need besides their controllers.
type widgetListenerDeps struct {
	requestTimeout time.Duration
	// publicOrigin is CORE_WIDGET_PUBLIC_ORIGIN: the only origin the public API accepts calls from (R7c).
	publicOrigin  string
	authenticator widgetmiddleware.VisitorAuthenticator
}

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
	})
	return engine
}

// serveListeners runs the main listener and, when widgetEngine is not nil, the widget listener. Either one failing
// stops the other, so a port clash cannot leave core half up.
func (rt *coreRuntime) serveListeners(ctx context.Context, mainHandler http.Handler, widgetEngine *gin.Engine) error {
	if widgetEngine == nil {
		return rt.listenAndServe(ctx, rt.cfg.HTTPAddr, mainHandler)
	}
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	results := make(chan error, listenerCount)
	go func() { results <- rt.listenAndServe(ctx, rt.cfg.HTTPAddr, mainHandler) }()
	go func() { results <- rt.listenAndServe(ctx, rt.cfg.Widget.ListenAddr, widgetEngine) }()
	first := <-results
	stop()
	return stderrors.Join(first, <-results)
}
