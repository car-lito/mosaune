package main

import (
	"context"
	"database/sql"
	"errors"
	musicresults "mosaune/extensionkit/capabilities/musicresults/v1"
	visual "mosaune/extensionkit/capabilities/visual/v1"
	"mosaune/extensionkit/packageformat"
	bundled "mosaune/extensionkit/providers/musicbrainz"
	"mosaune/extensionkit/registry"
	"strings"
	"sync"
)

// Official MusicBrainz migration (E3 lot 2c, step 3, Refs #3). Until then
// MusicBrainz has no package: the host's adapter serves it with the
// music-results component chosen in Musique. The slot accepts one kind of
// package, a metadata.v1 release:
//   - signed by an official key (never a community key);
//   - of exactly the official identity (provider musicbrainz, module
//     mosaune.musicbrainz-provider; packageformat.ValidateOfficialGeneric);
//   - for a module no other provider or component owns (claimModule).
//
// The migration is an explicit installation, never automatic. It keeps the
// administrator's choices:
//   - a replacement music-results component is never bypassed: the package is
//     refused while one is chosen (the package carries its own interpretation);
//   - the module starts active only if the supplied component is chosen and
//     active; a paused or removed component gives a paused module;
//   - the host's fixed network grant is not a consent: the package waits for
//     the administrator's consent to metadata.http.v1;
//   - a provider left out of the composition (-providers) stays out.
//
// The switch is atomic for stored data and operations (#16, #17):
//   - the album cover references stored by the built-in adapter are converted
//     to the package's form in the installation's transaction, with their
//     cached images; other providers and chosen images are not touched;
//   - the built-in adapter's operations are leased by its lifecycle. The
//     installation holds that lifecycle across its write, then cancels every
//     operation: a result either committed before, or is refused.
//
// Once the official module was installed, the slot stays on the generic
// adapter: after a removal nothing is served until a reinstallation (paused,
// without consent), and an unreadable package is reported, never replaced by
// the built-in adapter.

var errMusicResultsReplaced = errors.New("Un autre composant « Albums et artistes » est choisi dans Musique. Le paquet MusicBrainz ne l’utiliserait pas : revenez d’abord au composant fourni avec Mosaune, ou gardez l’adaptateur actuel. Rien n’a été modifié.")

// musicBrainzSlot reports whether the slot runs on the generic adapter (its
// official module was installed once) and the checksum of the readable
// installed package ("" when absent or unreadable).
func musicBrainzSlot(c *catalog) (string, bool) {
	if c.db == nil {
		return "", false
	}
	ctx := context.Background()
	var migrated bool
	if err := c.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM provider_packages WHERE id=?) OR EXISTS(SELECT 1 FROM provider_modules WHERE module=?)`, bundled.ProviderID, bundled.ModuleID).Scan(&migrated); err != nil {
		// Unknown state: the generic adapter reports it; the built-in adapter
		// is never a silent fallback.
		return "", true
	}
	if !migrated {
		return "", false
	}
	pack, err := musicBrainzHost(c, c.officialKeys).installed(ctx)
	if err != nil {
		return "", true
	}
	return pack.Checksum, true
}

func musicBrainzHost(c *catalog, keys func() []trustedKey) providerPackageHost {
	return providerPackageHost{db: c.db, provider: bundled.ProviderID, validate: bundled.PackageProfile, keys: keys}
}

func newMusicBrainzGeneric(c *catalog) *genericProvider {
	p := newGenericProvider(c, bundled.ProviderID)
	p.validate, p.keys, p.repositoryIDs = bundled.PackageProfile, c.officialKeys, []string{bundled.ModuleID}
	return p
}

// musicBrainzSlotState belongs to the built-in adapter: once its package is
// installed, or once it is stopped, it accepts no package command any more.
type musicBrainzSlotState struct {
	mu     sync.Mutex
	closed bool
	moved  bool
}

func (p *musicBrainzProvider) stopped() bool {
	p.slot.mu.Lock()
	defer p.slot.mu.Unlock()
	return p.slot.closed || p.slot.moved
}

func (p *musicBrainzProvider) packageHost() providerPackageHost {
	keys := officialProviderKeys
	if p.keys != nil {
		keys = p.keys
	}
	h := musicBrainzHost(p.owner, keys)
	h.db = p.db
	h.guard = func(ctx context.Context, tx *sql.Tx, _ bool) (bool, error) {
		return musicBrainzMigration(ctx, tx, p.owner.extensionSafeMode)
	}
	h.migrate = migrateMusicBrainzArtwork
	return h
}

func (p *musicBrainzProvider) lifecycle() *providerLifecycle { return &p.state }

// migrateMusicBrainzArtwork converts, in the installation's transaction, the
// album cover references stored by the built-in adapter (a release, or a
// release and its group) to the form the package produces for the same album
// (visual:release/<reference>). Only MusicBrainz works with a valid former
// reference change; the cached image follows its reference, so it stays
// available offline. Chosen images (poster_choices) do not use references.
func migrateMusicBrainzArtwork(ctx context.Context, tx *sql.Tx) error {
	rows, err := tx.QueryContext(ctx, `SELECT id,artwork_ref FROM works WHERE kind='music' AND artwork_ref<>'' AND json_extract(data,'$.provider')=?`, bundled.ProviderID)
	if err != nil {
		return err
	}
	type change struct{ id, ref string }
	changes := []change{}
	for rows.Next() {
		var c change
		if err = rows.Scan(&c.id, &c.ref); err != nil {
			rows.Close()
			return err
		}
		if !strings.HasPrefix(c.ref, visual.Prefix) && (musicresults.VisualQuery{Operation: "artwork", Ref: c.ref}).Validate() == nil {
			changes = append(changes, c)
		}
	}
	rows.Close()
	if err = rows.Err(); err != nil {
		return err
	}
	for _, c := range changes {
		next := visual.Prefix + "release/" + c.ref
		if _, err = tx.ExecContext(ctx, `UPDATE works SET artwork_ref=? WHERE id=? AND artwork_ref=?`, next, c.id, c.ref); err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, `UPDATE OR IGNORE provider_cache SET key=? WHERE provider=? AND key=?`, "visual-image:v2:"+next, bundled.ProviderID, "visual-image:v2:"+c.ref); err != nil {
			return err
		}
	}
	return nil
}

// musicBrainzMigration reads, in the write transaction (or the database for a
// preview), whether the package may replace the built-in adapter and whether
// its module starts active.
func musicBrainzMigration(ctx context.Context, q registry.Connection, safeMode bool) (bool, error) {
	official, err := recognitionID("music-results")
	if err != nil {
		return false, err
	}
	var selected string
	err = q.QueryRowContext(ctx, `SELECT id FROM recognition_selection WHERE kind='music-results'`).Scan(&selected)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil // no component chosen: the module starts paused
	}
	if err != nil {
		return false, err
	}
	if selected != official {
		return false, errMusicResultsReplaced
	}
	s, err := (registry.SQLStore{DB: q}).Load(ctx)
	if err != nil {
		return false, err
	}
	entry, ok := registryEntryFor(s, selected)
	var stored bool
	if err = q.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM recognition_packages WHERE id=? AND kind='music-results')`, selected).Scan(&stored); err != nil {
		return false, err
	}
	return ok && entry.Enabled && stored && !safeMode, nil
}

func (p *musicBrainzProvider) parseProviderPackage(raw []byte) (packageformat.Package, error) {
	if p.db == nil {
		return packageformat.Package{}, errors.New("Catalogue indisponible.")
	}
	pack, _, err := p.packageHost().parse(raw)
	if err != nil {
		return pack, err
	}
	// Shown at once in the preview; checked again in the write transaction.
	if _, err = musicBrainzMigration(context.Background(), p.db, p.owner.extensionSafeMode); err != nil {
		return packageformat.Package{}, err
	}
	return pack, nil
}

func (p *musicBrainzProvider) packageSigner() string {
	keys := p.packageHost().keys()
	if len(keys) == 0 {
		return ""
	}
	return keys[0].Label
}

func (p *musicBrainzProvider) packageState(ctx context.Context) (providerPackageState, error) {
	state, err := p.packageHost().state(ctx, nil)
	state.Builtin = true
	return state, err
}

func (p *musicBrainzProvider) installedPackage(ctx context.Context) (packageformat.Package, error) {
	return p.packageHost().installed(ctx)
}

// musicBrainzWanted: the built-in adapter has no package; the migration
// guard alone decides the activation.
func musicBrainzWanted(bool) bool { return true }

func (p *musicBrainzProvider) packageActivation(ctx context.Context) (bool, error) {
	return p.packageHost().activation(ctx, musicBrainzWanted)
}

// installPackage stores the first MusicBrainz package after its startup
// check. This adapter then stops serving; the catalogue recomposes the slot
// on the generic adapter, which loads the stored choices.
func (p *musicBrainzProvider) installPackage(ctx context.Context, pack packageformat.Package, expected string, rollback bool) error {
	p.slot.mu.Lock()
	defer p.slot.mu.Unlock()
	if p.slot.closed || p.slot.moved {
		return errProviderReplaced
	}
	if rollback {
		return errors.New("Aucune version précédente de MusicBrainz à restaurer.")
	}
	if p.owner.extensionSafeMode {
		return errors.New("Quittez le mode de secours pour installer ou restaurer un module.")
	}
	// No result of this adapter commits during the installation's write
	// (commitProviderState waits for this lock); after a success, every
	// operation is cancelled and refused at its commit (#16).
	p.state.mu.Lock()
	defer p.state.mu.Unlock()
	if p.state.closed {
		return errProviderReplaced
	}
	candidate, _, err := p.packageHost().install(ctx, pack, expected, false, musicBrainzWanted)
	if err != nil {
		return err
	}
	_ = candidate.Close()
	p.state.closed = true
	for _, cancel := range p.state.calls {
		cancel(errProviderReplaced)
	}
	p.slot.moved = true
	return nil
}

func (p *musicBrainzProvider) rollbackPackage(context.Context, string, string) error {
	return errors.New("Aucune version précédente de MusicBrainz à restaurer.")
}

func (p *musicBrainzProvider) removePackage(context.Context, string) error {
	return errors.New("Aucun paquet MusicBrainz n’est installé : l’adaptateur intégré n’en utilise pas.")
}

func (p *musicBrainzProvider) repositoryPackageIDs() []string {
	return []string{bundled.ModuleID}
}
