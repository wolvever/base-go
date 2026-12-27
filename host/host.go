// Package host assembles a Gin service with request IDs and JSON errors.
package host

import (
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/wolvever/base-go/errors"
	"github.com/wolvever/base-go/middleware"
)

// NewGinEngine leaves route registration and authentication to the caller.
func NewGinEngine() *gin.Engine {
	r := gin.New()
	r.Use(middleware.RequestID(), gin.Recovery(), errors.ErrorHandler())
	r.NoRoute(middleware.APINotFound())
	return r
}

// NewHTTPServer returns an unstarted server. Call Shutdown to drain requests.
func NewHTTPServer(addr string, handler http.Handler) *http.Server {
	return &http.Server{Addr: addr, Handler: handler, ReadHeaderTimeout: 5 * time.Second, IdleTimeout: time.Minute}
}
