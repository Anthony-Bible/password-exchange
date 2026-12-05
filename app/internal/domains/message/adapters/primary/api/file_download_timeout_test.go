package api

import (
	"bytes"
	"context"
	"encoding/base64"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/Anthony-Bible/password-exchange/app/internal/domains/message/adapters/primary/api/middleware"
	"github.com/Anthony-Bible/password-exchange/app/internal/domains/message/domain"
	"github.com/gin-gonic/gin"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

func setupFullRouterWithFiles(service *MockFileService) *gin.Engine {
	gin.SetMode(gin.TestMode)
	registry := prometheus.NewRegistry()
	return setupRouter(NewMessageAPIHandler(nil, nil, nil), middleware.NewPrometheusMetrics(registry), registry, NewFileAPIHandler(service))
}

// Downloads verify the whole file and then stream it, which reads the object
// twice, so they get their own deadline instead of the global 30s one.
func TestRouter_FileDownloadUsesDownloadDeadline(t *testing.T) {
	service := new(MockFileService)
	router := setupFullRouterWithFiles(service)

	var remaining time.Duration
	var hasDeadline bool
	service.On("DownloadFile", mock.Anything, mock.Anything).Run(func(args mock.Arguments) {
		var deadline time.Time
		deadline, hasDeadline = args.Get(0).(context.Context).Deadline()
		remaining = time.Until(deadline)
	}).Return(&domain.DownloadFileResponse{
		Filename:    "f.bin",
		ContentType: "application/octet-stream",
		Data:        io.NopCloser(bytes.NewReader([]byte("ok"))),
	}, nil).Once()

	req := httptest.NewRequest(http.MethodGet, "/api/v1/files/file-123", nil)
	req.Header.Set("X-File-Key", base64.URLEncoding.EncodeToString([]byte("k")))
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	require.Equal(t, http.StatusOK, w.Code)
	require.True(t, hasDeadline, "downloads must still be bounded")
	assert.Greater(t, remaining, 30*time.Second)
	assert.LessOrEqual(t, remaining, fileDownloadTimeout)
}

func TestRouter_OtherFileRoutesKeepGlobalDeadline(t *testing.T) {
	service := new(MockFileService)
	router := setupFullRouterWithFiles(service)

	var remaining time.Duration
	service.On("InitiateUpload", mock.Anything, mock.Anything).Run(func(args mock.Arguments) {
		deadline, ok := args.Get(0).(context.Context).Deadline()
		require.True(t, ok)
		remaining = time.Until(deadline)
	}).Return((*domain.InitiateUploadResponse)(nil), domain.ErrFileTooLarge).Once()

	req := httptest.NewRequest(http.MethodPost, "/api/v1/files/initiate",
		bytes.NewReader([]byte(`{"filename":"a.txt","contentType":"text/plain","totalSize":10,"chunkSize":10,"messageID":"msg-1"}`)))
	req.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(httptest.NewRecorder(), req)

	service.AssertExpectations(t)
	assert.Positive(t, remaining)
	assert.LessOrEqual(t, remaining, 30*time.Second)
}
