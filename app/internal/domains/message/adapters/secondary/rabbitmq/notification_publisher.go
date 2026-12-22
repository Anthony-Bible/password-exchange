package rabbitmq

import (
	"context"
	"errors"
	"fmt"
	"net"
	"sync"
	"time"

	"github.com/Anthony-Bible/password-exchange/app/internal/domains/message/domain"
	"github.com/Anthony-Bible/password-exchange/app/internal/shared/amqpurl"
	"github.com/Anthony-Bible/password-exchange/app/internal/shared/logging"
	messagepb "github.com/Anthony-Bible/password-exchange/app/pkg/pb/message"
	"github.com/Anthony-Bible/password-exchange/app/pkg/validation"
	amqp "github.com/rabbitmq/amqp091-go"
	"google.golang.org/protobuf/proto"
)

// notificationPublishTimeout bounds a whole send: waiting for other senders,
// connecting if needed, declaring the queue and publishing.
const notificationPublishTimeout = 2 * time.Second

// reusedLinkTimeout bounds the queue declare on an already open link, leaving
// time within the send to replace one that has silently died.
const reusedLinkTimeout = notificationPublishTimeout / 4

// closeTimeout bounds the closing handshake with the broker on shutdown.
const closeTimeout = 2 * time.Second

var errPublisherClosed = errors.New("notification publisher is closed")

// amqpChannel is the subset of *amqp.Channel methods used by NotificationPublisher.
// Defined here so tests can inject a stub without a live broker.
type amqpChannel interface {
	QueueDeclare(name string, durable, autoDelete, exclusive, noWait bool, args amqp.Table) (amqp.Queue, error)
	PublishWithContext(ctx context.Context, exchange, key string, mandatory, immediate bool, msg amqp.Publishing) error
	IsClosed() bool
	Close() error
}

// amqpConnection is the subset of *amqp.Connection methods used by NotificationPublisher.
type amqpConnection interface {
	IsClosed() bool
	Close() error
}

// brokerLink is one established connection and its channel.
type brokerLink struct {
	connection amqpConnection
	channel    amqpChannel
	// interrupt closes the underlying socket, which unblocks any pending
	// operation. The amqp library's channel operations ignore contexts.
	interrupt func()
}

// NotificationPublisher implements the NotificationServicePort using RabbitMQ.
// It connects on first use and replaces the connection after a failure, so the
// broker need not be reachable when the process starts. It is safe for
// concurrent use.
type NotificationPublisher struct {
	queueName string
	connect   func(ctx context.Context) (brokerLink, error)

	// turn serialises access to the fields below. It is a channel rather than a
	// mutex so that a waiting sender can give up when its context ends.
	turnOnce   sync.Once
	turn       chan struct{}
	connection amqpConnection
	channel    amqpChannel
	interrupt  func()
	closed     bool
}

// NotificationConfig holds RabbitMQ connection configuration
type NotificationConfig struct {
	Host      string
	Port      int
	User      string
	Password  string
	QueueName string
}

// NewNotificationPublisher creates a RabbitMQ notification publisher. It does
// not contact the broker; it fails only if the configuration cannot work.
func NewNotificationPublisher(config NotificationConfig) (*NotificationPublisher, error) {
	rabbitURL, err := amqpurl.Build(config.User, config.Password, config.Host, config.Port)
	if err != nil {
		return nil, err
	}
	return &NotificationPublisher{
		queueName: config.QueueName,
		connect: func(ctx context.Context) (brokerLink, error) {
			link, err := dialBroker(ctx, rabbitURL)
			if err != nil {
				return brokerLink{}, err
			}
			logging.Info().Str("host", config.Host).Int("port", config.Port).Msg("Connected to RabbitMQ")
			return link, nil
		},
	}, nil
}

// dialBroker connects and opens a channel, giving up when ctx ends.
func dialBroker(ctx context.Context, rabbitURL string) (brokerLink, error) {
	var socket net.Conn
	stop := func() bool { return true }
	defer func() { stop() }()

	conn, err := amqp.DialConfig(rabbitURL, amqp.Config{
		Heartbeat: 10 * time.Second,
		Locale:    "en_US",
		Dial: func(network, addr string) (net.Conn, error) {
			c, err := (&net.Dialer{}).DialContext(ctx, network, addr)
			if err != nil {
				return nil, err
			}
			socket = c
			// Covers the AMQP handshake; the library clears it once open.
			if deadline, ok := ctx.Deadline(); ok {
				if err := c.SetDeadline(deadline); err != nil {
					c.Close()
					return nil, err
				}
			}
			stop = context.AfterFunc(ctx, func() { c.Close() })
			return c, nil
		},
	})
	if err != nil {
		return brokerLink{}, fmt.Errorf("failed to connect to RabbitMQ: %w", err)
	}

	ch, err := conn.Channel()
	if err != nil {
		socket.Close()
		return brokerLink{}, fmt.Errorf("failed to open RabbitMQ channel: %w", err)
	}

	return brokerLink{connection: conn, channel: ch, interrupt: func() { socket.Close() }}, nil
}

// lock waits for exclusive use of the connection, or for ctx to end.
func (p *NotificationPublisher) lock(ctx context.Context) error {
	p.turnOnce.Do(func() { p.turn = make(chan struct{}, 1) })
	select {
	case p.turn <- struct{}{}:
		return nil
	case <-ctx.Done():
		return fmt.Errorf("timed out waiting for the RabbitMQ publisher: %w", ctx.Err())
	}
}

func (p *NotificationPublisher) unlock() { <-p.turn }

// drop discards the current link. The caller holds the lock.
func (p *NotificationPublisher) drop() {
	if p.interrupt != nil {
		p.interrupt()
	}
	if p.channel != nil {
		p.channel.Close()
	}
	if p.connection != nil {
		p.connection.Close()
	}
	p.channel, p.connection, p.interrupt = nil, nil, nil
}

// publish sends body to the queue, connecting first if there is no usable link.
// The caller holds the lock.
func (p *NotificationPublisher) publish(ctx context.Context, body []byte) error {
	if p.channel != nil && (p.channel.IsClosed() || p.connection.IsClosed()) {
		p.drop()
	}

	// A reused link may have died unnoticed, so it gets one replacement. That
	// is decided at QueueDeclare, before anything is sent, so no duplicates.
	reused := p.channel != nil
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		if p.channel == nil {
			link, err := p.connect(ctx)
			if err != nil {
				return withDeadline(ctx, err)
			}
			p.connection, p.channel, p.interrupt = link.connection, link.channel, link.interrupt
		}

		declared, err := p.declareAndPublish(ctx, body, reused)
		if err == nil {
			return nil
		}
		p.drop()
		if declared || !reused || p.connect == nil || ctx.Err() != nil {
			return withDeadline(ctx, err)
		}
		reused = false
	}
}

// withDeadline names the expired context in err. Without it the error only shows
// the closed socket that expiry caused.
func withDeadline(ctx context.Context, err error) error {
	if ctx.Err() == nil {
		return err
	}
	return fmt.Errorf("RabbitMQ send gave up: %w: %w", ctx.Err(), err)
}

// declareAndPublish reports whether the queue was declared, i.e. whether a
// failure happened at or after the publish.
func (p *NotificationPublisher) declareAndPublish(ctx context.Context, body []byte, reused bool) (bool, error) {
	if p.interrupt != nil {
		stop := context.AfterFunc(ctx, p.interrupt)
		defer stop()
	}

	if err := p.declare(ctx, reused); err != nil {
		return false, fmt.Errorf("failed to declare queue: %w", err)
	}

	if err := p.channel.PublishWithContext(ctx,
		"",          // exchange
		p.queueName, // routing key
		false,       // mandatory
		false,       // immediate
		amqp.Publishing{
			DeliveryMode: amqp.Persistent,
			ContentType:  "application/protobuf",
			Body:         body,
		}); err != nil {
		return true, fmt.Errorf("failed to publish notification message: %w", err)
	}
	return true, nil
}

// declare ensures the queue exists. It runs on every send so the queue comes back
// after a broker restart.
func (p *NotificationPublisher) declare(ctx context.Context, reused bool) error {
	if reused && p.interrupt != nil {
		probeCtx, cancel := context.WithTimeout(ctx, reusedLinkTimeout)
		defer cancel()
		stop := context.AfterFunc(probeCtx, p.interrupt)
		defer stop() // runs before cancel, so success does not interrupt
	}
	_, err := p.channel.QueueDeclare(
		p.queueName, // name
		true,        // durable
		false,       // delete when unused
		false,       // exclusive
		false,       // no-wait
		nil,         // arguments
	)
	return err
}

// SendMessageNotification sends a notification about a new message
func (p *NotificationPublisher) SendMessageNotification(ctx context.Context, req domain.MessageNotificationRequest) error {
	logging.Debug().Str("recipientEmail", validation.SanitizeEmailForLogging(req.RecipientEmail)).Msg("Sending message notification")

	// Create protobuf message
	pbMsg := &messagepb.Message{
		Email:          req.SenderEmail,
		FirstName:      req.SenderName,
		OtherFirstName: req.RecipientName,
		OtherEmail:     req.RecipientEmail,
		Content:        fmt.Sprintf("Please click this link to get your encrypted message\n<a href=\"%s\">here</a>", req.MessageURL),
		Url:            req.MessageURL,
		Hidden:         req.AdditionalInfo,
	}

	// Marshal the message
	data, err := proto.Marshal(pbMsg)
	if err != nil {
		logging.Error().Err(err).Msg("Failed to marshal notification message")
		return fmt.Errorf("failed to marshal notification message: %w", err)
	}

	// Create context with timeout
	publishCtx, cancel := context.WithTimeout(ctx, notificationPublishTimeout)
	defer cancel()

	err = p.lock(publishCtx)
	if err == nil {
		defer p.unlock()
		if p.closed {
			err = errPublisherClosed
		} else {
			err = p.publish(publishCtx, data)
		}
	}
	if err != nil {
		logging.Error().Err(err).Str("recipientEmail", validation.SanitizeEmailForLogging(req.RecipientEmail)).Str("queue", p.queueName).Msg("Failed to publish notification message")
		return err
	}

	logging.Info().Str("recipientEmail", validation.SanitizeEmailForLogging(req.RecipientEmail)).Str("queue", p.queueName).Msg("Notification message published successfully")
	return nil
}

// Close closes the RabbitMQ connection. Later sends fail.
func (p *NotificationPublisher) Close() error {
	if err := p.lock(context.Background()); err != nil {
		return err
	}
	defer p.unlock()

	p.closed = true
	if p.interrupt != nil {
		// Cut the socket if the broker does not answer the closing handshake.
		timer := time.AfterFunc(closeTimeout, p.interrupt)
		defer timer.Stop()
	}
	if p.channel != nil {
		p.channel.Close()
	}
	if p.connection != nil {
		p.connection.Close()
	}
	p.channel, p.connection, p.interrupt = nil, nil, nil
	logging.Info().Msg("RabbitMQ notification publisher connection closed")
	return nil
}
