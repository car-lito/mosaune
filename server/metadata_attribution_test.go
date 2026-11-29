package main

import (
	"context"
	"testing"
)

func TestAttributionLogoIsDeclaredAndLocal(t *testing.T) {
	for _, ok := range []string{"/tmdb-logo.svg", "/source-2.png"} {
		if !validAttributionLogo(ok) {
			t.Fatal("refused", ok)
		}
	}
	for _, bad := range []string{"", "tmdb-logo.svg", "https://example.com/a.svg", "//example.com/a.svg", "/../a.svg", "/a/b.svg", "/.svg", "/a.gif", "/A.svg", "/a..svg"} {
		if validAttributionLogo(bad) {
			t.Fatal("accepted", bad)
		}
	}
	c, _ := testCatalog(t)
	logos := map[string]string{}
	for _, info := range c.providerInfo(context.Background()) {
		logos[info.ID] = info.AttributionLogo
	}
	if logos["tmdb"] != "/tmdb-logo.svg" || logos["musicbrainz"] != "" {
		t.Fatal("logos not declared by their providers", logos)
	}
}
