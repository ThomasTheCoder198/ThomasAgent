package main

import (
	"net/http"

	"github.com/gin-gonic/gin"

	membermiddleware "github.com/thomasthecoder198/thomastheragx/backend-core/internal/membership/middleware"
)

// labeledRoutes registers routes on a group only through the label registry: every handler gets its permission label
// and Enforce, and there is no way to mount an unlabeled route from here.
type labeledRoutes struct {
	group  *gin.RouterGroup
	labels *membermiddleware.LabelRegistry
	// observe, when set, wraps every handler before it is mounted. Only the route tests set it, to count handler runs
	// and prove a refused request never reached one; production leaves it nil.
	observe func(method, path string, handler gin.HandlerFunc) gin.HandlerFunc
}

func (r labeledRoutes) handle(method, path string, label membermiddleware.Label, handler gin.HandlerFunc) {
	if r.observe != nil {
		handler = r.observe(method, path, handler)
	}
	r.labels.Register(r.group, method, path, label, handler)
}

func (r labeledRoutes) GET(path string, label membermiddleware.Label, h gin.HandlerFunc) {
	r.handle(http.MethodGet, path, label, h)
}

func (r labeledRoutes) POST(path string, label membermiddleware.Label, h gin.HandlerFunc) {
	r.handle(http.MethodPost, path, label, h)
}

func (r labeledRoutes) PUT(path string, label membermiddleware.Label, h gin.HandlerFunc) {
	r.handle(http.MethodPut, path, label, h)
}

func (r labeledRoutes) PATCH(path string, label membermiddleware.Label, h gin.HandlerFunc) {
	r.handle(http.MethodPatch, path, label, h)
}

func (r labeledRoutes) DELETE(path string, label membermiddleware.Label, h gin.HandlerFunc) {
	r.handle(http.MethodDelete, path, label, h)
}
