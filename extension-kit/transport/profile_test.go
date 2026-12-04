package transport

import (
	"mosaune/extensionkit/configuration"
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
