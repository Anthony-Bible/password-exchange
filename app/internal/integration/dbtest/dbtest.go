//go:build integration

// Package dbtest provides shared helpers for integration tests that need a real
// Postgres database. It is compiled only under the `integration` build tag so
// the default `go test ./...` run stays fast and container-free.
package dbtest

import (
	"database/sql"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

const (
	testDBName   = "passwordexchange"
	testDBUser   = "testuser"
	testDBPass   = "testpass"
	pingTimeout  = 30 * time.Second
	pingInterval = 250 * time.Millisecond
)

// waitForPing polls db until it answers or pingTimeout elapses.
func waitForPing(t *testing.T, db *sql.DB) {
	t.Helper()
	deadline := time.Now().Add(pingTimeout)
	for {
		if err := db.Ping(); err == nil {
			return
		}
		if time.Now().After(deadline) {
			require.NoError(t, db.Ping(), "database did not become ready within %s", pingTimeout)
			return
		}
		time.Sleep(pingInterval)
	}
}
