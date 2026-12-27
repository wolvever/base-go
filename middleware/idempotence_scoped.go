package middleware

import (
	"bytes"
	"errors"
	"io"
	"mime"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/wolvever/base-go/constants"
	appErrors "github.com/wolvever/base-go/errors"
	"github.com/wolvever/base-go/idempotence"
)

// IdempotenceWithStore handles JSON POST requests with a clientToken query
// parameter. The scope function identifies the caller after authentication.
// An empty scope bypasses the store. Use it on routes with buffered responses.
func IdempotenceWithStore(store *idempotence.Store, scope func(*gin.Context) string) gin.HandlerFunc {
	return func(c *gin.Context) {
		token, hasToken := c.GetQuery(constants.QueryClientToken)
		contentType, _, _ := mime.ParseMediaType(c.GetHeader(constants.HeaderContentType))
		if !hasToken || strings.TrimSpace(token) == "" || c.Request.Method != http.MethodPost || contentType != constants.ContentTypeJSON {
			c.Next()
			return
		}
		key := idempotence.Key{Scope: scope(c), Token: token}
		if key.Scope == "" {
			c.Next()
			return
		}
		body, err := c.GetRawData()
		if err != nil {
			_ = c.AbortWithError(http.StatusBadRequest, err)
			return
		}
		c.Request.Body = io.NopCloser(bytes.NewReader(body))
		fingerprint := idempotence.Fingerprint(c.Request.Method, c.Request.URL.String(), body)
		response, replay, err := store.Do(c.Request.Context(), key, fingerprint, func() (idempotence.Response, error) {
			writer := &idempotenceWriter{ResponseWriter: c.Writer}
			c.Writer = writer
			defer func() { c.Writer = writer.ResponseWriter }()
			c.Next()
			if last := c.Errors.Last(); last != nil {
				return idempotence.Response{}, last.Err
			}
			return idempotence.Response{
				Status: writer.Status(),
				Header: replayHeaders(writer.Header()),
				Body:   writer.body.Bytes(),
			}, nil
		})
		switch {
		case err != nil && c.Errors.Last() != nil:
			// ErrorHandler runs after this middleware unwinds.
			return
		case err != nil && replay:
			c.Abort()
			_ = c.Error(err)
		case errors.Is(err, idempotence.ErrMismatch):
			_ = c.AbortWithError(http.StatusForbidden, appErrors.ErrorIdempotentParameterMismatch)
		case err != nil:
			if c.Request.Context().Err() != nil {
				c.AbortWithStatus(http.StatusRequestTimeout)
				return
			}
			_ = c.AbortWithError(http.StatusInternalServerError, err)
		case replay:
			for name, values := range response.Header {
				c.Writer.Header()[name] = values
			}
			c.Abort()
			c.Writer.WriteHeader(response.Status)
			_, _ = c.Writer.Write(response.Body)
		}
	}
}

type idempotenceWriter struct {
	gin.ResponseWriter
	body bytes.Buffer
}

func (w *idempotenceWriter) Write(data []byte) (int, error) {
	n, err := w.ResponseWriter.Write(data)
	w.body.Write(data[:n])
	return n, err
}

func (w *idempotenceWriter) WriteString(data string) (int, error) {
	n, err := w.ResponseWriter.WriteString(data)
	w.body.WriteString(data[:n])
	return n, err
}

// Never replay authentication, cookies, request IDs or cross-origin headers.
func replayHeaders(h http.Header) http.Header {
	out := make(http.Header)
	for _, name := range []string{"Content-Type", "Content-Language", "ETag", "Location"} {
		if value := h.Get(name); value != "" {
			out.Set(name, value)
		}
	}
	return out
}
