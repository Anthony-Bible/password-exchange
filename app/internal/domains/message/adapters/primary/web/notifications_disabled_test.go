package web

import (
	"html/template"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
)

// emailMarkup is the markup that only makes sense when email can be sent.
var emailMarkup = []string{
	`id="enableEmail"`,
	`id="sender-section"`,
	`id="recipient-section"`,
	`id="other_email"`,
	`id="verification-section"`,
	`class="cf-turnstile"`,
}

// newServerWithRealTemplates builds a WebServer around the shipped templates.
// NewWebServer cannot be used because it loads them from /templates.
func newServerWithRealTemplates(service *MockMessageService) *WebServer {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	funcs := template.FuncMap{"sub": func(a, b int) int { return a - b }}
	router.SetHTMLTemplate(template.Must(
		template.New("").Funcs(funcs).ParseGlob("../../../../../../templates/*.html"),
	))
	return &WebServer{
		messageHandler: NewMessageHandler(service),
		messageService: service,
		router:         router,
	}
}

func serve(s *WebServer, req *http.Request) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	s.router.ServeHTTP(w, req)
	return w
}

func postForm(values url.Values) *http.Request {
	req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(values.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	return req
}

func TestHomePage_EmailControlsFollowNotificationSetting(t *testing.T) {
	for _, disabled := range []bool{false, true} {
		service := &MockMessageService{}
		service.On("GetDefaultMaxViewCount").Return(5)
		server := newServerWithRealTemplates(service)
		if disabled {
			server.WithNotificationsDisabled()
		}
		server.SetupRoutes()

		// The home page, and the home template re-rendered for a form error.
		for name, req := range map[string]*http.Request{
			"home":             httptest.NewRequest(http.MethodGet, "/", nil),
			"validation error": postForm(url.Values{"max_view_count": {"abc"}}),
		} {
			body := serve(server, req).Body.String()

			assert.Contains(t, body, `id="form_message"`, name)
			for _, markup := range emailMarkup {
				assert.Equal(t, !disabled, strings.Contains(body, markup), "%s disabled=%t %s", name, disabled, markup)
			}
		}
	}
}

func TestSubmitForm_NotificationsDisabled_RejectsEmailRequest(t *testing.T) {
	service := &MockMessageService{}
	service.On("GetDefaultMaxViewCount").Return(5)
	server := newServerWithRealTemplates(service).WithNotificationsDisabled()
	server.SetupRoutes()

	w := serve(server, postForm(url.Values{"content": {"s"}, "enableEmail": {"on"}}))

	assert.Equal(t, http.StatusBadRequest, w.Code)
	service.AssertNotCalled(t, "SubmitMessage", mock.Anything, mock.Anything)
}

func TestWithNotificationsDisabled_AppliesToAPIRoutes(t *testing.T) {
	server := newServerWithRealTemplates(&MockMessageService{}).WithNotificationsDisabled()
	server.SetupRoutes()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/messages",
		strings.NewReader(`{"content":"s","sendNotification":true}`))
	req.Header.Set("Content-Type", "application/json")

	w := serve(server, req)

	assert.Equal(t, http.StatusBadRequest, w.Code)
	assert.Contains(t, w.Body.String(), "notifications_disabled")
}

func TestAboutPage_AdvertisesRemindersOnlyWhenNotificationsEnabled(t *testing.T) {
	for _, disabled := range []bool{false, true} {
		server := newServerWithRealTemplates(&MockMessageService{})
		if disabled {
			server.WithNotificationsDisabled()
		}
		server.SetupRoutes()

		body := serve(server, httptest.NewRequest(http.MethodGet, "/about", nil)).Body.String()

		assert.Contains(t, body, "Optional passphrase protection")
		assert.Equal(t, !disabled, strings.Contains(body, "Email reminders"), "disabled=%t", disabled)
	}
}
