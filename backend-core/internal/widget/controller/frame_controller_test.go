package controller

import (
	"bytes"
	"context"
	"encoding/json"
	"html"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/stretchr/testify/require"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/httpx"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/widget/model"
)

type frameReader struct {
	widget model.Widget
	err    error
}

func (s frameReader) FrameWidget(context.Context, string) (model.Widget, error) {
	return s.widget, s.err
}

func frameFiles() fstest.MapFS {
	return fstest.MapFS{
		"manifest.json":    {Data: []byte(`{"loader":"loader.js","frame":{"js":"frame.ABC123.js","css":"frame.DEF456.css"}}`)},
		"loader.js":        {Data: []byte("loader")},
		"frame.ABC123.js":  {Data: []byte("frame")},
		"frame.DEF456.css": {Data: []byte("css")},
		"private.js":       {Data: []byte("secret")},
	}
}

func frameRouter(reader frameReader, files fstest.MapFS, logs *bytes.Buffer) http.Handler {
	c := NewFrameController(reader, files, slog.New(slog.NewJSONHandler(logs, nil)))
	r := httpx.NewRouter(nil)
	r.GET("/widget/v1/frames/:key", c.HandleFrame)
	r.GET("/widget/loader.js", c.HandleLoader)
	r.GET("/widget/assets/:file", c.HandleAsset)
	return r
}

func TestFrameHeadersAndOrigin(t *testing.T) {
	for _, tc := range []struct {
		name      string
		origins   []string
		parent    string
		status    int
		ancestors string
	}{
		{"allowed", []string{"https://a.example", "https://b.example"}, "https://a.example", 200, "https://a.example https://b.example"},
		{"blocked", []string{"https://a.example"}, "https://evil.example", 403, "https://a.example"},
		{"empty", nil, "https://a.example", 403, "'none'"},
		{"missing", []string{"https://a.example"}, "", 403, "https://a.example"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := frameRouter(frameReader{widget: model.Widget{AllowedOrigins: tc.origins}}, frameFiles(), &bytes.Buffer{})
			rec := call(r, "GET", "/widget/v1/frames/wk_test?parentOrigin="+url.QueryEscape(tc.parent), "", nil)
			require.Equal(t, tc.status, rec.Code)
			require.Equal(t, "default-src 'none'; script-src 'self'; style-src 'self'; connect-src 'self'; img-src 'self' data:; font-src 'self'; frame-ancestors "+tc.ancestors+"; base-uri 'none'; form-action 'none'", rec.Header().Get("Content-Security-Policy"))
			require.Equal(t, "no-store", rec.Header().Get("Cache-Control"))
			require.Equal(t, "nosniff", rec.Header().Get("X-Content-Type-Options"))
			require.Equal(t, "no-referrer", rec.Header().Get("Referrer-Policy"))
			if tc.status == 200 {
				require.Contains(t, rec.Body.String(), `<script type="module" src=`)
				require.Contains(t, rec.Body.String(), `/widget/assets/frame.ABC123.js`)
				require.Contains(t, rec.Body.String(), `/widget/assets/frame.DEF456.css`)
			} else {
				require.Contains(t, rec.Body.String(), "not available on this site")
				require.NotContains(t, rec.Body.String(), "<script")
			}
		})
	}
}

func TestFrameEscapesMetadataAndGreeting(t *testing.T) {
	hostile := `https://a.example/'><script>alert("x")</script>`
	greeting := `<img src=x onerror=alert(1)>`
	r := frameRouter(frameReader{widget: model.Widget{AllowedOrigins: []string{hostile}, Greeting: greeting}}, frameFiles(), &bytes.Buffer{})
	rec := call(r, "GET", "/widget/v1/frames/wk_test?parentOrigin="+url.QueryEscape(hostile), "", nil)
	require.Equal(t, 200, rec.Code)
	require.NotContains(t, rec.Body.String(), "<script>alert")
	require.NotContains(t, rec.Body.String(), greeting)
	raw := strings.Split(strings.Split(rec.Body.String(), `name="thomas-widget" content="`)[1], `"`)[0]
	var meta map[string]string
	require.NoError(t, json.Unmarshal([]byte(html.UnescapeString(raw)), &meta))
	require.Equal(t, map[string]string{"key": "wk_test", "parentOrigin": hostile}, meta)
}

func TestFrameUnknownKey(t *testing.T) {
	r := frameRouter(frameReader{err: errors.ErrWidgetNotFound}, frameFiles(), &bytes.Buffer{})
	rec := call(r, "GET", "/widget/v1/frames/unknown?parentOrigin=https://a.example", "", nil)
	require.Equal(t, 404, rec.Code)
	require.Contains(t, rec.Header().Get("Content-Security-Policy"), "frame-ancestors 'none'")
}

func TestWidgetAssets(t *testing.T) {
	r := frameRouter(frameReader{}, frameFiles(), &bytes.Buffer{})
	for _, tc := range []struct{ path, body, media, cache string }{
		{"/widget/loader.js", "loader", "text/javascript; charset=utf-8", "public, max-age=300"},
		{"/widget/assets/frame.ABC123.js", "frame", "text/javascript; charset=utf-8", "public, max-age=31536000, immutable"},
		{"/widget/assets/frame.DEF456.css", "css", "text/css; charset=utf-8", "public, max-age=31536000, immutable"},
	} {
		rec := call(r, "GET", tc.path, "", nil)
		require.Equal(t, 200, rec.Code)
		require.Equal(t, tc.body, rec.Body.String())
		require.Equal(t, tc.media, rec.Header().Get("Content-Type"))
		require.Equal(t, tc.cache, rec.Header().Get("Cache-Control"))
		require.Equal(t, "nosniff", rec.Header().Get("X-Content-Type-Options"))
	}
	for _, name := range []string{"private.js", "manifest.json", "loader.js", "README.md", "missing.js"} {
		rec := call(r, "GET", "/widget/assets/"+name, "", nil)
		require.Equal(t, 404, rec.Code, name)
	}
}

func TestWidgetMissingBuildLogsOnce(t *testing.T) {
	for _, files := range []fstest.MapFS{{}, {"manifest.json": {Data: []byte("bad")}}, {"manifest.json": {Data: []byte(`{"loader":"loader.js","frame":{"js":"../../secret.js","css":"frame.X.css"}}`)}}} {
		var logs bytes.Buffer
		r := frameRouter(frameReader{widget: model.Widget{AllowedOrigins: []string{"https://a.example"}}}, files, &logs)
		for _, path := range []string{"/widget/loader.js", "/widget/loader.js", "/widget/assets/frame.X.js", "/widget/v1/frames/key?parentOrigin=https://a.example"} {
			rec := call(r, "GET", path, "", nil)
			require.Equal(t, 503, rec.Code)
			require.Equal(t, "no-store", rec.Header().Get("Cache-Control"))
		}
		require.Equal(t, 1, strings.Count(logs.String(), "widget assets unavailable"))
	}
}
