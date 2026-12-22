package config

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"pgregory.net/rapid"
)

func lookupIn(values map[string]string) LookupFunc {
	return func(key string) (string, bool) {
		v, ok := values[key]
		return v, ok
	}
}

func discardLogger() *slog.Logger {
	return slog.New(slog.NewJSONHandler(&bytes.Buffer{}, nil))
}

var (
	hostGen = rapid.StringMatching(`[a-z][a-z0-9-]{0,12}(\.[a-z][a-z0-9]{0,6}){0,2}`)
	portGen = rapid.StringMatching(`[1-9][0-9]{0,3}`)
	envGen  = rapid.OneOf(
		rapid.SampledFrom([]string{"", "dev", "prod", "PROD", "Dev"}),
		rapid.StringMatching(`[a-z0-9]{1,8}`),
	)
)

// phased returns the phase-keyed trio for env.
func phased(env, enc, db, host string) map[string]string {
	e := strings.ToLower(env)
	return map[string]string{
		"encryption" + e + "service": enc,
		"database" + e + "service":   db,
		e + "host":                   host,
	}
}

func TestResolveServiceAddresses_UnphasedWins(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		env := envGen.Draw(t, "env")
		values := map[string]string{}
		if env != "" && rapid.Bool().Draw(t, "phasedSet") {
			values = phased(env, "old-enc", "old-db:1", "https://old.example/")
		}
		enc := hostGen.Draw(t, "enc") + ":" + portGen.Draw(t, "port")
		db := hostGen.Draw(t, "db")
		host := hostGen.Draw(t, "host")
		values["encryptionservice"] = enc
		values["databaseservice"] = db
		values["host"] = host

		got, err := ResolveServiceAddresses(env, lookupIn(values), discardLogger())

		require.NoError(t, err)
		assert.Equal(t, ServiceAddresses{Encryption: enc, Database: db, SiteURL: "https://" + host + "/"}, got)
	})
}

func TestResolveServiceAddresses_PhasedFallbackMatchesLegacy(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		env := rapid.OneOf(
			rapid.SampledFrom([]string{"dev", "prod"}),
			rapid.StringMatching(`[a-z0-9]{1,8}`),
		).Draw(t, "env")
		other := "dev"
		if env == "dev" {
			other = "prod"
		}
		enc := hostGen.Draw(t, "enc")
		db := hostGen.Draw(t, "db") + ":" + portGen.Draw(t, "port")
		// Today's value is concatenated verbatim, so any shape must survive.
		host := rapid.SampledFrom([]string{"https://a.example/", "a.example", "http://localhost:8080/"}).Draw(t, "host")

		values := phased(env, enc, db, host)
		for k, v := range phased(other, "wrong-enc", "wrong-db:2", "https://wrong.example/") {
			values[k] = v
		}

		got, err := ResolveServiceAddresses(env, lookupIn(values), discardLogger())

		require.NoError(t, err)
		assert.Equal(t, ServiceAddresses{Encryption: enc + ":50051", Database: db, SiteURL: host}, got)
	})
}

func TestResolveServiceAddresses_EncryptionPort(t *testing.T) {
	resolve := func(t require.TestingT, addr string) string {
		got, err := ResolveServiceAddresses("", lookupIn(map[string]string{
			"encryptionservice": addr, "databaseservice": "db:1", "host": "h",
		}), discardLogger())
		require.NoError(t, err)
		return got.Encryption
	}

	rapid.Check(t, func(t *rapid.T) {
		h := hostGen.Draw(t, "h")
		n := portGen.Draw(t, "n")
		assert.Equal(t, h+":"+n, resolve(t, h+":"+n))
		assert.Equal(t, h+":50051", resolve(t, h))
		assert.Equal(t, resolve(t, h), resolve(t, resolve(t, h)))
	})

	for in, want := range map[string]string{
		"::1":              "[::1]:50051",
		"[::1]":            "[::1]:50051",
		"[::1]:443":        "[::1]:443",
		"10.0.0.1":         "10.0.0.1:50051",
		"dns:///enc":       "dns:///enc:50051",
		"dns:///enc:50051": "dns:///enc:50051",
	} {
		assert.Equal(t, want, resolve(t, in), "input %q", in)
	}
}

func TestResolveServiceAddresses_EmptyIsUnset(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		env := rapid.SampledFrom([]string{"dev", "prod"}).Draw(t, "env")
		values := phased(env, "enc", "db:1", "https://a.example/")
		for _, k := range []string{"encryptionservice", "databaseservice", "host"} {
			if rapid.Bool().Draw(t, "emptyUnphased "+k) {
				values[k] = ""
			}
		}

		got, err := ResolveServiceAddresses(env, lookupIn(values), discardLogger())

		require.NoError(t, err)
		assert.Equal(t, ServiceAddresses{Encryption: "enc:50051", Database: "db:1", SiteURL: "https://a.example/"}, got)
	})

	_, err := ResolveServiceAddresses("prod", lookupIn(phased("prod", "", "", "")), discardLogger())
	assert.Error(t, err)
}

func TestResolveServiceAddresses_ErrorNamesEveryKeyTried(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		env := envGen.Draw(t, "env")
		e := strings.ToLower(env)

		_, err := ResolveServiceAddresses(env, lookupIn(nil), discardLogger())

		require.Error(t, err)
		for _, key := range []string{
			"encryptionservice", "databaseservice", "host",
			"encryption" + e + "service", "database" + e + "service", e + "host",
		} {
			// Whole-word, so "prodhost" cannot stand in for "host".
			assert.Regexp(t, `\b`+key+`\b`, err.Error())
		}
	})
}

func TestResolveServiceAddresses_EnvironmentIsCaseInsensitive(t *testing.T) {
	values := phased("prod", "enc", "db:1", "https://a.example/")
	for _, env := range []string{"PROD", "Prod", "prod"} {
		got, err := ResolveServiceAddresses(env, lookupIn(values), discardLogger())
		require.NoError(t, err, env)
		assert.Equal(t, ServiceAddresses{Encryption: "enc:50051", Database: "db:1", SiteURL: "https://a.example/"}, got, env)
	}
}

func TestResolveServiceAddresses_RejectsSchemeInHost(t *testing.T) {
	_, err := ResolveServiceAddresses("", lookupIn(map[string]string{
		"encryptionservice": "enc", "databaseservice": "db:1", "host": "https://a.example",
	}), discardLogger())

	require.Error(t, err)
	assert.Contains(t, err.Error(), "host")
	assert.Contains(t, err.Error(), "://")
}

func TestResolveServiceAddresses_TrailingSlashOnHost(t *testing.T) {
	got, err := ResolveServiceAddresses("", lookupIn(map[string]string{
		"encryptionservice": "enc", "databaseservice": "db:1", "host": "a.example/",
	}), discardLogger())

	require.NoError(t, err)
	assert.Equal(t, "https://a.example/", got.SiteURL)
}

func TestResolveServiceAddresses_WarnsOnceWhenPhasedKeysIgnored(t *testing.T) {
	unphased := map[string]string{"encryptionservice": "new-enc", "databaseservice": "new-db:1", "host": "new.example"}
	both := phased("prod", "old-enc", "old-db:1", "https://old.example/")
	for k, v := range unphased {
		both[k] = v
	}

	records := func(env string, values map[string]string) []map[string]any {
		var buf bytes.Buffer
		_, err := ResolveServiceAddresses(env, lookupIn(values), slog.New(slog.NewJSONHandler(&buf, nil)))
		require.NoError(t, err)
		var out []map[string]any
		for _, line := range strings.Split(strings.TrimSpace(buf.String()), "\n") {
			if line == "" {
				continue
			}
			var rec map[string]any
			require.NoError(t, json.Unmarshal([]byte(line), &rec))
			out = append(out, rec)
		}
		return out
	}

	got := records("prod", both)
	require.Len(t, got, 1)
	assert.Equal(t, "WARN", got[0]["level"])
	assert.ElementsMatch(t, []any{"encryptionprodservice", "databaseprodservice", "prodhost"}, got[0]["ignored_keys"])
	raw, err := json.Marshal(got[0])
	require.NoError(t, err)
	assert.NotContains(t, string(raw), "old-enc")
	assert.NotContains(t, string(raw), "old.example")

	assert.Empty(t, records("prod", unphased))
	assert.Empty(t, records("", unphased))
	assert.Empty(t, records("prod", phased("prod", "enc", "db:1", "https://a.example/")))
}

func TestResolveServiceAddresses_PartialMigration(t *testing.T) {
	values := phased("prod", "old-enc", "db:1", "https://a.example/")
	values["encryptionservice"] = "new-enc"

	got, err := ResolveServiceAddresses("prod", lookupIn(values), discardLogger())

	require.NoError(t, err)
	assert.Equal(t, ServiceAddresses{Encryption: "new-enc:50051", Database: "db:1", SiteURL: "https://a.example/"}, got)
}

func TestPassConfig_Validate(t *testing.T) {
	assert.NoError(t, PassConfig{}.Validate())
	assert.NoError(t, PassConfig{Host: "a.example"}.Validate())
	// The phase-keyed hosts hold whole URLs in existing deployments.
	assert.NoError(t, PassConfig{ProdHost: "https://a.example/", DevHost: "https://b.example/"}.Validate())
	assert.ErrorContains(t, PassConfig{Host: "https://a.example"}.Validate(), "://")
}
