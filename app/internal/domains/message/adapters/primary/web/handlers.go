package web

import (
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"mime"
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/Anthony-Bible/password-exchange/app/internal/domains/message/adapters/primary/api/middleware"
	"github.com/Anthony-Bible/password-exchange/app/internal/domains/message/domain"
	"github.com/Anthony-Bible/password-exchange/app/internal/domains/message/ports/primary"
	"github.com/Anthony-Bible/password-exchange/app/internal/shared/logging"
	htmltomarkdown "github.com/JohannesKaufmann/html-to-markdown/v2"
	"github.com/gin-gonic/gin"
)

// MessageHandler handles HTTP requests for message operations
type MessageHandler struct {
	messageService primary.MessageServicePort
	// notificationsDisabled hides the email controls on the home page.
	notificationsDisabled bool
}

const (
	acceptHeaderName       = "Accept"
	markdownMediaType      = "text/markdown"
	markdownContentType    = markdownMediaType + "; charset=utf-8"
	wrongPassphraseMessage = "Wrong Passphrase/Lastname. Please try again(can be empty)"
)

// markdownBuilder produces markdown directly from handler data, bypassing the
// HTML template. Used for pages whose templates rely on JavaScript to inject
// the user-facing content, where HTML→markdown conversion would yield an
// empty shell.
type markdownBuilder func(data gin.H) string

// NewMessageHandler creates a new message handler
func NewMessageHandler(messageService primary.MessageServicePort) *MessageHandler {
	return &MessageHandler{
		messageService: messageService,
	}
}

// SubmitMessage handles POST requests to submit a new message
func (h *MessageHandler) SubmitMessage(c *gin.Context) {
	ctx := c.Request.Context()

	logging.Info().Msg("Processing message submission request")

	if h.notificationsDisabled && c.PostForm("enableEmail") != "" {
		h.renderErrorWithField(c, "Email notifications are disabled on this server", "Email")
		return
	}

	// Parse max view count
	maxViewCount := 0
	if maxViewCountStr := c.PostForm("max_view_count"); maxViewCountStr != "" {
		parsed, err := strconv.Atoi(maxViewCountStr)
		if err != nil {
			logging.Error().Err(err).Str("value", maxViewCountStr).Msg("Invalid max view count format")
			h.renderErrorWithField(c, "Invalid max view count: must be a number", "max_view_count")
			return
		}
		if parsed < 1 || parsed > domain.AbsoluteMaxViewCount {
			logging.Error().Int("value", parsed).Msg("Max view count out of range")
			h.renderErrorWithField(
				c,
				fmt.Sprintf("Max view count must be between 1 and %d", domain.AbsoluteMaxViewCount),
				"max_view_count",
			)
			return
		}
		maxViewCount = parsed
	}

	// Parse expiration (value + unit → hours)
	expirationHours := 0
	if expirationValueStr := c.PostForm("expiration_value"); expirationValueStr != "" {
		parsedValue, err := strconv.Atoi(expirationValueStr)
		if err != nil {
			logging.Error().Err(err).Str("value", expirationValueStr).Msg("Invalid expiration value format")
			h.renderErrorWithField(c, "Invalid expiration value: must be a number", "expiration_value")
			return
		}
		unit := c.PostForm("expiration_unit")
		switch unit {
		case "days":
			if parsedValue > domain.MaxExpirationHours/24 {
				logging.Error().Int("days", parsedValue).Msg("Expiration out of range for days unit")
				h.renderErrorWithField(
					c,
					fmt.Sprintf("Expiration must be between 1 hour and %d days", domain.MaxExpirationHours/24),
					"expiration_value",
				)
				return
			}
			expirationHours = parsedValue * 24
		case "hours", "":
			expirationHours = parsedValue
		default:
			logging.Error().Str("unit", unit).Msg("Invalid expiration unit")
			h.renderErrorWithField(c, "Invalid expiration unit: must be 'hours' or 'days'", "expiration_value")
			return
		}
		if expirationHours < domain.MinExpirationHours || expirationHours > domain.MaxExpirationHours {
			logging.Error().Int("hours", expirationHours).Msg("Expiration out of range")
			h.renderErrorWithField(
				c,
				fmt.Sprintf("Expiration must be between 1 hour and %d days", domain.MaxExpirationHours/24),
				"expiration_value",
			)
			return
		}
	}

	// Extract form data
	req := domain.MessageSubmissionRequest{
		Content:        c.PostForm("content"),
		SenderName:     c.PostForm("firstname"),
		SenderEmail:    c.PostForm("email"),
		RecipientName:  c.PostForm("other_firstname"),
		RecipientEmail: c.PostForm("other_email"),
		Passphrase:     c.PostForm("other_lastname"),
		AdditionalInfo: c.PostForm("other_information"),
		Captcha:        c.PostForm("h-captcha-response"),
		SendNotification: c.PostForm("enableEmail") != "" &&
			webAntiSpamCheck(c.PostForm("questionId"), c.PostForm("color")),
		MaxViewCount:    maxViewCount,
		ExpirationHours: expirationHours,
	}

	for field, v := range map[string]string{
		"firstname": req.SenderName, "email": req.SenderEmail,
		"other_firstname": req.RecipientName, "other_email": req.RecipientEmail,
		"other_lastname": req.Passphrase, "other_information": req.AdditionalInfo,
	} {
		if !middleware.IsStorageSafe(v) || (field == "other_email" && utf8.RuneCountInString(v) > 255) {
			h.renderErrorWithField(c, "Invalid input for "+field, field)
			return
		}
	}

	// Submit the message
	response, err := h.messageService.SubmitMessage(ctx, req)
	if err != nil {
		logging.Error().Err(err).Msg("Failed to submit message")
		if errors.Is(err, domain.ErrInvalidStorageInput) {
			h.renderErrorWithField(c, "Invalid message input", "general")
			return
		}
		h.renderError(c, "Failed to submit message", err)
		return
	}

	// Web request - redirect to confirmation page
	c.Redirect(http.StatusSeeOther, "/confirmation?content="+response.DecryptURL)

	logging.Info().Str("messageId", response.MessageID).Msg("Message submitted successfully")
}

// DisplayDecrypted handles GET requests to display the decryption page
func (h *MessageHandler) DisplayDecrypted(c *gin.Context) {
	ctx := c.Request.Context()
	messageID := c.Param("uuid")
	if !middleware.IsStorageSafe(messageID) {
		h.render404(c)
		return
	}

	logging.Debug().Str("messageId", messageID).Msg("Checking message access")

	// Check if message exists and requires passphrase
	accessInfo, err := h.messageService.CheckMessageAccess(ctx, messageID)
	if err != nil {
		logging.Error().Err(err).Str("messageId", messageID).Msg("Failed to check message access")
		if errors.Is(err, domain.ErrInvalidStorageInput) {
			h.renderErrorWithField(c, "Invalid message ID", "general")
			return
		}
		h.render404(c)
		return
	}

	if !accessInfo.Exists {
		logging.Warn().Str("messageId", messageID).Msg("Message not found")
		h.render404(c)
		return
	}

	// Render decryption page
	data := gin.H{
		"Title":       "passwordExchange Decrypted",
		"HasPassword": accessInfo.RequiresPassphrase,
	}

	h.renderHTMLOrMarkdown(c, http.StatusOK, "decryption.html", data, displayDecryptedMarkdown)
}

// DecryptMessage handles POST requests to decrypt a message with passphrase
func (h *MessageHandler) DecryptMessage(c *gin.Context) {
	ctx := c.Request.Context()
	messageID := c.Param("uuid")
	if !middleware.IsStorageSafe(messageID) {
		h.render404(c)
		return
	}
	keyParam := c.Param("key")
	passphrase := c.PostForm("passphrase")

	logging.Debug().Str("messageId", messageID).Msg("Processing message decryption")

	// Decode the encryption key
	if strings.HasPrefix(keyParam, "/") {
		keyParam = keyParam[1:] // Remove leading slash
	}

	decryptionKey, err := base64.URLEncoding.DecodeString(keyParam)
	if err != nil {
		logging.Error().Err(err).Str("messageId", messageID).Msg("Failed to decode encryption key")
		h.renderError(c, "Invalid decryption key", err)
		return
	}

	// Create retrieval request
	req := domain.MessageRetrievalRequest{
		MessageID:     messageID,
		DecryptionKey: decryptionKey,
		Passphrase:    passphrase,
	}

	// Retrieve and decrypt the message
	response, err := h.messageService.RetrieveMessage(ctx, req)
	if err != nil {
		logging.Error().Err(err).Str("messageId", messageID).Msg("Failed to retrieve message")

		// Check if it's a passphrase error
		if err == domain.ErrInvalidPassphrase {
			data := gin.H{
				"Title":            "passwordExchange Decrypted",
				"DecryptedMessage": wrongPassphraseMessage,
				"WrongPassphrase":  true,
			}
			h.renderHTMLOrMarkdown(c, http.StatusOK, "decryption.html", data, decryptMessageMarkdown)
			return
		}
		if errors.Is(err, domain.ErrInvalidStorageInput) {
			h.renderErrorWithField(c, "Invalid message ID", "general")
			return
		}

		h.render404(c)
		return
	}

	// Render the decrypted message
	data := gin.H{
		"Title":            "passwordExchange Decrypted",
		"DecryptedMessage": response.Content,
		"ViewCount":        response.ViewCount,
		"MaxViewCount":     response.MaxViewCount,
	}

	h.renderHTMLOrMarkdown(c, http.StatusOK, "decryption.html", data, decryptMessageMarkdown)
	logging.Debug().Str("messageId", messageID).Msg("Message decrypted and displayed successfully")
}

// Static page handlers
func (h *MessageHandler) Home(c *gin.Context) {
	c.Writer.Header().Add("Link", `</.well-known/api-catalog>; rel="api-catalog"`)
	c.Writer.Header().Add("Link", `</api/v1/docs/index.html>; rel="service-doc"`)
	data := gin.H{
		"Title":                 "Password Exchange",
		"DefaultMaxViewCount":   h.messageService.GetDefaultMaxViewCount(),
		"NotificationsDisabled": h.notificationsDisabled,
	}
	h.renderHTMLOrMarkdown(c, http.StatusOK, "home.html", data, nil)
}

func (h *MessageHandler) About(c *gin.Context) {
	data := gin.H{
		"Title":                 "About - Password Exchange",
		"NotificationsDisabled": h.notificationsDisabled,
	}
	h.renderHTMLOrMarkdown(c, http.StatusOK, "about.html", data, nil)
}

func (h *MessageHandler) Confirmation(c *gin.Context) {
	content := c.Query("content")
	data := gin.H{
		"Title":               "passwordExchange",
		"Url":                 content,
		"DefaultMaxViewCount": h.messageService.GetDefaultMaxViewCount(),
	}
	h.renderHTMLOrMarkdown(c, http.StatusOK, "confirmation.html", data, nil)
}

// FileDownload serves the file download page for a given fileID. The page
// reads the decryption key from the URL fragment client-side and calls the
// file API to fetch and save the decrypted file.
func (h *MessageHandler) FileDownload(c *gin.Context) {
	data := gin.H{
		"Title": "Download File - Password Exchange",
	}
	h.renderHTMLOrMarkdown(c, http.StatusOK, "file-download.html", data, nil)
}

func (h *MessageHandler) NotFound(c *gin.Context) {
	h.render404(c)
}

// Helper methods
func (h *MessageHandler) renderError(c *gin.Context, message string, err error) {
	logging.Error().Err(err).Str("message", message).Msg("Rendering error page")

	data := gin.H{
		"Title":                 "Error - Password Exchange",
		"Errors":                map[string]string{"general": message},
		"DefaultMaxViewCount":   h.messageService.GetDefaultMaxViewCount(),
		"NotificationsDisabled": h.notificationsDisabled,
	}

	h.renderHTMLOrMarkdown(c, http.StatusInternalServerError, "home.html", data, nil)
}

func (h *MessageHandler) renderErrorWithField(c *gin.Context, message string, field string) {
	logging.Error().Str("message", message).Str("field", field).Msg("Rendering validation error page")

	data := gin.H{
		"Title":                 "Password Exchange",
		"Errors":                map[string]string{field: message},
		"DefaultMaxViewCount":   h.messageService.GetDefaultMaxViewCount(),
		"NotificationsDisabled": h.notificationsDisabled,
	}

	h.renderHTMLOrMarkdown(c, http.StatusBadRequest, "home.html", data, nil)
}

func (h *MessageHandler) render404(c *gin.Context) {
	data := gin.H{
		"Title": "Not Found - Password Exchange",
	}
	h.renderHTMLOrMarkdown(c, http.StatusNotFound, "404.html", data, nil)
}

func (h *MessageHandler) renderHTMLOrMarkdown(
	c *gin.Context,
	statusCode int,
	templateName string,
	data gin.H,
	mdBuilder markdownBuilder,
) {
	c.Writer.Header().Add("Vary", acceptHeaderName)

	if !wantsMarkdown(c) {
		c.HTML(statusCode, templateName, data)
		return
	}

	// Pages whose templates rely on JavaScript to inject content provide a
	// direct builder so we don't ship an empty HTML shell as markdown.
	if mdBuilder != nil {
		c.Data(statusCode, markdownContentType, []byte(mdBuilder(data)))
		return
	}

	html, capturedStatus := renderTemplateToString(c, statusCode, templateName, data)
	md, err := htmltomarkdown.ConvertString(html)
	if err != nil {
		logging.Error().Err(err).Str("template", templateName).Msg("html→markdown conversion failed")
		c.Data(http.StatusInternalServerError, markdownContentType, []byte("# Conversion error\n"))
		return
	}
	c.Data(capturedStatus, markdownContentType, []byte(md))
}

// renderTemplateToString runs gin's HTML pipeline (c.HTML) but redirects the
// template output and any headers it sets into a buffer, so nothing reaches
// the real socket. Status comes back as a separate value because gin's
// WriteHeader is intercepted.
func renderTemplateToString(c *gin.Context, statusCode int, templateName string, data gin.H) (string, int) {
	original := c.Writer
	w := &bufferingWriter{
		ResponseWriter: original,
		header:         http.Header{},
		status:         statusCode,
	}
	c.Writer = w
	defer func() { c.Writer = original }()

	c.HTML(statusCode, templateName, data)
	return w.body.String(), w.status
}

// bufferingWriter intercepts the body, headers, and status that gin's HTML
// renderer would write, keeping them in-process. It embeds the real
// gin.ResponseWriter only to satisfy the interface; the methods that could
// touch the underlying socket (Write, Header, WriteHeader) are all overridden,
// and the renderer never calls the streaming methods (Flush/Hijack/Pusher/...)
// that remain promoted.
type bufferingWriter struct {
	gin.ResponseWriter
	body   bytes.Buffer
	header http.Header
	status int
}

func (w *bufferingWriter) Header() http.Header               { return w.header }
func (w *bufferingWriter) Write(b []byte) (int, error)       { return w.body.Write(b) }
func (w *bufferingWriter) WriteString(s string) (int, error) { return w.body.WriteString(s) }
func (w *bufferingWriter) WriteHeader(code int)              { w.status = code }
func (w *bufferingWriter) WriteHeaderNow()                   {}
func (w *bufferingWriter) Status() int                       { return w.status }
func (w *bufferingWriter) Size() int                         { return w.body.Len() }
func (w *bufferingWriter) Written() bool                     { return w.body.Len() > 0 }

// displayDecryptedMarkdown emits markdown for the GET /decrypt page. The HTML
// template is a JavaScript shell — the secret is only populated client-side —
// so we explain the situation and point agents to the POST flow.
func displayDecryptedMarkdown(data gin.H) string {
	requires, _ := data["HasPassword"].(bool)
	var b strings.Builder
	b.WriteString("# Decrypt Message\n\n")
	b.WriteString("This page is rendered by JavaScript in a browser. ")
	b.WriteString("To retrieve the message programmatically, POST to this URL ")
	b.WriteString("with `Accept: text/markdown` and form field `passphrase` ")
	b.WriteString("(may be empty if no passphrase was set).\n\n")
	fmt.Fprintf(&b, "- requires_passphrase: %t\n", requires)
	return b.String()
}

// decryptMessageMarkdown emits markdown for the POST /decrypt response,
// covering both the success path and the wrong-passphrase case.
func decryptMessageMarkdown(data gin.H) string {
	if wrong, _ := data["WrongPassphrase"].(bool); wrong {
		return "# Decryption failed\n\nWrong passphrase. Please try again (may be empty).\n"
	}
	msg, _ := data["DecryptedMessage"].(string)
	if msg == "" {
		return "# Decrypted message\n\n(empty)\n"
	}
	fence := pickFence(msg)
	var b strings.Builder
	b.WriteString("# Decrypted message\n\n")
	b.WriteString(fence)
	b.WriteByte('\n')
	b.WriteString(msg)
	if !strings.HasSuffix(msg, "\n") {
		b.WriteByte('\n')
	}
	b.WriteString(fence)
	b.WriteByte('\n')
	if vc, ok := data["ViewCount"].(int); ok {
		mvc, _ := data["MaxViewCount"].(int)
		fmt.Fprintf(&b, "\n- view_count: %d\n- max_view_count: %d\n", vc, mvc)
	}
	return b.String()
}

// pickFence returns a backtick run long enough to safely fence content
// containing any number of consecutive backticks.
func pickFence(content string) string {
	longest, run := 0, 0
	for _, r := range content {
		if r == '`' {
			run++
			if run > longest {
				longest = run
			}
		} else {
			run = 0
		}
	}
	length := longest + 1
	if length < 3 {
		length = 3
	}
	return strings.Repeat("`", length)
}

// wantsMarkdown negotiates Accept preferences and serves markdown only when
// markdown has positive quality and is at least as preferred as HTML. The
// Accept header is parsed once and both qualities are extracted in a single
// pass.
func wantsMarkdown(c *gin.Context) bool {
	acceptHeader := strings.TrimSpace(c.GetHeader(acceptHeaderName))
	if acceptHeader == "" {
		return false
	}

	mdQ := -1.0
	htmlExactQ, textWildcardQ, anyWildcardQ := -1.0, -1.0, -1.0
	for _, entry := range strings.Split(acceptHeader, ",") {
		mediaType, params, err := mime.ParseMediaType(strings.TrimSpace(entry))
		if err != nil {
			continue
		}
		q, ok := parseQuality(params)
		if !ok {
			continue
		}
		switch {
		case strings.EqualFold(mediaType, markdownMediaType):
			if q > mdQ {
				mdQ = q
			}
		case strings.EqualFold(mediaType, "text/html"):
			if q > htmlExactQ {
				htmlExactQ = q
			}
		case strings.EqualFold(mediaType, "text/*"):
			if q > textWildcardQ {
				textWildcardQ = q
			}
		case mediaType == "*/*":
			if q > anyWildcardQ {
				anyWildcardQ = q
			}
		}
	}

	if mdQ <= 0 {
		return false
	}

	// Derive the effective HTML quality from the most-specific match available.
	// Absence of any HTML-compatible media range is treated as quality 0 — the
	// client expressed no preference for HTML, so it should not outrank markdown.
	htmlQ := 0.0
	switch {
	case htmlExactQ >= 0:
		htmlQ = htmlExactQ
	case textWildcardQ >= 0:
		htmlQ = textWildcardQ
	case anyWildcardQ >= 0:
		htmlQ = anyWildcardQ
	}
	return mdQ >= htmlQ
}

// parseQuality parses the q parameter and returns the RFC default of 1 when q is omitted.
func parseQuality(params map[string]string) (float64, bool) {
	qValue, ok := params["q"]
	if !ok {
		return 1, true
	}

	q, err := strconv.ParseFloat(strings.TrimSpace(qValue), 64)
	if err != nil || q < 0 || q > 1 {
		return 0, false
	}

	return q, true
}

// webAntiSpamCheck validates antispam answer for web form (converts string questionId to int)
func webAntiSpamCheck(questionIDStr, answer string) bool {
	if questionIDStr == "" || answer == "" {
		return false
	}

	questionID, err := strconv.Atoi(questionIDStr)
	if err != nil {
		return false
	}

	return middleware.IsValidAntiSpamAnswer(&questionID, answer)
}
