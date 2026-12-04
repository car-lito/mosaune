package transport

import (
	"mosaune/extensionkit/configuration"
	"net/url"
	"reflect"
	"testing"
)

func redirectProfile(redirects ...string) Profile {
	return Profile{Version: 1, Language: "fr-FR", Region: "FR", Sources: []Source{
		{ID: "images", BaseURL: "https://images.example.test/base", Format: "image", MaxBytes: 1024, TimeoutMS: 1000, Redirects: redirects},
	}}
}

func TestRedirectDeclarations(t *testing.T) {
	if redirectProfile("https://mirror.example.test", "https://other.example.test").Validate(configuration.Schema{}) != nil {
		t.Fatal("valid redirects refused")
	}
	for _, bad := range [][]string{
		{"http://mirror.example.test"},
		{"https://mirror.example.test/"},
		{"https://mirror.example.test/path"},
		{"https://mirror.example.test:8443"},
		{"https://user@mirror.example.test"},
		{"https://mirror.example.test?x=1"},
		{"https://mirror.example.test#x"},
		{"https://Mirror.example.test"},
		{"https://images.example.test"}, // the source's own origin
		{"https://mirror.example.test", "https://mirror.example.test"},
		{"https://a.test", "https://b.test", "https://c.test", "https://d.test", "https://e.test"},
		{""},
	} {
		if redirectProfile(bad...).Validate(configuration.Schema{}) == nil {
			t.Fatal("redirect accepted", bad)
		}
	}
	// A credential is never sent towards another origin.
	schema := configuration.Schema{Version: 1, Title: "t", Fields: []configuration.Field{{ID: "token", Label: "Jeton", Type: "secret", MinLength: 8, MaxLength: 200, Format: "token"}}}
	p := redirectProfile("https://mirror.example.test")
	p.Sources[0].Format, p.Sources[0].Auth, p.Sources[0].Credential = "json", "bearer", "token"
	if p.Validate(schema) == nil {
		t.Fatal("redirect declared on an authenticated source")
	}
	p.Sources[0].Redirects = nil
	if p.Validate(schema) != nil {
		t.Fatal("authenticated source refused", p.Validate(schema))
	}
}

func TestHostsIncludeRedirects(t *testing.T) {
	p := redirectProfile("https://mirror.example.test")
	p.Sources = append(p.Sources, Source{ID: "api", BaseURL: "https://mirror.example.test", Format: "json", MaxBytes: 10, TimeoutMS: 1000})
	if got := p.Hosts(); !reflect.DeepEqual(got, []string{"images.example.test", "mirror.example.test"}) {
		t.Fatal(got)
	}
}

func TestRedirectDomains(t *testing.T) {
	scoped := func(domains ...string) Profile {
		p := redirectProfile("https://archive.example.test")
		p.Sources[0].RedirectDomains = domains
		return p
	}
	if err := scoped("archive.example.test").Validate(configuration.Schema{}); err != nil {
		t.Fatal("declared domain refused", err)
	}
	// The source's own origin may also widen to its subdomains.
	if err := scoped("images.example.test").Validate(configuration.Schema{}); err != nil {
		t.Fatal("own domain refused", err)
	}
	for _, bad := range [][]string{
		{"example.test"},             // not an exact origin of the source
		{"other.example.test"},       // idem
		{"*.archive.example.test"},   // no wildcard syntax
		{".archive.example.test"},    // not normalized
		{"archive.example.test."},    // idem
		{"Archive.example.test"},     // idem
		{"archive.example.test:443"}, // no port
		{"archive.example.test", "archive.example.test"},
		{""},
	} {
		if scoped(bad...).Validate(configuration.Schema{}) == nil {
			t.Fatal("redirect domain accepted", bad)
		}
	}
	// Bare suffixes and addresses are refused even when declared as origins.
	for _, d := range []string{"test", "10.0.0.1"} {
		p := redirectProfile("https://" + d)
		p.Sources[0].RedirectDomains = []string{d}
		if p.Validate(configuration.Schema{}) == nil {
			t.Fatal("too broad or numeric domain accepted", d)
		}
	}
	// No credential is ever sent towards a subdomain either.
	schema := configuration.Schema{Version: 1, Title: "t", Fields: []configuration.Field{{ID: "token", Label: "Jeton", Type: "secret", MinLength: 8, MaxLength: 200, Format: "token"}}}
	p := scoped("images.example.test")
	p.Sources[0].Redirects = nil
	p.Sources[0].Format, p.Sources[0].Auth, p.Sources[0].Credential = "json", "bearer", "token"
	if p.Validate(schema) == nil {
		t.Fatal("redirect domain declared on an authenticated source")
	}
	// Hops: label boundaries, https on the default port only.
	s := scoped("archive.example.test").Sources[0]
	for raw, want := range map[string]bool{
		"https://ia800100.us.archive.example.test/x.jpg": true,
		"https://IA800100.US.Archive.Example.Test/x.jpg": true,
		"https://archive.example.test/x":                 true, // declared exact origin
		"https://images.example.test/y":                  true, // own origin
		"https://evilarchive.example.test/x":             false,
		"https://archive.example.test.attacker.test/x":   false,
		"https://x.archive.example.test:8443/x":          false,
		"http://x.archive.example.test/x":                false,
		"https://user@x.archive.example.test/x":          false,
		"https://x.images.example.test/x":                false, // own domain not declared
	} {
		u, _ := url.Parse(raw)
		if s.RedirectAllowed(u) != want {
			t.Fatal("hop", raw, want)
		}
	}
	// Consent shows the scope.
	if got := scoped("archive.example.test").Hosts(); !reflect.DeepEqual(got, []string{"images.example.test", "archive.example.test", "*.archive.example.test"}) {
		t.Fatal(got)
	}
}
