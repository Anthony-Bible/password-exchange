package noop

import (
	"context"
	"testing"

	"github.com/Anthony-Bible/password-exchange/app/internal/domains/message/domain"
	"github.com/Anthony-Bible/password-exchange/app/internal/domains/message/ports/secondary"
	"github.com/stretchr/testify/assert"
)

var _ secondary.NotificationServicePort = NotificationService{}

func TestNotificationService_ReportsDisabled(t *testing.T) {
	err := NotificationService{}.SendMessageNotification(context.Background(), domain.MessageNotificationRequest{})

	assert.ErrorIs(t, err, domain.ErrNotificationsDisabled)
}
