package web

import (
	noopAdapter "github.com/Anthony-Bible/password-exchange/app/internal/domains/message/adapters/secondary/noop"
	rabbitMQAdapter "github.com/Anthony-Bible/password-exchange/app/internal/domains/message/adapters/secondary/rabbitmq"
	"github.com/Anthony-Bible/password-exchange/app/internal/domains/message/ports/secondary"
)

// publisher is a notification adapter that may hold a connection.
type publisher interface {
	secondary.NotificationServicePort
	Close() error
}

// newNotificationService returns the notification adapter and its cleanup
// function. dial is only called when notifications are enabled; its error means
// the configuration is unusable, not that the broker is down.
func newNotificationService(
	enabled bool,
	cfg rabbitMQAdapter.NotificationConfig,
	dial func(rabbitMQAdapter.NotificationConfig) (publisher, error),
) (secondary.NotificationServicePort, func(), error) {
	if !enabled {
		return noopAdapter.NotificationService{}, func() {}, nil
	}
	p, err := dial(cfg)
	if err != nil {
		return nil, nil, err
	}
	return p, func() { _ = p.Close() }, nil
}

// dialRabbitMQ creates the RabbitMQ notification publisher, which connects on
// first use.
func dialRabbitMQ(cfg rabbitMQAdapter.NotificationConfig) (publisher, error) {
	p, err := rabbitMQAdapter.NewNotificationPublisher(cfg)
	if err != nil {
		return nil, err
	}
	return p, nil
}
