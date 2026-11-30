package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"mosaune/extensionkit/configuration"
	"mosaune/extensionkit/packageformat"
	"strings"
)

// Optional host-adapter contracts. The generic settings and metadata routes
// depend on these capabilities, not on provider names or credential field names.
type MetadataConfigurationProvider interface {
	ConfigurationOwner() string
	Configuration(context.Context) (configurationBinding, error)
}

type MetadataCredentialProvider interface {
	ReadCredential(context.Context) (string, error)
	WriteCredential(context.Context, string) error
}

// credentialInputError is a refusal the administrator can fix; its message never
// contains the submitted value.
type credentialInputError string

func (e credentialInputError) Error() string { return string(e) }

const (
	errProviderSettingsUnavailable credentialInputError = "Réglages du fournisseur indisponibles. Vérifiez que son paquet est installé et valide dans Extensions."
	errProviderCredentialInvalid   credentialInputError = "Clé invalide. Copiez-la telle que fournie, sans espace ni préfixe."
)

// putProviderCredential serves the legacy single-credential route.
//   - An empty or whitespace-only value is refused: removing a key is DELETE, never a blank PUT.
//   - A provider declaring settings gets its own field rules, and the value is
//     written through that same binding into the declared secret field, so the
//     checked field and the stored field cannot differ and a package replaced
//     meanwhile is detected (conflict) instead of overwritten.
//   - A declared provider whose schema is unavailable is refused: no other
//     provider's limits and no undeclared storage are used as a fallback.
func (c *catalog) putProviderCredential(ctx context.Context, p MetadataProvider, secret string) error {
	// Only the blank check trims; the value itself is left to the declared schema
	// (a "token" field trims, another field keeps the characters as sent).
	if strings.TrimSpace(secret) == "" {
		return errProviderCredentialInvalid
	}
	configurable, ok := p.(MetadataConfigurationProvider)
	if !ok {
		if len(secret) > 2048 || strings.ContainsAny(secret, " \r\n\t") {
			return errProviderCredentialInvalid
		}
		return c.setProviderCredential(ctx, p.Info().ID, secret)
	}
	binding, err := configurable.Configuration(ctx)
	if err != nil {
		return errProviderSettingsUnavailable
	}
	field := ""
	for _, f := range binding.schema.Fields {
		if f.Type != "secret" {
			continue
		}
		if field != "" {
			return credentialInputError("Ce fournisseur déclare plusieurs clés : utilisez son formulaire de réglages.")
		}
		field = f.ID
	}
	if field == "" {
		return credentialInputError("Ce fournisseur ne déclare aucune clé.")
	}
	raw, _ := json.Marshal(secret)
	patch, err := binding.schema.NormalizePatch(configuration.Patch{Values: map[string]json.RawMessage{field: raw}})
	if err != nil {
		return errProviderCredentialInvalid
	}
	return binding.write(ctx, patch)
}

func installedProviderPackage(ctx context.Context, db configuration.Connection, id string, parse func([]byte) (packageformat.Package, error)) (packageformat.Package, error) {
	var raw []byte
	if err := db.QueryRowContext(ctx, "SELECT archive FROM provider_packages WHERE id=?", id).Scan(&raw); err != nil {
		return packageformat.Package{}, err
	}
	return parse(raw)
}

func (p *tmdbProvider) ConfigurationOwner() string { return tmdbConfigurationOwner }

func (p *tmdbProvider) Configuration(ctx context.Context) (configurationBinding, error) {
	return providerPackageConfiguration(ctx, p.db, p.Info().ID, p.ConfigurationOwner(), p.parseProviderPackage)
}

// The signed package is read with the adapter's own trust and profile (parse).
func providerPackageConfiguration(ctx context.Context, db *sql.DB, providerID, owner string, parse func([]byte) (packageformat.Package, error)) (configurationBinding, error) {
	// The signed schema and public settings must come from one database snapshot.
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return configurationBinding{}, err
	}
	defer tx.Rollback()
	pack, err := installedProviderPackage(ctx, tx, providerID, parse)
	if err != nil {
		return configurationBinding{}, err
	}
	if pack.Manifest.Descriptor.ID != owner {
		return configurationBinding{}, configuration.ErrStored
	}
	bound, err := (configuration.SQLStore{DB: tx}).For(owner)
	if err != nil {
		return configurationBinding{}, err
	}
	state, err := bound.Read(ctx)
	if err != nil {
		return configurationBinding{}, err
	}
	state = projectProviderSettings(state, pack.Manifest.Settings)
	if err = tx.Commit(); err != nil {
		return configurationBinding{}, err
	}
	return configurationBinding{
		schema: pack.Manifest.Settings, descriptor: pack.Manifest.Descriptor,
		read: func(context.Context) (configuration.State, error) { return state, nil },
		write: func(ctx context.Context, patch configuration.Patch) error {
			tx, err := db.BeginTx(ctx, nil)
			if err != nil {
				return err
			}
			defer tx.Rollback()
			var checksum string
			if err = tx.QueryRowContext(ctx, "SELECT checksum FROM provider_packages WHERE id=?", providerID).Scan(&checksum); err == sql.ErrNoRows {
				return configuration.ErrConflict
			} else if err != nil {
				return err
			}
			if checksum != pack.Checksum {
				return configuration.ErrConflict
			}
			// Recheck the installed schema here too: dormant rollback fields are
			// retained in storage, but never writable through an older form.
			patch, err = pack.Manifest.Settings.NormalizePatch(patch)
			if err != nil {
				return err
			}
			if patch.Revision == nil {
				revision := state.Revision
				patch.Revision = &revision
			}
			bound, err := (configuration.SQLStore{DB: tx}).For(pack.Manifest.Descriptor.ID)
			if err != nil {
				return err
			}
			if err = bound.Apply(ctx, patch); err != nil {
				return err
			}
			return tx.Commit()
		},
	}, nil
}

// Credentials remain shared with this adapter's legacy metadata endpoint until
// its last consumer is retired. Pausing or removing the executable does not erase them.
func (p *tmdbProvider) ReadCredential(ctx context.Context) (string, error) {
	return tmdbConfiguration(p.db).Secret(ctx, "apiToken")
}
func (p *tmdbProvider) WriteCredential(ctx context.Context, secret string) error {
	patch := configuration.Patch{}
	if secret == "" {
		patch.ClearSecrets = []string{"apiToken"}
	} else {
		raw, _ := json.Marshal(secret)
		patch.Values = map[string]json.RawMessage{"apiToken": raw}
	}
	return tmdbConfiguration(p.db).Apply(ctx, patch)
}
