package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Anthony-Bible/password-exchange/app/internal/domains/message/adapters/primary/api/models"
	"github.com/Anthony-Bible/password-exchange/app/internal/domains/message/domain"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

func serveJSON(handler gin.HandlerFunc, method, body string) *httptest.ResponseRecorder {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Handle(method, "/messages/:id", handler)
	req := httptest.NewRequest(method, "/messages/abc123", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	return w
}

func assertNotificationsDisabled(t *testing.T, w *httptest.ResponseRecorder) {
	t.Helper()
	assert.Equal(t, http.StatusBadRequest, w.Code)
	var body models.StandardErrorResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
	// The literal is the public contract that API clients match on.
	assert.Equal(t, "notifications_disabled", body.Error)
}

func TestSubmitMessage_NotificationsDisabled(t *testing.T) {
	bodies := map[string]string{
		"complete request":   `{"content":"s","sendNotification":true,"sender":{"name":"a","email":"a@example.test"},"recipient":{"name":"b","email":"b@example.test"},"antiSpamAnswer":"blue","questionId":0}`,
		"incomplete request": `{"content":"s","sendNotification":true}`,
	}
	for name, body := range bodies {
		t.Run(name, func(t *testing.T) {
			service := &MockMessageService{}
			handler := NewMessageAPIHandler(service, nil, nil).WithNotificationsDisabled()

			w := serveJSON(handler.SubmitMessage, http.MethodPost, body)

			assertNotificationsDisabled(t, w)
			service.AssertNotCalled(t, "SubmitMessage", mock.Anything, mock.Anything)
		})
	}
}

func TestSubmitMessage_NotificationsDisabled_WithoutEmailSucceeds(t *testing.T) {
	service := &MockMessageService{}
	service.On("SubmitMessage", mock.Anything, mock.Anything).
		Return(&domain.MessageSubmissionResponse{MessageID: "id-1", Success: true}, nil)
	handler := NewMessageAPIHandler(service, nil, nil).WithNotificationsDisabled()

	w := serveJSON(handler.SubmitMessage, http.MethodPost, `{"content":"s","sendNotification":false}`)

	assert.Equal(t, http.StatusCreated, w.Code)
}

func TestNotifyMessage_MapsDisabledSentinelTo400(t *testing.T) {
	service := &MockMessageService{}
	service.On("NotifyMessage", mock.Anything, mock.Anything).Return(domain.ErrNotificationsDisabled)
	handler := NewMessageAPIHandler(service, nil, nil)

	w := serveJSON(handler.NotifyMessage, http.MethodPost, `{"shareUrl":"https://example.test/x"}`)

	assertNotificationsDisabled(t, w)
}

func TestAPIInfo_ReportsEmailFeatures(t *testing.T) {
	for name, tt := range map[string]struct {
		handler *MessageAPIHandler
		want    bool
	}{
		"default":  {NewMessageAPIHandler(&MockMessageService{}, nil, nil), true},
		"disabled": {NewMessageAPIHandler(&MockMessageService{}, nil, nil).WithNotificationsDisabled(), false},
	} {
		t.Run(name, func(t *testing.T) {
			w := serveJSON(tt.handler.APIInfo, http.MethodGet, "")

			var body models.APIInfoResponse
			require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
			assert.Equal(t, tt.want, body.Features["emailNotifications"])
			assert.Equal(t, tt.want, body.Features["emailReminders"])
		})
	}
}
