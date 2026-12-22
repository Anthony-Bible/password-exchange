package config

import (
	"fmt"
	"strconv"
)

// ResolveNotificationsEnabled reads `notificationsenabled` from lookup. Email
// notifications are enabled unless the key says otherwise. A value that is not
// a boolean is an error, so that a typo cannot silently pick either mode.
func ResolveNotificationsEnabled(lookup LookupFunc) (bool, error) {
	value, ok := lookup("notificationsenabled")
	if !ok {
		return true, nil
	}
	enabled, err := strconv.ParseBool(value)
	if err != nil {
		return false, fmt.Errorf("notificationsenabled must be true or false (got %q)", value)
	}
	return enabled, nil
}
