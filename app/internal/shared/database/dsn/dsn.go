// Package dsn builds database connection strings.
package dsn

import (
	"fmt"
	"net"
	"net/url"
	"strconv"
)

// ValidateSSLMode rejects any PASSWORDEXCHANGE_DBSSLMODE other than disable,
// require, verify-ca or verify-full. Empty means unset and is accepted.
func ValidateSSLMode(mode string) error {
	switch mode {
	case "", "disable", "require", "verify-ca", "verify-full":
		return nil
	}
	return fmt.Errorf("unsupported PASSWORDEXCHANGE_DBSSLMODE %q (expected \"disable\", \"require\", \"verify-ca\" or \"verify-full\")", mode)
}

// PostgresURL builds a postgres:// URL. Port 0 maps to 5432 and an empty
// sslmode to disable (TLS is terminated by a local proxy). Callers check
// sslmode with ValidateSSLMode first.
func PostgresURL(host string, port int, user, password, dbname, sslmode string) string {
	if port == 0 {
		port = 5432
	}
	if sslmode == "" {
		sslmode = "disable"
	}
	u := url.URL{
		Scheme:   "postgres",
		User:     url.UserPassword(user, password),
		Host:     net.JoinHostPort(host, strconv.Itoa(port)),
		Path:     "/" + dbname,
		RawQuery: url.Values{"sslmode": {sslmode}}.Encode(),
	}
	return u.String()
}
