// Package amqpurl builds the broker URL shared by the AMQP adapters.
package amqpurl

import (
	"errors"
	"fmt"
	neturl "net/url"
	"strings"

	amqp "github.com/rabbitmq/amqp091-go"
)

// Build returns the amqp:// URL for the broker. The user and password are placed
// in the URL as given, so percent-encoded secrets are decoded as before.
//
// The result contains the password and must not be logged. Errors never do:
// the parser's own error quotes the whole URL, so it is deliberately not wrapped.
func Build(user, password, host string, port int) (string, error) {
	if host == "" {
		return "", errors.New("broker host is empty")
	}
	if port < 1 || port > 65535 {
		return "", fmt.Errorf("broker port %d is out of range", port)
	}
	// The parser percent-decodes the host, such as an IPv6 zone.
	wantHost, err := neturl.PathUnescape(strings.Trim(host, "[]"))
	if err != nil {
		return "", errors.New("broker host has an invalid percent-encoding")
	}
	url := fmt.Sprintf("amqp://%s:%s@%s:%d/", user, password, host, port)
	parsed, err := amqp.ParseURI(url)
	// A reserved character in the user or password can also yield a URL that
	// parses but points somewhere else.
	if err != nil || parsed.Host != wantHost || parsed.Port != port {
		return "", errors.New("invalid broker URL: check the host, and that the user and password contain no unencoded @ : / ? # % or spaces")
	}
	return url, nil
}
