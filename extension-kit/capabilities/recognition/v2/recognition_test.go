package recognition

import (
	"testing"

	v1 "mosaune/extensionkit/capabilities/recognition/v1"
)

func TestDecisionsAreRequiredAndBounded(t *testing.T) {
	f := Formats{Extensions: []string{".mkv"}}
	q := Query{Paths: []string{"Show/S01E02.mkv", "notes.txt"}}
	ok := Result{Items: []Item{{Accepted: true, Title: "Episode", Series: "Show", Season: 1, Episode: 2, Work: &Work{Title: "Show", Part: true}, Identification: Automatic}, {}}}
	if err := ok.Validate(q, f); err != nil {
		t.Fatal(err)
	}
	for name, item := range map[string]Item{
		"missing work":            {Accepted: true, Title: "Episode", Identification: Automatic},
		"missing identification":  {Accepted: true, Title: "Episode", Work: &Work{Title: "Show"}},
		"unknown identification":  {Accepted: true, Title: "Episode", Work: &Work{Title: "Show"}, Identification: "maybe"},
		"automatic without title": {Accepted: true, Title: "Episode", Work: &Work{Part: true}, Identification: Automatic},
		"blank work title":        {Accepted: true, Title: "Episode", Work: &Work{Title: "  "}, Identification: Manual},
		"control in work title":   {Accepted: true, Title: "Episode", Work: &Work{Title: "a\nb"}, Identification: Manual},
		"invalid base fields":     {Accepted: true, Title: "", Work: &Work{}, Identification: Manual},
	} {
		bad := Result{Items: []Item{item, {}}}
		if bad.Validate(q, f) == nil {
			t.Fatal("accepted:", name)
		}
	}
	// A rejected file carries no decision either.
	bad := Result{Items: []Item{ok.Items[0], {Work: &Work{}}}}
	if bad.Validate(q, f) == nil {
		t.Fatal("decision on rejected file accepted")
	}
	// Manual and local decisions need no title.
	for _, mode := range []string{Manual, Local} {
		r := Result{Items: []Item{{Accepted: true, Title: "Episode", Work: &Work{}, Identification: mode}, {}}}
		if err := r.Validate(q, f); err != nil {
			t.Fatal(mode, err)
		}
	}
}

func TestVersionOneRepliesCarryNoDecision(t *testing.T) {
	up := Upgrade(v1.Result{Items: []v1.Item{{Accepted: true, Title: "Film", Year: 2001}, {}}})
	if up.Items[0].Work != nil || up.Items[0].Identification != "" || up.Items[0].Title != "Film" || up.Items[0].Year != 2001 {
		t.Fatal(up)
	}
	// Such a reply is not a valid version 2 reply: absence is not a choice.
	if up.Validate(Query{Paths: []string{"a.mkv", "b.txt"}}, Formats{Extensions: []string{".mkv"}}) == nil {
		t.Fatal("version 1 reply passed as version 2")
	}
}
