package config

import (
	"errors"
	"fmt"
	"log/slog"
	"net"
	"regexp"
	"strings"
)

// defaultEncryptionPort is appended to an encryption service address that has no port.
const defaultEncryptionPort = "50051"

// trailingPort matches an address that already ends in ":<port>".
var trailingPort = regexp.MustCompile(`:[0-9]+$`)

// LookupFunc returns the configured value of a lowercase configuration key and
// whether it is set. An empty value counts as unset.
type LookupFunc func(key string) (string, bool)

// ServiceAddresses holds the resolved addresses the web service needs.
type ServiceAddresses struct {
	// Encryption is the gRPC address of the encryption service, including a port.
	Encryption string
	// Database is the gRPC address of the database service, as configured.
	Database string
	// SiteURL is the base URL that decrypt links are appended to.
	SiteURL string
}

// ValidateHost rejects a `host` value that carries a URL scheme: the key takes
// a bare hostname.
func ValidateHost(host string) error {
	if strings.Contains(host, "://") {
		return fmt.Errorf("host must be a bare hostname and cannot contain %q (got %q)", "://", host)
	}
	return nil
}

// Validate reports settings that must stop a service from starting.
func (c PassConfig) Validate() error {
	return ValidateHost(c.Host)
}

// ResolveServiceAddresses resolves each address from its un-phased key
// (`encryptionservice`, `databaseservice`, `host`), falling back to the
// phase-keyed one (`encryption<env>service`, `database<env>service`,
// `<env>host`) for the lower-cased env.
//
// An un-phased host is a bare hostname and is returned as "https://<host>/".
// A phase-keyed host is returned verbatim, because existing deployments store
// the whole base URL there. The returned error names every key that was tried.
// logger receives one warning, naming keys only, if phase-keyed values are
// ignored in favour of un-phased ones.
func ResolveServiceAddresses(env string, lookup LookupFunc, logger *slog.Logger) (ServiceAddresses, error) {
	env = strings.ToLower(env)
	get := func(key string) string {
		if v, ok := lookup(key); ok {
			return v
		}
		return ""
	}

	var ignored []string
	var missing []error
	// resolve reports the value for unphased, else for phasedKey, and whether it
	// came from the un-phased key.
	resolve := func(unphased, phasedKey string) (string, bool) {
		// With no environment the phase-keyed name can equal the un-phased one.
		hasFallback := env != "" && phasedKey != unphased
		if v := get(unphased); v != "" {
			if hasFallback && get(phasedKey) != "" {
				ignored = append(ignored, phasedKey)
			}
			return v, true
		}
		if v := get(phasedKey); v != "" {
			return v, false
		}
		tried := unphased
		if phasedKey != unphased {
			tried += ", " + phasedKey
		}
		missing = append(missing, fmt.Errorf("no address configured, tried keys: %s", tried))
		return "", false
	}

	encryption, _ := resolve("encryptionservice", "encryption"+env+"service")
	database, _ := resolve("databaseservice", "database"+env+"service")
	host, bare := resolve("host", env+"host")

	if len(ignored) > 0 {
		logger.Warn("Ignoring phase-keyed configuration keys because the un-phased keys are set", slog.Any("ignored_keys", ignored))
	}
	if bare {
		if err := ValidateHost(host); err != nil {
			missing = append(missing, err)
		}
		host = "https://" + strings.TrimRight(host, "/") + "/"
	}
	if len(missing) > 0 {
		return ServiceAddresses{}, errors.Join(missing...)
	}

	return ServiceAddresses{Encryption: withDefaultPort(encryption), Database: database, SiteURL: host}, nil
}

// withDefaultPort appends the encryption service port if addr has none.
func withDefaultPort(addr string) string {
	if net.ParseIP(addr) != nil {
		return net.JoinHostPort(addr, defaultEncryptionPort)
	}
	if trailingPort.MatchString(addr) {
		return addr
	}
	return addr + ":" + defaultEncryptionPort
}
