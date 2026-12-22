package config

import (
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestResolveNotificationsEnabled(t *testing.T) {
	tests := []struct {
		name    string
		value   string
		set     bool
		want    bool
		wantErr bool
	}{
		{name: "unset defaults to enabled", want: true},
		{name: "true", value: "true", set: true, want: true},
		{name: "false", value: "false", set: true, want: false},
		{name: "upper case false", value: "FALSE", set: true, want: false},
		{name: "zero", value: "0", set: true, want: false},
		{name: "unrecognised value is an error, not a silent choice", value: "off", set: true, wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ResolveNotificationsEnabled(func(key string) (string, bool) {
				assert.Equal(t, "notificationsenabled", key)
				return tt.value, tt.set
			})

			if tt.wantErr {
				assert.ErrorContains(t, err, "notificationsenabled")
				return
			}
			assert.NoError(t, err)
			assert.Equal(t, tt.want, got, strconv.Quote(tt.value))
		})
	}
}
