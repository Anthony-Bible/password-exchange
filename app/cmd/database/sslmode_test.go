package database

import (
	"encoding/binary"
	"io"
	"net"
	"testing"
	"time"

	"github.com/Anthony-Bible/password-exchange/app/internal/shared/config"
	"github.com/spf13/viper"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDBSSLMode_ReadFromEnvironment(t *testing.T) {
	resetConfig(t)
	t.Setenv("PASSWORDEXCHANGE_DBSSLMODE", "require")
	t.Setenv("PASSWORDEXCHANGE_DBHOST", "127.0.0.1")

	require.NoError(t, initConfigAndMigrator())

	assert.Equal(t, "require", cfg.PassConfig.DbSSLMode)
}

func TestDBSSLMode_UnsupportedValueIsRejected(t *testing.T) {
	resetConfig(t)
	viper.Set("dbsslmode", "prefer")

	err := initConfigAndMigrator()

	require.Error(t, err)
	assert.Contains(t, err.Error(), "PASSWORDEXCHANGE_DBSSLMODE")
	assert.Contains(t, err.Error(), "prefer")
	assert.Nil(t, migrator)
}

func TestBinary_UnsupportedSSLModeExitsNonZeroNamingTheVariable(t *testing.T) {
	bin := buildAppBinary(t)

	res := runBinary(t, bin, t.TempDir(), 60, map[string]string{
		"PASSWORDEXCHANGE_DBSSLMODE": "bogus-mode",
		"PASSWORDEXCHANGE_DBHOST":    "127.0.0.1",
		"PASSWORDEXCHANGE_DBPORT":    "5432",
	})

	require.False(t, res.timedOut, "database service must fail fast, not start serving")
	assert.NotZero(t, res.exitCode)
	assert.Contains(t, res.output, "PASSWORDEXCHANGE_DBSSLMODE")
	assert.Contains(t, res.output, "bogus-mode")
}

// The migrator opens its own connection, separate from the storage adapter's,
// so it needs its own proof that the mode reaches the wire.
func TestOpenDatabase_SSLModeControlsWhetherTLSIsRequested(t *testing.T) {
	const sslRequestCode = 80877103
	for mode, wantTLS := range map[string]bool{"": false, "disable": false, "require": true} {
		t.Run("mode="+mode, func(t *testing.T) {
			ln, err := net.Listen("tcp", "127.0.0.1:0")
			require.NoError(t, err)
			t.Cleanup(func() { _ = ln.Close() })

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

			port := ln.Addr().(*net.TCPAddr).Port
			db, err := openDatabase(config.PassConfig{DbHost: "127.0.0.1", DbPort: port, DbUser: "u", DbPass: "p", DbName: "d", DbSSLMode: mode})
			require.NoError(t, err)
			t.Cleanup(func() { _ = db.Close() })
			assert.Error(t, db.Ping())

			select {
			case got := <-code:
				assert.Equal(t, wantTLS, got == sslRequestCode, "first message code %d", got)
			case <-time.After(5 * time.Second):
				t.Fatal("openDatabase never connected")
			}
		})
	}
}
