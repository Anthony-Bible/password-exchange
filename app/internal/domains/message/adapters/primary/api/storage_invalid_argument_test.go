package api

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Anthony-Bible/password-exchange/app/internal/domains/message/adapters/primary/api/middleware"
	"github.com/Anthony-Bible/password-exchange/app/internal/domains/message/adapters/primary/api/models"
	"github.com/Anthony-Bible/password-exchange/app/internal/domains/message/adapters/secondary/grpc_clients"
	"github.com/Anthony-Bible/password-exchange/app/internal/domains/message/domain"
	"github.com/Anthony-Bible/password-exchange/app/internal/domains/message/ports/contracts"
	"github.com/Anthony-Bible/password-exchange/app/internal/shared/logging/logtest"
	database "github.com/Anthony-Bible/password-exchange/app/pkg/pb/database"
	"github.com/gin-gonic/gin"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/emptypb"
)

type fakeDBServer struct {
	database.UnimplementedDbServiceServer
	err error
}

func (f *fakeDBServer) Insert(context.Context, *database.InsertRequest) (*emptypb.Empty, error) {
	return nil, f.err
}

func (f *fakeDBServer) Select(context.Context, *database.SelectRequest) (*database.SelectResponse, error) {
	return nil, f.err
}

func (f *fakeDBServer) GetMessage(context.Context, *database.SelectRequest) (*database.SelectResponse, error) {
	return nil, f.err
}

type noopEncryptionPort struct{}

func (noopEncryptionPort) GenerateKey(context.Context, int32) ([]byte, error) {
	return make([]byte, 32), nil
}
func (noopEncryptionPort) Encrypt(_ context.Context, pt []string, _ []byte) ([]string, error) {
	return pt, nil
}
func (noopEncryptionPort) Decrypt(_ context.Context, ct []string, _ []byte) ([]string, error) {
	return ct, nil
}
func (noopEncryptionPort) GenerateID(context.Context) (string, error) { return "valid-id", nil }
func (noopEncryptionPort) HealthCheck(context.Context) error          { return nil }

type noopNotificationPort struct{}

func (noopNotificationPort) SendMessageNotification(context.Context, contracts.MessageNotificationRequest) error {
	return nil
}

type noopPasswordHasher struct{}

func (noopPasswordHasher) Hash(_ context.Context, pw string) (string, error) { return pw, nil }
func (noopPasswordHasher) Verify(context.Context, string, string) (bool, error) {
	return true, nil
}

type noopURLBuilder struct{}

func (noopURLBuilder) BuildDecryptURL(id string, _ []byte) string { return "https://example.com/" + id }
func (noopURLBuilder) BuildE2EDecryptURL(id string, _ string) string {
	return "https://example.com/" + id
}

type noopTurnstile struct{}

func (noopTurnstile) ValidateToken(context.Context, string, string) (bool, error) { return true, nil }

type noopConfig struct{}

func (noopConfig) GetDefaultMaxViewCount() int { return 5 }

type noopValidation struct{}

func (noopValidation) SanitizeEmailForLogging(s string) string { return s }

func setupStorageErrorRouter(t *testing.T, storageErr error) *gin.Engine {
	t.Helper()
	gin.SetMode(gin.TestMode)

	lis, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	srv := grpc.NewServer()
	database.RegisterDbServiceServer(srv, &fakeDBServer{err: storageErr})
	go func() { _ = srv.Serve(lis) }()
	t.Cleanup(srv.Stop)

	storageClient, err := grpc_clients.NewStorageClient(lis.Addr().String())
	require.NoError(t, err)
	t.Cleanup(func() { _ = storageClient.Close() })

	msgSvc := domain.NewMessageService(
		noopEncryptionPort{},
		storageClient,
		noopNotificationPort{},
		noopPasswordHasher{},
		noopURLBuilder{},
		noopTurnstile{},
		logtest.NewNoop(),
		noopConfig{},
		noopValidation{},
	)

	registry := prometheus.NewRegistry()
	metrics := middleware.NewPrometheusMetrics(registry)
	return setupRouter(NewMessageAPIHandler(msgSvc, noopEncryptionPort{}, storageClient), metrics, registry, nil)
}

func TestStorageInvalidArgument_SurfacesAs400EndToEnd(t *testing.T) {
	router := setupStorageErrorRouter(t, status.Error(codes.InvalidArgument, "invalid parameter"))
	validKey := base64.URLEncoding.EncodeToString(make([]byte, 32))

	cases := []struct {
		name   string
		method string
		path   string
		body   string
	}{
		{
			name:   "POST /api/v1/messages",
			method: http.MethodPost,
			path:   "/api/v1/messages",
			body:   `{"content":"hello","maxViewCount":1,"expirationHours":24}`,
		},
		{
			name:   "GET /api/v1/messages/:id",
			method: http.MethodGet,
			path:   "/api/v1/messages/valid-id",
		},
		{
			name:   "POST /api/v1/messages/:id/decrypt",
			method: http.MethodPost,
			path:   "/api/v1/messages/valid-id/decrypt",
			body:   `{"decryptionKey":"` + validKey + `"}`,
		},
		{
			name:   "POST /api/v1/messages/:id/notify",
			method: http.MethodPost,
			path:   "/api/v1/messages/valid-id/notify",
			body:   `{"shareUrl":"https://example.com/m","sender":{"name":"A","email":"a@example.com"},"recipient":{"name":"B","email":"b@example.com"},"turnstileToken":"tok"}`,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req, err := http.NewRequest(tc.method, tc.path, strings.NewReader(tc.body))
			require.NoError(t, err)
			if tc.body != "" {
				req.Header.Set("Content-Type", "application/json")
			}
			w := httptest.NewRecorder()
			router.ServeHTTP(w, req)

			assert.Equal(t, http.StatusBadRequest, w.Code, "body=%s", w.Body.String())
			var errResp models.StandardErrorResponse
			require.NoError(t, json.Unmarshal(w.Body.Bytes(), &errResp))
			assert.Equal(t, models.ErrorCodeValidationFailed, errResp.Error)
		})
	}
}

func TestStorageInternalError_Remains500EndToEnd(t *testing.T) {
	router := setupStorageErrorRouter(t, status.Error(codes.Internal, "boom"))

	req, err := http.NewRequest(http.MethodPost, "/api/v1/messages", strings.NewReader(`{"content":"hello","maxViewCount":1,"expirationHours":24}`))
	require.NoError(t, err)
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	assert.Equal(t, http.StatusInternalServerError, w.Code, "body=%s", w.Body.String())
	var errResp models.StandardErrorResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &errResp))
	assert.Equal(t, models.ErrorCodeInternalError, errResp.Error)
}
