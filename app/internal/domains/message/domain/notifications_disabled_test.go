package domain

import (
	"context"
	"testing"
	"testing/quick"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
)

// newDisabledService builds a service with notifications disabled. Every mock
// without an expectation panics when called, so a test also asserts that no
// collaborator was touched.
func newDisabledService() (*MessageService, *mockEncryptionService, *mockStorageService, *mockURLBuilder) {
	enc, storage, notify, hasher, urls, turnstile, logger, cfg, validation := createTestMocks()
	setupTestMocks(enc, storage, notify, hasher, urls, turnstile, logger, cfg, validation)
	svc := NewMessageService(enc, storage, notify, hasher, urls, turnstile, logger, cfg, validation).
		WithNotificationsDisabled()
	return svc, enc, storage, urls
}

func TestSubmitMessage_NotificationsDisabled_RejectsEveryNotificationRequest(t *testing.T) {
	svc, _, _, _ := newDisabledService()

	property := func(content, sender, recipient, token string) bool {
		resp, err := svc.SubmitMessage(context.Background(), MessageSubmissionRequest{
			Content:          content,
			SenderEmail:      sender,
			RecipientEmail:   recipient,
			TurnstileToken:   token,
			SendNotification: true,
		})
		return resp == nil && assert.ErrorIs(t, err, ErrNotificationsDisabled)
	}

	assert.NoError(t, quick.Check(property, nil))
}

func TestSubmitMessage_NotificationsDisabled_AcceptsMessageWithoutEmail(t *testing.T) {
	svc, enc, storage, urls := newDisabledService()
	enc.On("GenerateKey", mock.Anything, int32(32)).Return([]byte("key"), nil)
	enc.On("Encrypt", mock.Anything, mock.Anything, mock.Anything).Return([]string{"cipher"}, nil)
	enc.On("GenerateID", mock.Anything).Return("id-1", nil)
	urls.On("BuildDecryptURL", "id-1", mock.Anything).Return("https://example.test/decrypt/id-1")
	storage.On("StoreMessage", mock.Anything, mock.Anything).Return(nil)

	resp, err := svc.SubmitMessage(context.Background(), MessageSubmissionRequest{Content: "secret"})

	assert.NoError(t, err)
	assert.Equal(t, "id-1", resp.MessageID)
}

func TestNotifyMessage_NotificationsDisabled_ReturnsSentinel(t *testing.T) {
	svc, _, _, _ := newDisabledService()

	err := svc.NotifyMessage(context.Background(), MessageNotifyRequest{
		MessageID:      "id-1",
		ShareURL:       "https://example.test/decrypt/id-1",
		RecipientEmail: "r@example.test",
		TurnstileToken: "token",
	})

	assert.ErrorIs(t, err, ErrNotificationsDisabled)
}
