package amqpurl

import (
	"strconv"
	"strings"
	"testing"

	amqp "github.com/rabbitmq/amqp091-go"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"pgregory.net/rapid"
)

// Whatever the password holds, Build either returns a URL that still points at
// the configured broker, or an error that does not repeat the password.
func TestBuild_NeverLeaksOrRedirects(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		password := "Zq9secret" + rapid.StringOf(rapid.SampledFrom([]rune("aZ09@:/?#%[] \\\"!&=+é"))).Draw(t, "password")
		port := rapid.IntRange(1, 65535).Draw(t, "port")

		got, err := Build("user", password, "broker.example", port)
		if err != nil {
			assert.NotContains(t, err.Error(), "Zq9secret")
			assert.NotContains(t, err.Error(), strconv.Quote(password))
			return
		}
		parsed, err := amqp.ParseURI(got)
		require.NoError(t, err)
		assert.Equal(t, "broker.example", parsed.Host)
		assert.Equal(t, port, parsed.Port)
	})
}

// The URL is interpreted as it always was: a percent-encoded secret still
// decodes, so existing deployments keep authenticating.
func TestBuild_KeepsExistingURLSemantics(t *testing.T) {
	for password, want := range map[string]string{
		"plain":   "plain",
		"p%40ss":  "p@ss",
		"p@ss":    "p@ss",
		"a!b&c=d": "a!b&c=d",
	} {
		got, err := Build("user", password, "rabbitmq", 5672)
		require.NoError(t, err, password)
		parsed, err := amqp.ParseURI(got)
		require.NoError(t, err)
		assert.Equal(t, want, parsed.Password)
		assert.Equal(t, "user", parsed.Username)
	}
}

func TestBuild_RejectsMisconfiguration(t *testing.T) {
	tests := []struct {
		name     string
		password string
		host     string
		port     int
	}{
		{name: "empty host", password: "Zq9secret", host: "", port: 5672},
		{name: "zero port", password: "Zq9secret", host: "mq", port: 0},
		{name: "port too large", password: "Zq9secret", host: "mq", port: 70000},
		{name: "space in host", password: "Zq9secret", host: "m q", port: 5672},
		{name: "invalid escape in password", password: "Zq9secret%zz", host: "mq", port: 5672},
		{name: "slash in password", password: "Zq9secret/x", host: "mq", port: 5672},
		{name: "question mark splits the authority", password: "12?Zq9secret", host: "mq", port: 5672},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Build("user", tt.password, tt.host, tt.port)
			require.Error(t, err)
			assert.Empty(t, got)
			assert.False(t, strings.Contains(err.Error(), "Zq9secret"), "error leaks the password: %v", err)
		})
	}
}

func TestBuild_AcceptsIPv6Host(t *testing.T) {
	got, err := Build("user", "pw", "[::1]", 5672)
	require.NoError(t, err)
	parsed, err := amqp.ParseURI(got)
	require.NoError(t, err)
	assert.Equal(t, "::1", parsed.Host)
}

func TestBuild_AcceptsPercentEncodedHost(t *testing.T) {
	got, err := Build("user", "pw", "[fe80::1%25eth0]", 5672)
	require.NoError(t, err)
	parsed, err := amqp.ParseURI(got)
	require.NoError(t, err)
	assert.Equal(t, "fe80::1%eth0", parsed.Host)
}
