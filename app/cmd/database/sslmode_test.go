package database

import (
	"testing"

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
