package middleware

import (
	"errors"
	appErrors "github.com/wolvever/base-go/errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/wolvever/base-go/constants"
	"github.com/wolvever/base-go/idempotence"
)

func TestIdempotenceWithStore(t *testing.T) {
	store := idempotence.NewStore(time.Minute)
	router := gin.New()
	calls := 0
	router.POST("/resource", IdempotenceWithStore(store, func(c *gin.Context) string {
		return c.GetHeader("X-Test-Caller")
	}), func(c *gin.Context) {
		calls++
		body, err := io.ReadAll(c.Request.Body)
		if err != nil || len(body) == 0 {
			t.Errorf("read handler body = %q, %v", body, err)
		}
		c.Header("Content-Type", constants.ContentTypeJSON)
		c.Header("ETag", "first")
		c.Header("Set-Cookie", "sid=test")
		c.Header("X-Request-Id", "first")
		c.Status(http.StatusCreated)
		_, _ = c.Writer.WriteString(`{"value":"%s"}`)
	})
	request := func(scope, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/resource?"+constants.QueryClientToken+"=token", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json; charset=utf-8")
		req.Header.Set("X-Test-Caller", scope)
		result := httptest.NewRecorder()
		router.ServeHTTP(result, req)
		return result
	}
	first := request("one", `{"n":1}`)
	second := request("one", `{"n":1}`)
	if first.Code != http.StatusCreated || second.Code != first.Code || second.Header().Get("Set-Cookie") != "" || second.Header().Get("X-Request-Id") != "" ||
		second.Body.String() != first.Body.String() || second.Header().Get("ETag") != "first" ||
		second.Header().Get("Content-Type") != constants.ContentTypeJSON || calls != 1 {
		t.Fatalf("replay status = %d, body = %q, headers = %v, calls = %d", second.Code, second.Body, second.Header(), calls)
	}
	if mismatch := request("one", `{"n":2}`); mismatch.Code != http.StatusForbidden || calls != 1 {
		t.Fatalf("mismatch status = %d, calls = %d", mismatch.Code, calls)
	}
	if other := request("two", `{"n":2}`); other.Code != http.StatusCreated || calls != 2 {
		t.Fatalf("other caller status = %d, calls = %d", other.Code, calls)
	}
}

func TestEmptyClientTokenBypassesReplay(t *testing.T) {
	router := gin.New()
	calls := 0
	router.POST("/", IdempotenceWithStore(idempotence.NewStore(time.Minute), func(*gin.Context) string { return "scope" }), func(c *gin.Context) { calls++; c.JSON(200, gin.H{"n": calls}) })
	for i := 0; i < 2; i++ {
		req := httptest.NewRequest("POST", "/?clientToken=", strings.NewReader("{}"))
		req.Header.Set("Content-Type", "application/json")
		router.ServeHTTP(httptest.NewRecorder(), req)
	}
	if calls != 2 {
		t.Fatalf("executions = %d", calls)
	}
}

func TestDeferredErrorIsNotCached(t *testing.T) {
	r := gin.New()
	r.Use(appErrors.ErrorHandler())
	calls := 0
	r.POST("/", IdempotenceWithStore(idempotence.NewStore(time.Minute), func(*gin.Context) string { return "caller" }), func(c *gin.Context) { calls++; _ = c.Error(errors.New("failed")) })
	for i := 0; i < 2; i++ {
		req := httptest.NewRequest("POST", "/?clientToken=abc", strings.NewReader("{}"))
		req.Header.Set("Content-Type", "application/json")
		result := httptest.NewRecorder()
		r.ServeHTTP(result, req)
		if result.Code < 400 {
			t.Fatalf("status = %d", result.Code)
		}
	}
	if calls != 2 {
		t.Fatalf("executions = %d", calls)
	}
}
