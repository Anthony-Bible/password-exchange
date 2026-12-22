package reminder

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/spf13/viper"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLoadConfig_ReadsDBSSLModeFromEnvironment(t *testing.T) {
	viper.Reset()
	t.Cleanup(viper.Reset)
	t.Setenv("PASSWORDEXCHANGE_DBSSLMODE", "verify-full")

	assert.Equal(t, "verify-full", loadConfig().DbSSLMode)
}

// The CronJob must fail, not report success, when the mode is invalid.
func TestBinary_UnsupportedSSLModeExitsNonZeroNamingTheVariable(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "app")
	out, err := exec.Command("go", "build", "-o", bin, "github.com/Anthony-Bible/password-exchange/app").CombinedOutput()
	require.NoError(t, err, "go build: %s", out)

	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, "reminder")
	cmd.Dir = t.TempDir()
	cmd.Env = append(os.Environ(), "PASSWORDEXCHANGE_DBSSLMODE=bogus-mode")
	out, err = cmd.CombinedOutput()

	var exitErr *exec.ExitError
	require.ErrorAs(t, err, &exitErr, "output: %s", out)
	assert.Positive(t, exitErr.ExitCode())
	assert.Contains(t, string(out), "PASSWORDEXCHANGE_DBSSLMODE")
	assert.Contains(t, string(out), "bogus-mode")
}
