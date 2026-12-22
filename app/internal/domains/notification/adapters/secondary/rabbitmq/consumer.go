package rabbitmq

import (
	"context"
	"fmt"
	"os"
	"sync"

	"github.com/Anthony-Bible/password-exchange/app/internal/domains/notification/domain"
	"github.com/Anthony-Bible/password-exchange/app/internal/domains/notification/ports/contracts"
	"github.com/Anthony-Bible/password-exchange/app/internal/shared/amqpurl"
	"github.com/Anthony-Bible/password-exchange/app/internal/shared/logging"
	pb "github.com/Anthony-Bible/password-exchange/app/pkg/pb/message"
	"github.com/Anthony-Bible/password-exchange/app/pkg/validation"
	"github.com/golang/protobuf/proto"
	amqp "github.com/rabbitmq/amqp091-go"
)

// RabbitMQConsumer implements the QueuePort using RabbitMQ.
//
// connection is written by Connect (consumer goroutine) and read by
// IsConnectionAlive (HTTP /healthz goroutine), so all access goes through mu.
type RabbitMQConsumer struct {
	mu         sync.RWMutex
	connection *amqp.Connection
	channel    *amqp.Channel
}

// NewRabbitMQConsumer creates a new RabbitMQ consumer
func NewRabbitMQConsumer() *RabbitMQConsumer {
	return &RabbitMQConsumer{}
}

// Connect establishes a connection to RabbitMQ
func (r *RabbitMQConsumer) Connect(ctx context.Context, queueConn contracts.QueueConnection) error {
	rabbitURL, err := amqpurl.Build(queueConn.User, queueConn.Password, queueConn.Host, queueConn.Port)
	if err != nil {
		return fmt.Errorf("%w: %w", domain.ErrQueueConnectionFailed, err)
	}

	conn, err := amqp.Dial(rabbitURL)
	if err != nil {
		logging.Error().Err(err).Str("host", queueConn.Host).Int("port", queueConn.Port).Msg("Failed to connect to RabbitMQ")
		return fmt.Errorf("%w: %v", domain.ErrQueueConnectionFailed, err)
	}

	ch, err := conn.Channel()
	if err != nil {
		logging.Error().Err(err).Msg("Failed to open RabbitMQ channel")
		conn.Close()
		return fmt.Errorf("%w: %v", domain.ErrQueueConnectionFailed, err)
	}

	r.mu.Lock()
	r.connection = conn
	r.channel = ch
	r.mu.Unlock()

	logging.Info().Str("host", queueConn.Host).Int("port", queueConn.Port).Msg("Connected to RabbitMQ")
	return nil
}

// StartConsuming starts consuming messages from the queue
func (r *RabbitMQConsumer) StartConsuming(ctx context.Context, queueConn contracts.QueueConnection, handler contracts.MessageHandler, concurrency int) error {
	if r.channel == nil {
		if err := r.Connect(ctx, queueConn); err != nil {
			return err
		}
	}

	// Declare the queue
	q, err := r.channel.QueueDeclare(
		queueConn.QueueName, // name
		true,                // durable
		false,               // delete when unused
		false,               // exclusive
		false,               // no-wait
		nil,                 // arguments
	)
	if err != nil {
		logging.Error().Err(err).Str("queue", queueConn.QueueName).Msg("Failed to declare queue")
		return fmt.Errorf("%w: %v", domain.ErrQueueConsumeFailed, err)
	}

	// Set QoS
	err = r.channel.Qos(
		1,     // prefetch count
		0,     // prefetch size
		false, // global
	)
	if err != nil {
		logging.Error().Err(err).Msg("Failed to set QoS")
		return fmt.Errorf("%w: %v", domain.ErrQueueConsumeFailed, err)
	}

	// Start consuming
	msgs, err := r.channel.Consume(
		q.Name, // queue
		"",     // consumer
		false,  // auto-ack
		false,  // exclusive
		false,  // no-local
		false,  // no-wait
		nil,    // args
	)
	if err != nil {
		logging.Error().Err(err).Msg("Failed to register consumer")
		return fmt.Errorf("%w: %v", domain.ErrQueueConsumeFailed, err)
	}

	logging.Info().Str("queue", queueConn.QueueName).Int("concurrency", concurrency).Msg("Starting RabbitMQ consumer")

	// Start worker goroutines
	for i := 0; i < concurrency; i++ {
		go r.messageWorker(ctx, msgs, handler, i)
	}

	// Wait for context cancellation
	<-ctx.Done()
	logging.Info().Msg("RabbitMQ consumer shutting down")
	return nil
}

// messageWorker processes messages from the queue
func (r *RabbitMQConsumer) messageWorker(ctx context.Context, msgs <-chan amqp.Delivery, handler domain.MessageHandler, workerID int) {
	logging.Debug().Int("workerId", workerID).Msg("Starting RabbitMQ message worker")

	for {
		select {
		case <-ctx.Done():
			logging.Debug().Int("workerId", workerID).Msg("Message worker shutting down")
			return
		case msg, ok := <-msgs:
			if !ok {
				logging.Error().Int("workerId", workerID).Msg("RabbitMQ message channel closed")
				os.Exit(1) // Critical error - exit to restart
				return
			}

			success := r.handleMessage(ctx, msg, handler, workerID)
			if success {
				msg.Ack(false)
			} else {
				msg.Nack(false, true) // Requeue the message
			}
		}
	}
}

// handleMessage processes a single message
func (r *RabbitMQConsumer) handleMessage(ctx context.Context, delivery amqp.Delivery, handler domain.MessageHandler, workerID int) bool {
	if delivery.Body == nil {
		logging.Error().Int("workerId", workerID).Msg("Received message with empty body")
		return false
	}

	// Unmarshal protobuf message
	var pbMsg pb.Message
	err := proto.Unmarshal(delivery.Body, &pbMsg)
	if err != nil {
		logging.Error().Err(err).Int("workerId", workerID).Msg("Failed to unmarshal message")
		return false
	}

	// Convert to domain message
	queueMsg := domain.QueueMessage{
		Email:          pbMsg.Email,
		FirstName:      pbMsg.FirstName,
		OtherFirstName: pbMsg.OtherFirstName,
		OtherLastName:  pbMsg.OtherLastName,
		OtherEmail:     pbMsg.OtherEmail,
		UniqueID:       pbMsg.UniqueId,
		Content:        pbMsg.Content,
		URL:            pbMsg.Url,
		Hidden:         pbMsg.Hidden,
		Captcha:        pbMsg.Captcha,
	}

	// Handle the message
	err = handler.HandleMessage(ctx, queueMsg)
	if err != nil {
		logging.Error().Err(err).Int("workerId", workerID).Str("to", validation.SanitizeEmailForLogging(queueMsg.OtherEmail)).Msg("Failed to handle message")
		return false
	}

	logging.Debug().Int("workerId", workerID).Str("to", validation.SanitizeEmailForLogging(queueMsg.OtherEmail)).Msg("Successfully handled message")
	return true
}

// Close closes the RabbitMQ connection
func (r *RabbitMQConsumer) Close() error {
	r.mu.Lock()
	ch := r.channel
	conn := r.connection
	r.mu.Unlock()
	if ch != nil {
		ch.Close()
	}
	if conn != nil {
		conn.Close()
	}
	logging.Info().Msg("RabbitMQ connection closed")
	return nil
}

// connStatus is the minimal surface of *amqp.Connection needed for liveness
// checks. Extracted so tests can exercise the closed/open branches without
// requiring a real broker.
type connStatus interface {
	IsClosed() bool
}

// isConnAlive returns true when the connection is non-nil and reports itself
// as not closed. Split from IsConnectionAlive so the not-nil branch is
// testable via a fake connStatus.
func isConnAlive(c connStatus) bool {
	return c != nil && !c.IsClosed()
}

// IsConnectionAlive reports whether the underlying AMQP connection is non-nil
// and has not been closed. Used by the email worker's /healthz endpoint so a
// wedged consumer (e.g. channel closed, connection dropped) gets restarted by
// Kubernetes instead of silently accepting deliveries it can't process.
func (r *RabbitMQConsumer) IsConnectionAlive() bool {
	r.mu.RLock()
	conn := r.connection
	r.mu.RUnlock()
	if conn == nil {
		return false
	}
	return isConnAlive(conn)
}
