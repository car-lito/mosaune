// package-provider builds and signs the package of an official provider slot
// from its compiled module: TMDB (extension-kit/providers/tmdb/source, 0.9.0
// or later) or MusicBrainz (extension-kit/providers/musicbrainz/source, 1.0.0
// or later). Both run on the generic adapter (metadata.v1): the manifest is
// the provider's GenericManifest, and the archive actually produced is read
// back and started before it is written. Published archives are never
// overwritten.
package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"flag"
	"fmt"
	"io"
	"mosaune/extensionkit/providers/musicbrainz"
	"mosaune/extensionkit/providers/tmdb"
	"os"
	"strings"
)

func main() {
	if err := run(os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(args []string, out io.Writer) error {
	flags := flag.NewFlagSet("package-provider", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	keyPath := flags.String("key", "", "private signing key (never committed)")
	public := flags.String("public", "", "write or verify pinned public key")
	create := flags.Bool("create-key", false, "create a new key only if absent")
	target := flags.String("out", "", "package path (must not exist)")
	codePath := flags.String("code", "", "Wasm program path")
	release := flags.String("version", "", "provider version (TMDB 0.9.0, MusicBrainz 1.0.0 or later)")
	provider := flags.String("provider", tmdb.ProviderID, "official slot: tmdb or musicbrainz")
	// Options of the tmdb.v1 releases (0.4.0–0.8.0), kept only to refuse them.
	surface := flags.String("discovery", "", "")
	withTransport := flags.Bool("transport", false, "")
	withIdentifiers := flags.Bool("identifiers", false, "")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if *surface != "" || *withTransport || *withIdentifiers {
		return errors.New("Les options -discovery, -transport et -identifiers fabriquaient des paquets tmdb.v1 ; la source actuelle sert l’adaptateur générique et déclare tout dans son manifeste.")
	}
	releases := map[string]func(string, []byte, ed25519.PrivateKey) ([]byte, error){tmdb.ProviderID: tmdb.Release, musicbrainz.ProviderID: musicbrainz.Release}
	build, ok := releases[*provider]
	if !ok {
		return errors.New("Fournisseur officiel inconnu : tmdb ou musicbrainz.")
	}
	if *keyPath == "" || *public == "" {
		return errors.New("key and public paths required")
	}
	key, err := signingKey(*keyPath, *create)
	if err != nil {
		return err
	}
	pub := base64.StdEncoding.EncodeToString(key.Public().(ed25519.PublicKey))
	existing, e := os.ReadFile(*public)
	if e == nil && strings.TrimSpace(string(existing)) != pub {
		return errors.New("public key differs; rotation must be explicit")
	}
	if e != nil && !os.IsNotExist(e) {
		return e
	}
	if *target == "" {
		if e != nil {
			return os.WriteFile(*public, []byte(pub), 0644)
		}
		return nil
	}
	if *release == "" || *codePath == "" {
		return errors.New("version and code required")
	}
	// Refuse before any work: a published archive is never replaced.
	if _, err = os.Stat(*target); err == nil {
		return fmt.Errorf("%s existe déjà ; une archive publiée n’est jamais remplacée.", *target)
	} else if !os.IsNotExist(err) {
		return err
	}
	code, err := os.ReadFile(*codePath)
	if err != nil {
		return err
	}
	data, err := build(*release, code, key)
	if err != nil {
		return err
	}
	f, err := os.OpenFile(*target, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0644)
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		_ = os.Remove(*target)
		return err
	}
	if e != nil { // pin the public key only once a package was produced
		if err = os.WriteFile(*public, []byte(pub), 0644); err != nil {
			return err
		}
	}
	fmt.Fprintln(out, "Paquet signé créé et vérifié :", *target)
	return nil
}

func signingKey(path string, create bool) (ed25519.PrivateKey, error) {
	raw, err := os.ReadFile(path)
	if os.IsNotExist(err) && create {
		_, key, e := ed25519.GenerateKey(rand.Reader)
		if e != nil {
			return nil, e
		}
		raw = []byte(base64.StdEncoding.EncodeToString(key))
		f, e := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if e != nil {
			return nil, e
		}
		_, e = f.Write(raw)
		f.Close()
		if e != nil {
			return nil, e
		}
		err = nil
	}
	if err != nil {
		return nil, err
	}
	key, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(raw)))
	if err != nil || len(key) != ed25519.PrivateKeySize {
		return nil, errors.New("invalid signing key")
	}
	return ed25519.PrivateKey(key), nil
}
