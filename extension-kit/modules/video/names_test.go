package video

import (
	recognition "mosaune/extensionkit/capabilities/recognition/v2"
	"testing"
)

func TestFamiliesDeclareTheirWorkRules(t *testing.T) {
	for _, c := range []struct {
		kind, path, title, mode string
		part                    bool
	}{
		{"films", "Un film (2001).mkv", "Un film", recognition.Automatic, false},
		{"series", "Show/Saison 1/Show S01E02 Titre.mkv", "Show", recognition.Automatic, true},
		{"series", "Show S01E02-E03.mkv", "Show", recognition.Local, true},
		{"series", "Saison 1/S01E02.mkv", "", recognition.Manual, true},
		{"series", "Bonus.mkv", "", recognition.Manual, false},
		{"series", "Show S01E00.mkv", "Show", recognition.Automatic, false},
	} {
		m := Identify(c.kind, c.path)
		if m.Work == nil || m.Work.Title != c.title || m.Work.Part != c.part || m.Identification != c.mode {
			t.Fatalf("%s: %+v %+v", c.path, m, m.Work)
		}
	}
}
