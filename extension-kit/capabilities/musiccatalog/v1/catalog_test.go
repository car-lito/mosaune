package musiccatalog

import (
	presentation "mosaune/extensionkit/presentation/v1"
	"strings"
	"testing"
)

func TestQueries(t *testing.T) {
	valid := map[string]Query{
		OpSearch:  {Text: "Lumière", Language: "fr", Page: 2},
		OpMatch:   {Title: "Lumière", Artist: "Camille", Language: "fr", Page: 1},
		OpRelease: {ID: "e-1", Language: "fr", Page: 1},
		OpLink:    {Link: "https://example.test/edition/e-1", Language: "fr", Page: 1},
		OpSimilar: {ID: "e-1", Language: "fr", Page: 3},
		OpShelf:   {Shelf: "a-venir", ID: "a-1", Date: "2026-12-04", Language: "fr", Page: 1},
		OpProfile: {ID: "a-1", Language: "fr", Page: 1},
		OpArtists: {Text: "Camille", Language: "fr", Page: 1},
	}
	for op, q := range valid {
		if err := q.Validate(op); err != nil {
			t.Fatal(op, err)
		}
	}
	for op, q := range map[string]Query{
		OpSearch:  {Text: " ", Language: "fr", Page: 1},
		OpMatch:   {Title: "L", Language: "fr", Page: 1},
		OpRelease: {ID: "../x", Language: "fr", Page: 1},
		OpLink:    {Link: "https://e.test", ID: "e-1", Language: "fr", Page: 1},
		OpSimilar: {ID: "e-1", Text: "x", Language: "fr", Page: 1},
		OpShelf:   {Shelf: "a-venir", Date: "demain", Language: "fr", Page: 1},
		OpProfile: {ID: "a-1", Language: "", Page: 1},
		OpArtists: {Text: "Camille", Language: "fr", Page: 2},
		"posters": {ID: "e-1", Language: "fr", Page: 1},
	} {
		if q.Validate(op) == nil {
			t.Fatal("accepted", op)
		}
	}
	if (Query{Text: "a\nb", Language: "fr", Page: 1}).Validate(OpSearch) == nil || (Query{Text: "x", Language: "fr", Page: 51}).Validate(OpSearch) == nil {
		t.Fatal("bounds")
	}
}

func TestResults(t *testing.T) {
	q := Query{ID: "e-1", Language: "fr", Page: 1}
	release := Release{ID: "e-1", Title: "Lumière", Tracks: []Track{{Title: "Aube", Number: 1, Duration: 200}}}
	if (Result{Page: 1, Pages: 1, Releases: []Release{release}}).Validate(OpRelease, q) != nil {
		t.Fatal("valid release refused")
	}
	search := Query{Text: "Lumière", Language: "fr", Page: 1}
	for name, c := range map[string]struct {
		op string
		q  Query
		r  Result
	}{
		"tracks in a list":     {OpSearch, search, Result{Page: 1, Pages: 1, Releases: []Release{release}}},
		"duplicate":            {OpSearch, search, Result{Page: 1, Pages: 1, Releases: []Release{{ID: "e-1", Title: "A"}, {ID: "e-1", Title: "B"}}}},
		"wrong page":           {OpSearch, search, Result{Page: 2, Pages: 2}},
		"too many pages":       {OpSearch, search, Result{Page: 1, Pages: 51}},
		"artist outside":       {OpSearch, search, Result{Page: 1, Pages: 1, Artist: &Artist{ID: "a-1", Name: "A"}}},
		"profile of another":   {OpProfile, Query{ID: "a-1", Language: "fr", Page: 1}, Result{Page: 1, Pages: 1, Artist: &Artist{ID: "a-2", Name: "B"}}},
		"link without id":      {OpLink, Query{Link: "https://e.test/x", Language: "fr", Page: 1}, Result{Page: 1, Pages: 1}},
		"invalid person":       {OpArtists, Query{Text: "Camille", Language: "fr", Page: 1}, Result{Page: 1, Pages: 1, Artists: []Person{{ID: "bad id", Name: "A"}}}},
		"releases for artists": {OpArtists, Query{Text: "Camille", Language: "fr", Page: 1}, Result{Page: 1, Pages: 1, Releases: []Release{{ID: "e-1", Title: "A"}}}},
		"long title":           {OpSearch, search, Result{Page: 1, Pages: 1, Releases: []Release{{ID: "e-1", Title: strings.Repeat("a", 501)}}}},
	} {
		if c.r.Validate(c.op, c.q) == nil {
			t.Fatal("accepted:", name)
		}
	}
}

// E3 lot 2c (#15): a release may carry the module's own presentation (any
// label, keywords, preview format), validated by presentation/v1.
func TestReleasePresentation(t *testing.T) {
	search := Query{Text: "Lumière", Language: "fr", Page: 1}
	with := func(p *presentation.Result) Result {
		return Result{Page: 1, Pages: 1, Releases: []Release{{ID: "e-1", Title: "Lumière", Presentation: p}}}
	}
	square := &presentation.Preview{AspectRatio: 1, Shape: "rectangle", Fit: "cover"}
	for _, p := range []*presentation.Result{nil, {Version: 1, Label: "Single"}, {Version: 1, Label: "Pièce sonore", Keywords: []string{"Field recording"}, Preview: square}} {
		if err := with(p).Validate(OpSearch, search); err != nil {
			t.Fatal("presentation refused", p, err)
		}
	}
	for _, p := range []*presentation.Result{{Version: 2, Label: "Album"}, {Version: 1, Label: " "}, {Version: 1, Label: strings.Repeat("x", 41)}, {Version: 1, Label: "A", Keywords: []string{"a", "b", "c", "d"}}, {Version: 1, Label: "A", Preview: &presentation.Preview{AspectRatio: 9, Shape: "rectangle", Fit: "cover"}}} {
		if with(p).Validate(OpSearch, search) == nil {
			t.Fatal("invalid presentation accepted", p)
		}
	}
}
