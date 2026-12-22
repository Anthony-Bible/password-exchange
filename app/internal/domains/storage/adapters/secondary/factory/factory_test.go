package factory

import (
	"encoding/binary"
	"io"
	"net"
	"strconv"
	"testing"
	"time"

	"github.com/Anthony-Bible/password-exchange/app/internal/domains/storage/adapters/secondary/postgres"
	"github.com/Anthony-Bible/password-exchange/app/internal/domains/storage/ports/contracts"
	"github.com/Anthony-Bible/password-exchange/app/internal/shared/config"
	"github.com/Anthony-Bible/password-exchange/app/internal/shared/logging/logtest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The factory is the single place both `app database` and `app reminder`
// consult to pick a storage engine from PASSWORDEXCHANGE_DBDRIVER.

type noopValidator struct{}

func (noopValidator) ValidateEmail(string) error              { return nil }
func (noopValidator) SanitizeEmailForLogging(s string) string { return s }

func TestNewMessageRepository_EmptyOrPostgresDriverBuildsPostgresAdapter(t *testing.T) {
	for _, driver := range []string{"", "postgres"} {
		repo, err := NewMessageRepository(driver, contracts.DatabaseConfig{Host: "h", Port: 5432}, logtest.NewNoop(), noopValidator{})
		require.NoError(t, err, "driver %q", driver)
		assert.IsType(t, &postgres.PostgresAdapter{}, repo, "driver %q", driver)
	}
}

// MySQL support was removed in #570: the old value must fail loudly at
// startup instead of silently connecting to Postgres.
func TestNewMessageRepository_AnyOtherDriverFailsNamingTheVariableAndValue(t *testing.T) {
	for _, driver := range []string{"mysql", "oracle", "Postgres", " postgres"} {
		repo, err := NewMessageRepository(driver, contracts.DatabaseConfig{}, logtest.NewNoop(), noopValidator{})

		require.Error(t, err, "driver %q", driver)
		assert.Nil(t, repo, "driver %q", driver)
		assert.Contains(t, err.Error(), "PASSWORDEXCHANGE_DBDRIVER")
		assert.Contains(t, err.Error(), driver)
		assert.Contains(t, err.Error(), `expected "postgres"`)
	}
}

// DatabaseConfigFromPass must carry DbPort through so the Postgres adapter
// connects to it; this proves it end to end against a throwaway TCP listener.
func TestPostgresRepository_ConnectsToConfiguredDbPort(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	defer ln.Close()
	_, portStr, _ := net.SplitHostPort(ln.Addr().String())
	port, _ := strconv.Atoi(portStr)

	accepted := make(chan struct{}, 1)
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		accepted <- struct{}{}
		_ = conn.Close() // not a Postgres server: Connect is expected to fail
	}()

	pc := config.PassConfig{DbDriver: "postgres", DbHost: "127.0.0.1", DbPort: port, DbUser: "u", DbPass: "p", DbName: "d"}
	repo, err := NewMessageRepository(pc.DbDriver, DatabaseConfigFromPass(pc), logtest.NewNoop(), noopValidator{})
	require.NoError(t, err)
	connector, ok := repo.(interface{ Connect() error })
	require.True(t, ok, "repository must expose Connect() so cmd/reminder can fail fast")
	assert.Error(t, connector.Connect(), "a non-Postgres listener must not yield a connection")

	select {
	case <-accepted:
	case <-time.After(5 * time.Second):
		t.Fatal("postgres adapter never dialled DbPort")
	}
}

func TestDatabaseConfigFromPass_CopiesConnectionSettings(t *testing.T) {
	pc := config.PassConfig{DbHost: "db.internal", DbPort: 6543, DbUser: "app", DbPass: "s3cret", DbName: "pe", DbMaxOpenConns: 7, DbSSLMode: "verify-full"}

	got := DatabaseConfigFromPass(pc)

	assert.Equal(t, contracts.DatabaseConfig{Host: "db.internal", Port: 6543, User: "app", Password: "s3cret", Name: "pe", MaxOpenConns: 7, SSLMode: "verify-full"}, got)
}

func TestNewMessageRepository_UnsupportedSSLModeFailsNamingTheVariableAndValue(t *testing.T) {
	repo, err := NewMessageRepository("postgres", contracts.DatabaseConfig{SSLMode: "prefer"}, logtest.NewNoop(), noopValidator{})

	require.Error(t, err)
	assert.Nil(t, repo)
	assert.Contains(t, err.Error(), "PASSWORDEXCHANGE_DBSSLMODE")
	assert.Contains(t, err.Error(), "prefer")
}

// The adapter must put the configured mode on the wire: with sslmode=require it
// opens with a Postgres SSLRequest instead of a plaintext startup message.
func TestPostgresRepository_SSLModeControlsWhetherTLSIsRequested(t *testing.T) {
	const sslRequestCode = 80877103
	for mode, wantTLS := range map[string]bool{"": false, "disable": false, "require": true} {
		t.Run("mode="+mode, func(t *testing.T) {
			ln, err := net.Listen("tcp", "127.0.0.1:0")
			require.NoError(t, err)
			t.Cleanup(func() { _ = ln.Close() })
			_, portStr, _ := net.SplitHostPort(ln.Addr().String())
			port, err := strconv.Atoi(portStr)
			require.NoError(t, err)

			code := make(chan uint32, 1)
			go func() {
				conn, err := ln.Accept()
				if err != nil {
					return
				}
				defer conn.Close()
				header := make([]byte, 8)
				if _, err := io.ReadFull(conn, header); err == nil {
					code <- binary.BigEndian.Uint32(header[4:])
				}
			}()

			pc := config.PassConfig{DbHost: "127.0.0.1", DbPort: port, DbUser: "u", DbPass: "p", DbName: "d", DbSSLMode: mode}
			repo, err := NewMessageRepository("postgres", DatabaseConfigFromPass(pc), logtest.NewNoop(), noopValidator{})
			require.NoError(t, err)
			t.Cleanup(func() { _ = repo.Close() })
			connector, ok := repo.(interface{ Connect() error })
			require.True(t, ok)
			assert.Error(t, connector.Connect())

			select {
			case got := <-code:
				assert.Equal(t, wantTLS, got == sslRequestCode, "first message code %d", got)
			case <-time.After(5 * time.Second):
				t.Fatal("postgres adapter never connected")
			}
		})
	}
}
