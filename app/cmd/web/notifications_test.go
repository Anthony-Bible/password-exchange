package web

import (
	"context"
	"errors"
	"testing"

	rabbitMQAdapter "github.com/Anthony-Bible/password-exchange/app/internal/domains/message/adapters/secondary/rabbitmq"
	"github.com/Anthony-Bible/password-exchange/app/internal/domains/message/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type fakePublisher struct{ closed bool }

func (f *fakePublisher) SendMessageNotification(context.Context, domain.MessageNotificationRequest) error {
	return nil
}

func (f *fakePublisher) Close() error {
	f.closed = true
	return nil
}

func TestNewNotificationService_DisabledNeverDials(t *testing.T) {
	cfg := rabbitMQAdapter.NotificationConfig{Host: "unreachable.invalid", Port: 5672}

	svc, closeSvc, err := newNotificationService(false, cfg, func(rabbitMQAdapter.NotificationConfig) (publisher, error) {
		t.Fatal("broker was dialled with notifications disabled")
		return nil, nil
	})

	require.NoError(t, err)
	defer closeSvc()
	assert.ErrorIs(t,
		svc.SendMessageNotification(context.Background(), domain.MessageNotificationRequest{}),
		domain.ErrNotificationsDisabled,
	)
}

func TestNewNotificationService_EnabledUsesPublisherAndClosesIt(t *testing.T) {
	cfg := rabbitMQAdapter.NotificationConfig{Host: "mq", Port: 5672, QueueName: "q"}
	fake := &fakePublisher{}

	svc, closeSvc, err := newNotificationService(true, cfg, func(got rabbitMQAdapter.NotificationConfig) (publisher, error) {
		assert.Equal(t, cfg, got)
		return fake, nil
	})

	require.NoError(t, err)
	assert.Same(t, fake, svc)
	closeSvc()
	assert.True(t, fake.closed)
}

func TestNewNotificationService_EnabledPropagatesConfigError(t *testing.T) {
	configErr := errors.New("invalid broker port")

	_, _, err := newNotificationService(true, rabbitMQAdapter.NotificationConfig{},
		func(rabbitMQAdapter.NotificationConfig) (publisher, error) { return nil, configErr })

	assert.ErrorIs(t, err, configErr)
}

func TestNewNotificationService_UnreachableBrokerDoesNotStopStartup(t *testing.T) {
	cfg := rabbitMQAdapter.NotificationConfig{Host: "unreachable.invalid", Port: 5672, User: "u", Password: "p", QueueName: "q"}

	svc, closeSvc, err := newNotificationService(true, cfg, dialRabbitMQ)

	require.NoError(t, err)
	defer closeSvc()
	assert.NotNil(t, svc)
}
