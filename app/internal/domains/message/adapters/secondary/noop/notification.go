// Package noop provides adapters for features that are switched off.
package noop

import (
	"context"

	"github.com/Anthony-Bible/password-exchange/app/internal/domains/message/domain"
)

// NotificationService is the NotificationServicePort used when notifications
// are disabled. It connects to nothing.
type NotificationService struct{}

// SendMessageNotification sends nothing and returns domain.ErrNotificationsDisabled.
func (NotificationService) SendMessageNotification(context.Context, domain.MessageNotificationRequest) error {
	return domain.ErrNotificationsDisabled
}
