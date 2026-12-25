package controller

import (
	"bytes"
	"context"
	"encoding/json"
	stderrors "errors"
	"html/template"
	"io/fs"
	"log/slog"
	"net/http"
	"regexp"
	"slices"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/httpx"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/widget/model"
)

const (
	framePolicy      = "default-src 'none'; script-src 'self'; style-src 'self'; connect-src 'self'; img-src 'self' data:; font-src 'self'; frame-ancestors "
	framePolicyEnd   = "; base-uri 'none'; form-action 'none'"
	cacheLoader      = "public, max-age=300"
	cacheImmutable   = "public, max-age=31536000, immutable"
	mediaJS          = "text/javascript; charset=utf-8"
	mediaCSS         = "text/css; charset=utf-8"
	mediaHTML        = "text/html; charset=utf-8"
	frameUnavailable = "<!doctype html><html lang=\"en\"><meta charset=\"utf-8\"><title>Chat unavailable</title><body>Chat is not available on this site.</body></html>"
)

// FrameWidgetReader resolves the public key without trusting tenant data from the request.
type FrameWidgetReader interface {
	FrameWidget(context.Context, string) (model.Widget, error)
}

type assetManifest struct {
	Loader string `json:"loader"`
	Frame  struct {
		JS  string `json:"js"`
		CSS string `json:"css"`
	} `json:"frame"`
}

type FrameController struct {
	widgets  FrameWidgetReader
	manifest assetManifest
	assets   map[string][]byte
	page     *template.Template
}

func NewFrameController(widgets FrameWidgetReader, files fs.FS, log *slog.Logger) *FrameController {
	c := &FrameController{widgets: widgets, page: template.Must(template.New("frame").Parse(frameHTML))}
	raw, err := fs.ReadFile(files, "manifest.json")
	if err == nil {
		err = json.Unmarshal(raw, &c.manifest)
	}
	valid := err == nil && c.manifest.Loader == "loader.js" &&
		regexp.MustCompile(`^frame\.[A-Za-z0-9_-]+\.js$`).MatchString(c.manifest.Frame.JS) &&
		regexp.MustCompile(`^frame\.[A-Za-z0-9_-]+\.css$`).MatchString(c.manifest.Frame.CSS)
	if valid {
		c.assets = make(map[string][]byte)
		for _, name := range []string{c.manifest.Loader, c.manifest.Frame.JS, c.manifest.Frame.CSS} {
			data, readErr := fs.ReadFile(files, name)
			if readErr != nil || len(data) == 0 {
				valid = false
				break
			}
			c.assets[name] = data
		}
	}
	if !valid {
		c.assets = nil
		// The build is immutable for this process, so report its absence once at startup.
		log.Warn("widget assets unavailable")
	}
	return c
}

func (c *FrameController) HandleFrame(ctx *gin.Context) {
	w, err := c.widgets.FrameWidget(ctx.Request.Context(), ctx.Param("key"))
	setFrameHeaders(ctx, w.AllowedOrigins)
	if err != nil {
		if stderrors.Is(err, errors.ErrWidgetNotFound) {
			ctx.Data(http.StatusNotFound, mediaHTML, []byte(frameUnavailable))
		} else {
			httpx.Fail(ctx, err)
		}
		return
	}
	parent := ctx.Query("parentOrigin")
	if parent == "" || !slices.Contains(w.AllowedOrigins, parent) {
		ctx.Data(http.StatusForbidden, mediaHTML, []byte(frameUnavailable))
		return
	}
	if c.assets == nil {
		c.unavailable(ctx)
		return
	}
	meta, _ := json.Marshal(struct {
		Key          string `json:"key"`
		ParentOrigin string `json:"parentOrigin"`
	}{ctx.Param("key"), parent})
	var body bytes.Buffer
	// All dynamic strings pass through html/template, including JSON in the meta attribute.
	err = c.page.Execute(&body, struct{ Meta, JS, CSS, Greeting string }{string(meta), c.manifest.Frame.JS, c.manifest.Frame.CSS, w.Greeting})
	if err != nil {
		httpx.Fail(ctx, errors.ErrInternalError.WithCause(err))
		return
	}
	ctx.Data(http.StatusOK, mediaHTML, body.Bytes())
}

func setFrameHeaders(ctx *gin.Context, origins []string) {
	ancestors := "'none'"
	if len(origins) > 0 {
		ancestors = strings.Join(origins, " ")
	}
	ctx.Header(headerContentSecurityPolicy, framePolicy+ancestors+framePolicyEnd)
	ctx.Header(httpx.HeaderContentTypeOptions, httpx.ContentTypeOptionsNoSniff)
	ctx.Header(headerReferrerPolicy, referrerPolicyNone)
	ctx.Header(httpx.HeaderCacheControl, httpx.CacheControlNoStore)
}

func (c *FrameController) unavailable(ctx *gin.Context) {
	ctx.Header(httpx.HeaderCacheControl, httpx.CacheControlNoStore)
	ctx.Data(http.StatusServiceUnavailable, mediaHTML, []byte(frameUnavailable))
}

func (c *FrameController) HandleLoader(ctx *gin.Context) {
	ctx.Header(httpx.HeaderContentTypeOptions, httpx.ContentTypeOptionsNoSniff)
	if c.assets == nil {
		c.unavailable(ctx)
		return
	}
	ctx.Header(httpx.HeaderCacheControl, cacheLoader)
	ctx.Data(http.StatusOK, mediaJS, c.assets[c.manifest.Loader])
}

func (c *FrameController) HandleAsset(ctx *gin.Context) {
	ctx.Header(httpx.HeaderContentTypeOptions, httpx.ContentTypeOptionsNoSniff)
	if c.assets == nil {
		c.unavailable(ctx)
		return
	}
	name := ctx.Param("file")
	if name != c.manifest.Frame.JS && name != c.manifest.Frame.CSS {
		ctx.Status(http.StatusNotFound)
		return
	}
	media := mediaJS
	if name == c.manifest.Frame.CSS {
		media = mediaCSS
	}
	ctx.Header(httpx.HeaderCacheControl, cacheImmutable)
	ctx.Data(http.StatusOK, media, c.assets[name])
}

// Response headers only the frame documents set.
const (
	headerContentSecurityPolicy = "Content-Security-Policy"
	headerReferrerPolicy        = "Referrer-Policy"
	referrerPolicyNone          = "no-referrer"
)
