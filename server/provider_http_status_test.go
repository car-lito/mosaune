package main

import (
	"strings"
	"testing"
)

// A busy source (MusicBrainz sheds search load with 503) asks the user to
// retry later; other statuses stay plain. No provider name either way.
func TestProviderHTTPStatusMessage(t *testing.T) {
	for _, status := range []int{429, 503} {
		msg := (&providerHTTPStatusError{status}).Error()
		if !strings.Contains(msg, "surchargée") || !strings.Contains(msg, "Réessayez") {
			t.Fatal(status, msg)
		}
	}
	for _, status := range []int{404, 500, 502} {
		if msg := (&providerHTTPStatusError{status}).Error(); !strings.HasPrefix(msg, "Source indisponible") {
			t.Fatal(status, msg)
		}
	}
}
