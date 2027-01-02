package config //nolint: testpackage

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/snapp-incubator/soteria/internal/topics"
	"github.com/stretchr/testify/require"
)

// nolint: exhaustruct_v5
func testConfig() Config {
	return Config{Vendors: []Vendor{
		{
			Company:   "acme.one",
			Keys:      map[string]string{"0": "config-key-0", "1": "config-key-1"},
			HashIDMap: map[string]topics.HashData{"0": {Length: 15, Salt: "config-salt", Alphabet: "abc"}, "1": {Length: 12}},
		},
		{Company: "internal"},
	}}
}

func writeSecrets(t *testing.T, content string) string {
	t.Helper()

	path := filepath.Join(t.TempDir(), "secrets.yml")
	require.NoError(t, os.WriteFile(path, []byte(content), 0o600))

	return path
}

func TestLoadSecrets(t *testing.T) {
	t.Parallel()

	cfg := testConfig()
	require.NoError(t, cfg.loadSecrets(writeSecrets(t, `
acme.one:
  keys:
    1: secret-key-1
  salts:
    0: secret-salt-0
    1: "15"
internal:
  keys:
    system: secret-system
`)))

	require.Equal(t, map[string]string{"0": "config-key-0", "1": "secret-key-1"}, cfg.Vendors[0].Keys)
	require.Equal(t, map[string]topics.HashData{
		"0": {Length: 15, Salt: "secret-salt-0", Alphabet: "abc"},
		"1": {Length: 12, Salt: "15", Alphabet: ""},
	}, cfg.Vendors[0].HashIDMap)
	require.Equal(t, map[string]string{"system": "secret-system"}, cfg.Vendors[1].Keys)
}

func TestLoadSecretsWithoutFile(t *testing.T) {
	t.Parallel()

	cfg := testConfig()
	require.NoError(t, cfg.loadSecrets(filepath.Join(t.TempDir(), "secrets.yml")))
	require.Equal(t, testConfig(), cfg)
}

func TestLoadSecretsRefusesMistakes(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		content string
		err     error
	}{
		"unknown company": {"other:\n  keys:\n    0: private\n", ErrUnknownCompany},
		"unknown hash id": {"acme.one:\n  salts:\n    7: private\n", ErrUnknownHashID},
		"wrong type":      {"acme.one:\n  keys:\n    0: [private]\n", ErrInvalidSecrets},
		"not yaml":        {"acme.one: [", nil},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			cfg := testConfig()
			err := cfg.loadSecrets(writeSecrets(t, tc.content))
			require.Error(t, err)
			require.NotContains(t, err.Error(), "private")

			if tc.err != nil {
				require.ErrorIs(t, err, tc.err)
			}
		})
	}
}

func TestRedact(t *testing.T) {
	t.Parallel()

	cfg := testConfig()

	printed, err := json.Marshal(cfg.redact())
	require.NoError(t, err)
	require.NotContains(t, string(printed), "config-key")
	require.NotContains(t, string(printed), "config-salt")
	require.Contains(t, string(printed), `"length":15`)
	require.Equal(t, testConfig(), cfg, "the configuration in use keeps its secrets")
}
