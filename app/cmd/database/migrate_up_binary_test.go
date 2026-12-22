package database

import (
	"context"
	"os"
	"os/exec"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// runMigrateUp runs `<bin> database migrate up`, the command the Helm migration
// hook Job runs: no gRPC server, and the exit code decides the release.
func runMigrateUp(t *testing.T, bin string, env ...string) (exitCode int, output string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	cmd := exec.CommandContext(ctx, bin, "database", "migrate", "up")
	cmd.Dir = t.TempDir() // no migrations/ directory on disk
	cmd.Env = append(os.Environ(), env...)
	out, err := cmd.CombinedOutput()
	require.NoError(t, ctx.Err(), "migrate up did not exit: %s", out)
	if err != nil {
		var exitErr *exec.ExitError
		require.ErrorAs(t, err, &exitErr, "%s", out)
		return exitErr.ExitCode(), string(out)
	}
	return 0, string(out)
}

func TestBinary_MigrateUpExitsNonZeroWhenDatabaseIsUnreachable(t *testing.T) {
	code, out := runMigrateUp(t, buildAppBinary(t),
		"PASSWORDEXCHANGE_DBDRIVER=postgres",
		"PASSWORDEXCHANGE_DBHOST=127.0.0.1",
		"PASSWORDEXCHANGE_DBPORT=1",
		"PASSWORDEXCHANGE_DBUSER=nobody",
		"PASSWORDEXCHANGE_DBPASS=nothing",
		"PASSWORDEXCHANGE_DBNAME=nowhere",
	)
	assert.NotZero(t, code, out)
	// It failed on the connection, not on an earlier configuration error.
	assert.Contains(t, out, "connection refused")
}
