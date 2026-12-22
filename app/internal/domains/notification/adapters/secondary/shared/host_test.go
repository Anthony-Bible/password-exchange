package shared

import (
	"testing"

	"github.com/Anthony-Bible/password-exchange/app/internal/shared/config"
	"github.com/stretchr/testify/assert"
)

func TestSharedConfigAdapter_HostPrecedence(t *testing.T) {
	tests := []struct {
		name    string
		cfg     config.PassConfig
		want    string
		wantErr bool
	}{
		{name: "host wins over prodhost", cfg: config.PassConfig{Host: "new.example", ProdHost: "old.example"}, want: "https://new.example"},
		{name: "trailing slash on host is dropped", cfg: config.PassConfig{Host: "new.example/"}, want: "https://new.example"},
		{name: "host with a port, as the web service accepts", cfg: config.PassConfig{Host: "localhost:8080"}, want: "https://localhost:8080"},
		{name: "prodhost when host unset", cfg: config.PassConfig{ProdHost: "old.example"}, want: "https://old.example"},
		{name: "default when neither set", cfg: config.PassConfig{}, want: "https://password.exchange"},
		{name: "devhost is never consulted", cfg: config.PassConfig{DevHost: "dev.example", RunningEnvironment: "dev"}, want: "https://password.exchange"},
		{name: "host with scheme is rejected", cfg: config.PassConfig{Host: "https://new.example", ProdHost: "old.example"}, want: "https://old.example", wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			adapter := NewSharedConfigAdapter(tt.cfg)

			assert.Equal(t, tt.want, adapter.GetPasswordExchangeURL())
			err := adapter.ValidatePasswordExchangeURL()
			if tt.wantErr {
				assert.ErrorContains(t, err, "://")
			} else {
				assert.NoError(t, err)
			}
		})
	}
}
