package middleware

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/Anthony-Bible/password-exchange/app/internal/domains/message/adapters/primary/api/models"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRequestTimeoutMiddleware_WritesTimeoutWhenHandlerWroteNothing(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Use(RequestTimeoutMiddleware(time.Millisecond))
	router.GET("/slow", func(c *gin.Context) { <-c.Request.Context().Done() })

	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/slow", nil))

	assert.Equal(t, http.StatusRequestTimeout, w.Code)
	var body models.StandardErrorResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
	assert.Equal(t, models.ErrorCodeTimeout, body.Error)
}

// When the handler already wrote a response, the middleware must not append a
// second JSON body to it.
func TestRequestTimeoutMiddleware_DoesNotWriteAfterHandlerResponded(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Use(RequestTimeoutMiddleware(time.Millisecond))
	router.GET("/slow", func(c *gin.Context) {
		<-c.Request.Context().Done()
		c.JSON(http.StatusInternalServerError, gin.H{"error": "internal_error"})
	})

	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/slow", nil))

	assert.Equal(t, http.StatusInternalServerError, w.Code)
	var body map[string]any
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body), "response must be a single JSON document, got %q", w.Body.String())
}

func TestRequestTimeoutMiddlewareSkipping_SkippedRequestsKeepTheirContext(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Use(RequestTimeoutMiddlewareSkipping(time.Millisecond, func(c *gin.Context) bool {
		return c.FullPath() == "/skip"
	}))
	var skippedHasDeadline, otherHasDeadline bool
	router.GET("/skip", func(c *gin.Context) {
		_, skippedHasDeadline = c.Request.Context().Deadline()
		c.Status(http.StatusNoContent)
	})
	router.GET("/other", func(c *gin.Context) {
		_, otherHasDeadline = c.Request.Context().Deadline()
		c.Status(http.StatusNoContent)
	})

	router.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/skip", nil))
	router.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/other", nil))

	assert.False(t, skippedHasDeadline, "skipped route must not get the global deadline")
	assert.True(t, otherHasDeadline)
}
