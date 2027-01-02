package config

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"

	"github.com/knadh/koanf/parsers/yaml"
	"github.com/knadh/koanf/providers/file"
	"github.com/knadh/koanf/v2"
	"github.com/snapp-incubator/soteria/internal/topics"
)

// redacted replaces a secret in the printed configuration.
const redacted = "<redacted>"

var (
	ErrUnknownCompany = errors.New("no vendor has this company")
	ErrInvalidSecrets = errors.New("every company needs a map of keys and a map of salts, with text values")
	ErrUnknownHashID  = errors.New("the vendor has no such entry in its hashid_map")
)

// vendorSecrets are the secrets of one vendor, kept apart from its configuration.
type vendorSecrets struct {
	Keys  map[string]string `koanf:"keys"`
	Salts map[string]string `koanf:"salts"`
}

// loadSecrets adds the secrets in the file at path to the vendors, by company.
// A missing file is not an error, because the secrets may be in the configuration.
func (c *Config) loadSecrets(path string) error {
	k := koanf.New(".")

	if err := k.Load(file.Provider(path), yaml.Parser()); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}

		return fmt.Errorf("cannot load %s: %w", path, err)
	}

	var all map[string]vendorSecrets

	if err := k.UnmarshalWithConf("", &all, koanf.UnmarshalConf{
		Tag:           "koanf",
		FlatPaths:     false,
		DecoderConfig: nil,
	}); err != nil {
		// The decoder's error quotes the value, which is a secret.
		return fmt.Errorf("cannot read %s: %w", path, ErrInvalidSecrets)
	}

	for company, secrets := range all {
		if err := c.addSecrets(company, secrets); err != nil {
			return fmt.Errorf("secrets of company %q: %w", company, err)
		}
	}

	return nil
}

func (c *Config) addSecrets(company string, secrets vendorSecrets) error {
	for i := range c.Vendors {
		vendor := &c.Vendors[i]
		if vendor.Company != company {
			continue
		}

		if vendor.Keys == nil {
			vendor.Keys = make(map[string]string, len(secrets.Keys))
		}

		maps.Copy(vendor.Keys, secrets.Keys)

		for id, salt := range secrets.Salts {
			data, ok := vendor.HashIDMap[id]
			if !ok {
				return fmt.Errorf("%w: %s", ErrUnknownHashID, id)
			}

			data.Salt = salt
			vendor.HashIDMap[id] = data
		}

		return nil
	}

	return ErrUnknownCompany
}

// redact returns a copy of the configuration without its keys and salts, to print.
func (c *Config) redact() Config {
	vendors := make([]Vendor, len(c.Vendors))

	for i, vendor := range c.Vendors {
		keys := make(map[string]string, len(vendor.Keys))
		for id := range vendor.Keys {
			keys[id] = redacted
		}

		hashIDs := make(map[string]topics.HashData, len(vendor.HashIDMap))
		for id, data := range vendor.HashIDMap {
			data.Salt = redacted
			hashIDs[id] = data
		}

		vendor.Keys = keys
		vendor.HashIDMap = hashIDs
		vendors[i] = vendor
	}

	printed := *c
	printed.Vendors = vendors

	return printed
}
