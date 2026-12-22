package reminder

import (
	"testing"

	"github.com/spf13/viper"
	"github.com/stretchr/testify/assert"
)

func TestLoadConfig_ReadsDBSSLModeFromEnvironment(t *testing.T) {
	viper.Reset()
	t.Cleanup(viper.Reset)
	t.Setenv("PASSWORDEXCHANGE_DBSSLMODE", "verify-full")

	assert.Equal(t, "verify-full", loadConfig().DbSSLMode)
}
