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
	// Bare suffixes, public suffixes (ICANN and private) and addresses are
	// refused even when declared as origins (#15).
	for _, d := range []string{"test", "10.0.0.1", "co.uk", "com.au", "github.io", "blogspot.com", "org"} {
		p := redirectProfile("https://" + d)
		p.Sources[0].RedirectDomains = []string{d}
		if p.Validate(configuration.Schema{}) == nil {
			t.Fatal("too broad or numeric domain accepted", d)
		}
	}
	// Ordinary registrable domains stay accepted, also under those suffixes.
	for _, d := range []string{"archive.org", "bbc.co.uk", "abc.net.au", "projet.github.io", "exemple.invalid"} {
		p := redirectProfile("https://" + d)
		p.Sources[0].RedirectDomains = []string{d}
		if err := p.Validate(configuration.Schema{}); err != nil {
			t.Fatal("ordinary domain refused", d, err)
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

// Review of 0.0.120 (#15): a public suffix, ICANN or private, is never a
// redirect scope, even declared as an exact origin of the source.
func TestReview120PublicSuffixScope(t *testing.T) {
	for _, domain := range []string{"co.uk", "com.au", "github.io"} {
		t.Run(domain, func(t *testing.T) {
			p := Profile{Version: 1, Language: "fr-FR", Region: "FR", Sources: []Source{{ID: "images", BaseURL: "https://images.example.test", Format: "image", MaxBytes: 1024, TimeoutMS: 1000, Redirects: []string{"https://" + domain}, RedirectDomains: []string{domain}}}}
			if p.Validate(configuration.Schema{Version: 1, Title: "Essai"}) == nil {
				u, _ := url.Parse("https://unrelated-tenant." + domain + "/image.jpg")
				t.Errorf("public suffix accepted: %s; unrelated tenant redirect allowed=%v", domain, p.Sources[0].RedirectAllowed(u))
			}
		})
	}
}

// The list's wildcard and exception rules apply ("*.ck", "!www.ck"), and a
// registrable domain under a public suffix keeps its own subdomains only.
func TestPublicSuffixRules(t *testing.T) {
	scope := func(domain string) Profile {
		return Profile{Version: 1, Language: "fr-FR", Region: "FR", Sources: []Source{{ID: "images", BaseURL: "https://images.example.test", Format: "image", MaxBytes: 1024, TimeoutMS: 1000, Redirects: []string{"https://" + domain}, RedirectDomains: []string{domain}}}}
	}
	for domain, valid := range map[string]bool{"foo.ck": false, "www.ck": true, "bbc.co.uk": true, "projet.github.io": true, "archive.org": true, "archive.example.test": true} {
		if (scope(domain).Validate(configuration.Schema{}) == nil) != valid {
			t.Fatal("public suffix rule", domain, valid)
		}
	}
	s := scope("bbc.co.uk").Sources[0]
	for raw, want := range map[string]bool{"https://news.bbc.co.uk/x.jpg": true, "https://unrelated-tenant.co.uk/x.jpg": false, "https://evilbbc.co.uk/x.jpg": false} {
		u, _ := url.Parse(raw)
		if s.RedirectAllowed(u) != want {
			t.Fatal("hop", raw, want)
		}
	}
}
