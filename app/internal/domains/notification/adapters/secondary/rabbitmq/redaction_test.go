package rabbitmq

import (
	"context"
	"net"
	"os"
	"os/exec"
	"testing"

	"github.com/Anthony-Bible/password-exchange/app/internal/domains/notification/ports/contracts"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The logger binds os.Stderr at init, so the whole output is captured by
// running the scenario in a child process.
func TestPassword_NeverLoggedOrReturned(t *testing.T) {
	if os.Getenv("LEAK_CHILD") == "1" {
		l, err := net.Listen("tcp", "127.0.0.1:0")
		require.NoError(t, err)
		port := l.Addr().(*net.TCPAddr).Port
		require.NoError(t, l.Close())

		for _, password := range []string{"Zq9secret", "Zq9secret%zz"} {
			err := NewRabbitMQConsumer().Connect(context.Background(),
				contracts.QueueConnection{Host: "127.0.0.1", Port: port, User: "u", Password: password})
			require.Error(t, err)
			os.Stdout.WriteString(err.Error() + "\n")

			_, err = NewNotificationPublisher(NotificationConfig{Host: "127.0.0.1", Port: port, User: "u", Password: password})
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
