package rabbitmq

import (
	"context"
	"errors"
	"net"
	"os"
	"os/exec"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Anthony-Bible/password-exchange/app/internal/domains/message/domain"
	amqp "github.com/rabbitmq/amqp091-go"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var testRequest = domain.MessageNotificationRequest{
	RecipientEmail: "recipient@example.com",
	MessageURL:     "https://password.exchange/m/x",
}

// silentBroker accepts TCP connections and never speaks AMQP.
func silentBroker(t *testing.T) (NotificationConfig, *atomic.Int32) {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	var accepted atomic.Int32
	var mu sync.Mutex
	var conns []net.Conn
	t.Cleanup(func() {
		l.Close()
		mu.Lock()
		defer mu.Unlock()
		for _, c := range conns {
			c.Close()
		}
	})
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			accepted.Add(1)
			mu.Lock()
			conns = append(conns, c)
			mu.Unlock()
		}
	}()
	return NotificationConfig{Host: "127.0.0.1", Port: l.Addr().(*net.TCPAddr).Port, User: "u", Password: "p", QueueName: "q"}, &accepted
}

func refusedPort(t *testing.T) int {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	port := l.Addr().(*net.TCPAddr).Port
	require.NoError(t, l.Close())
	return port
}

func TestNewNotificationPublisher_DoesNotDial(t *testing.T) {
	cfg, accepted := silentBroker(t)

	p, err := NewNotificationPublisher(cfg)

	require.NoError(t, err)
	defer p.Close()
	time.Sleep(50 * time.Millisecond)
	assert.Zero(t, accepted.Load())
}

func TestNewNotificationPublisher_FailsOnMisconfiguration(t *testing.T) {
	_, err := NewNotificationPublisher(NotificationConfig{Host: "mq", Port: 0, QueueName: "q"})
	assert.Error(t, err)
}

func TestSend_UnreachableBrokerReturnsError(t *testing.T) {
	p, err := NewNotificationPublisher(NotificationConfig{Host: "127.0.0.1", Port: refusedPort(t), User: "u", Password: "p", QueueName: "q"})
	require.NoError(t, err)
	defer p.Close()

	assert.Error(t, p.SendMessageNotification(context.Background(), testRequest))
	assert.Error(t, p.SendMessageNotification(context.Background(), testRequest))
}

// Neither the sender that dials nor those queued behind it may hang.
func TestSend_SilentBrokerIsBounded(t *testing.T) {
	cfg, _ := silentBroker(t)
	p, err := NewNotificationPublisher(cfg)
	require.NoError(t, err)

	start := time.Now()
	var wg sync.WaitGroup
	for range 5 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			assert.Error(t, p.SendMessageNotification(context.Background(), testRequest))
		}()
	}
	wg.Wait()
	assert.NoError(t, p.Close())
	assert.Less(t, time.Since(start), 2*notificationPublishTimeout)
}

// fakeBroker hands out one fresh stub link per connect.
type fakeBroker struct {
	mu        sync.Mutex
	connects  int
	published int
	dialErr   error
	links     []*fakeLink
}

type fakeLink struct {
	closed      atomic.Bool
	declareErr  error
	publishErr  error
	blockOnce   chan struct{} // non-nil: QueueDeclare blocks until interrupted
	interrupted atomic.Bool
}

func (b *fakeBroker) connect(context.Context) (brokerLink, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.connects++
	if b.dialErr != nil {
		return brokerLink{}, b.dialErr
	}
	link := &fakeLink{}
	if len(b.links) >= b.connects && b.links[b.connects-1] != nil {
		link = b.links[b.connects-1]
	}
	conn := newStubConnection()
	conn.isClosedFn = link.closed.Load
	ch := newStubChannel()
	ch.queueDeclareFn = func(name string, _, _, _, _ bool, _ amqp.Table) (amqp.Queue, error) {
		if link.blockOnce != nil {
			<-link.blockOnce
			return amqp.Queue{}, amqp.ErrClosed
		}
		return amqp.Queue{Name: name}, link.declareErr
	}
	ch.publishWithContextFn = func(context.Context, string, string, bool, bool, amqp.Publishing) error {
		if link.publishErr != nil {
			return link.publishErr
		}
		b.mu.Lock()
		defer b.mu.Unlock()
		b.published++
		return nil
	}
	interrupt := func() {
		if link.interrupted.CompareAndSwap(false, true) && link.blockOnce != nil {
			close(link.blockOnce)
		}
	}
	for len(b.links) < b.connects {
		b.links = append(b.links, nil)
	}
	b.links[b.connects-1] = link
	return brokerLink{connection: conn, channel: ch, interrupt: interrupt}, nil
}

func (b *fakeBroker) counts() (connects, published int) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.connects, b.published
}

func newFakePublisher(b *fakeBroker) *NotificationPublisher {
	return &NotificationPublisher{queueName: "q", connect: b.connect}
}

func send(p *NotificationPublisher) error {
	return p.SendMessageNotification(context.Background(), testRequest)
}

func TestSend_ConnectsOnceUnderConcurrency(t *testing.T) {
	b := &fakeBroker{}
	p := newFakePublisher(b)

	var wg sync.WaitGroup
	for range 50 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			assert.NoError(t, send(p))
		}()
	}
	wg.Wait()

	connects, published := b.counts()
	assert.Equal(t, 1, connects)
	assert.Equal(t, 50, published)
}

func TestSend_RetriesAfterFailedConnect(t *testing.T) {
	dialErr := errors.New("connection refused")
	b := &fakeBroker{dialErr: dialErr}
	p := newFakePublisher(b)

	assert.ErrorIs(t, send(p), dialErr)
	b.dialErr = nil
	assert.NoError(t, send(p))
}

func TestSend_ReconnectsAfterConnectionCloses(t *testing.T) {
	b := &fakeBroker{}
	p := newFakePublisher(b)
	require.NoError(t, send(p))

	b.links[0].closed.Store(true)
	require.NoError(t, send(p))

	connects, published := b.counts()
	assert.Equal(t, 2, connects)
	assert.Equal(t, 2, published)
}

// A broker restart the client has not noticed yet shows up at QueueDeclare,
// before anything is published, so one reconnect cannot duplicate an email.
func TestSend_ReplacesStaleLinkWithinTheSameSend(t *testing.T) {
	stale := &fakeLink{}
	b := &fakeBroker{links: []*fakeLink{stale}}
	p := newFakePublisher(b)
	require.NoError(t, send(p))

	stale.declareErr = amqp.ErrClosed
	require.NoError(t, send(p))

	connects, published := b.counts()
	assert.Equal(t, 2, connects)
	assert.Equal(t, 2, published)
}

func TestSend_PublishErrorIsNotRetriedButNextSendReconnects(t *testing.T) {
	publishErr := errors.New("write failed")
	b := &fakeBroker{links: []*fakeLink{{publishErr: publishErr}}}
	p := newFakePublisher(b)

	assert.ErrorIs(t, send(p), publishErr)
	connects, _ := b.counts()
	assert.Equal(t, 1, connects)
	assert.NoError(t, send(p))
}

// Channel operations are not context-aware, so the publisher has to cut the
// link when the caller's deadline passes.
func TestSend_InterruptsStuckChannelAtDeadline(t *testing.T) {
	b := &fakeBroker{links: []*fakeLink{{blockOnce: make(chan struct{})}}}
	p := newFakePublisher(b)

	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	start := time.Now()

	assert.ErrorIs(t, p.SendMessageNotification(ctx, testRequest), context.DeadlineExceeded)
	assert.Less(t, time.Since(start), time.Second)
	assert.NoError(t, send(p), "the next send must get a fresh link")
}

func TestSend_AfterCloseDoesNotReconnect(t *testing.T) {
	b := &fakeBroker{}
	p := newFakePublisher(b)
	require.NoError(t, send(p))
	require.NoError(t, p.Close())

	assert.Error(t, send(p))
	connects, _ := b.counts()
	assert.Equal(t, 1, connects)
}

// The logger binds os.Stderr at init, so the whole output is captured by
// running the scenario in a child process.
func TestPassword_NeverLoggedOrReturned(t *testing.T) {
	if os.Getenv("LEAK_CHILD") == "1" {
		for _, password := range []string{"Zq9secret", "Zq9secret%zz"} {
			p, err := NewNotificationPublisher(NotificationConfig{Host: "127.0.0.1", Port: refusedPort(t), User: "u", Password: password, QueueName: "q"})
			if err == nil {
				err = send(p)
			}
			require.Error(t, err)
			os.Stdout.WriteString(err.Error() + "\n")
		}
		return
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestPassword_NeverLoggedOrReturned$", "-test.v")
	cmd.Env = append(os.Environ(), "LEAK_CHILD=1")
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, string(out))
	assert.NotContains(t, string(out), "Zq9secret")
}

// A link whose peer vanished without closing the socket only shows up as a
// declare that never returns. It must not consume the whole send budget.
func TestSend_ReplacesUnresponsiveReusedLinkWithinTheSameSend(t *testing.T) {
	stale := &fakeLink{}
	b := &fakeBroker{links: []*fakeLink{stale}}
	p := newFakePublisher(b)
	require.NoError(t, send(p))

	stale.blockOnce = make(chan struct{})
	require.NoError(t, send(p))

	connects, published := b.counts()
	assert.Equal(t, 2, connects)
	assert.Equal(t, 2, published)
}

func TestSend_TimeoutErrorIsOneLineAndNamesTheDeadline(t *testing.T) {
	b := &fakeBroker{links: []*fakeLink{{blockOnce: make(chan struct{})}}}
	p := newFakePublisher(b)
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()

	err := p.SendMessageNotification(ctx, testRequest)

	require.ErrorIs(t, err, context.DeadlineExceeded)
	assert.NotContains(t, err.Error(), "\n")
}
