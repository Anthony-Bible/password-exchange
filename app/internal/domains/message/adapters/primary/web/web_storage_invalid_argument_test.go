package web

import (
	"encoding/base64"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/Anthony-Bible/password-exchange/app/internal/domains/message/domain"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
)

func TestWebHandlers_MapErrInvalidStorageInputTo400(t *testing.T) {
	wrappedErr := fmt.Errorf("%w: %w", domain.ErrStorageFailed, domain.ErrInvalidStorageInput)
	validKey := base64.URLEncoding.EncodeToString(make([]byte, 32))

	t.Run("SubmitMessage", func(t *testing.T) {
		service := new(MockMessageService)
		service.On("GetDefaultMaxViewCount").Return(5)
		service.On("SubmitMessage", mock.Anything, mock.Anything).
			Return((*domain.MessageSubmissionResponse)(nil), wrappedErr)

		form := url.Values{}
		form.Set("content", "test message")
		w := postSubmitForm(t, service, form)

		assert.Equal(t, http.StatusBadRequest, w.Code, w.Body.String())
		service.AssertExpectations(t)
	})

	t.Run("DisplayDecrypted", func(t *testing.T) {
		gin.SetMode(gin.TestMode)
		service := new(MockMessageService)
		service.On("GetDefaultMaxViewCount").Return(5)
		service.On("CheckMessageAccess", mock.Anything, "valid-id").
			Return((*domain.MessageAccessInfo)(nil), wrappedErr)

		handler := NewMessageHandler(service)
		engine := gin.New()
		engine.SetHTMLTemplate(createMockTemplate())
		engine.GET("/decrypt/:uuid", handler.DisplayDecrypted)

		req, _ := http.NewRequest(http.MethodGet, "/decrypt/valid-id", nil)
		w := httptest.NewRecorder()
		engine.ServeHTTP(w, req)

		assert.Equal(t, http.StatusBadRequest, w.Code, w.Body.String())
		service.AssertExpectations(t)
	})

	t.Run("DecryptMessage", func(t *testing.T) {
		gin.SetMode(gin.TestMode)
		service := new(MockMessageService)
		service.On("GetDefaultMaxViewCount").Return(5)
		service.On("RetrieveMessage", mock.Anything, mock.Anything).
			Return((*domain.MessageRetrievalResponse)(nil), wrappedErr)

		handler := NewMessageHandler(service)
		engine := gin.New()
		engine.SetHTMLTemplate(createMockTemplate())
		engine.POST("/decrypt/:uuid/*key", handler.DecryptMessage)

		req, _ := http.NewRequest(http.MethodPost, "/decrypt/valid-id/"+validKey, strings.NewReader(""))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		w := httptest.NewRecorder()
		engine.ServeHTTP(w, req)

		assert.Equal(t, http.StatusBadRequest, w.Code, w.Body.String())
		service.AssertExpectations(t)
	})
}
