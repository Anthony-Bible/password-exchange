//go:build integration

package database

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A first install migrates a fresh database; every upgrade after it finds the
// schema at head. Both must exit 0.
func TestBinary_MigrateUpSucceedsOnFreshDatabaseAndAtHead(t *testing.T) {
	host, port, user, pass, name, open := emptyPostgresDB(t)
	bin := buildAppBinary(t)
	env := []string{
		"PASSWORDEXCHANGE_DBDRIVER=postgres",
		"PASSWORDEXCHANGE_DBHOST=" + host,
		fmt.Sprintf("PASSWORDEXCHANGE_DBPORT=%d", port),
		"PASSWORDEXCHANGE_DBUSER=" + user,
		"PASSWORDEXCHANGE_DBPASS=" + pass,
		"PASSWORDEXCHANGE_DBNAME=" + name,
	}

	for _, run := range []string{"fresh database", "already at head"} {
		code, out := runMigrateUp(t, bin, env...)
		require.Zero(t, code, "%s: %s", run, out)
	}

	db := open()
	defer db.Close()
	var dirty bool
	require.NoError(t, db.QueryRow("SELECT dirty FROM schema_migrations").Scan(&dirty))
	assert.False(t, dirty)
}
