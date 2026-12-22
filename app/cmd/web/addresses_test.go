package web

import (
	"testing"

	"github.com/Anthony-Bible/password-exchange/app/internal/shared/config"
	"github.com/stretchr/testify/assert"
)

func TestConfigServiceAddresses(t *testing.T) {
	tests := []struct {
		name    string
		env     string
		values  map[string]string
		want    config.ServiceAddresses
		wantErr bool
	}{
		{
			name: "phase-keyed deploy",
			env:  "prod",
			values: map[string]string{
				"encryptionprodservice": "enc", "databaseprodservice": "db:50051", "prodhost": "https://a.example/",
			},
			want: config.ServiceAddresses{Encryption: "enc:50051", Database: "db:50051", SiteURL: "https://a.example/"},
		},
		{
			name: "un-phased keys without an environment",
			values: map[string]string{
				"encryptionservice": "enc", "databaseservice": "db:50051", "host": "a.example",
			},
			want: config.ServiceAddresses{Encryption: "enc:50051", Database: "db:50051", SiteURL: "https://a.example/"},
		},
		{name: "nothing set", env: "prod", wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			conf := Config{PassConfig: config.PassConfig{RunningEnvironment: tt.env}}

			got, err := conf.serviceAddresses(func(key string) (string, bool) {
				v, ok := tt.values[key]
				return v, ok
			})

			if tt.wantErr {
				assert.Error(t, err)
				return
			}
			assert.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}
