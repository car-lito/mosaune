package visual

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestQuery(t *testing.T) {
	if (Query{Ref: "visual:portrait/p-1", State: json.RawMessage(`"a"`), Status: 200, Body: json.RawMessage(`{}`)}).Validate() != nil {
		t.Fatal("valid query refused")
	}
	for _, q := range []Query{
		{Ref: "portrait/p-1"},
		{Ref: "visual:"},
		{Ref: "visual:../x"},
		{Ref: "visual:a b"},
		{Ref: "visual:" + strings.Repeat("a", 201)},
		{Ref: "visual:a", State: json.RawMessage(`{`)},
		{Ref: "visual:a", Status: 500},
		{Ref: "visual:a", Body: json.RawMessage(`"` + strings.Repeat("a", MaxBody) + `"`)},
	} {
		if q.Validate() == nil {
			t.Fatal("query accepted", q.Ref, q.Status)
		}
	}
}

func TestStep(t *testing.T) {
	credit := &Credit{Author: "A", License: "CC BY 4.0", Page: "https://example.test/page"}
	for _, s := range []Step{
		{Missing: true},
		{Fetch: &Fetch{Source: "api", Path: "/x", Query: map[string]string{"q": "v"}}},
		{Fetch: &Fetch{Source: "img", Path: "/x.jpg", Image: true}, Credit: credit},
		{Fetch: &Fetch{Source: "img", URL: "https://img.example.test/x.jpg", Image: true}},
	} {
		if s.Validate() != nil {
			t.Fatal("valid step refused", s)
		}
	}
	for _, s := range []Step{
		{},
		{Missing: true, Fetch: &Fetch{Source: "api", Path: "/x"}},
		{Missing: true, Credit: credit},
		{Fetch: &Fetch{Source: "api", Path: "/x"}, Credit: credit},                       // credit without image
		{Fetch: &Fetch{Source: "api", URL: "https://a.test/x"}},                          // address for JSON
		{Fetch: &Fetch{Source: "img", Path: "/x", URL: "https://a.test/x", Image: true}}, // both
		{Fetch: &Fetch{Source: "img", Path: "/x", Image: true, Query: map[string]string{"a": "b"}}},
		{Fetch: &Fetch{Source: "api", Path: "/x", Query: map[string]string{"bad key": "v"}}},
		{Fetch: &Fetch{Source: "api", Path: "/x", Query: map[string]string{"k": "a\nb"}}},
		{Fetch: &Fetch{Source: "", Path: "/x"}},
		{Fetch: &Fetch{Source: "img", Path: "/x", Image: true}, Credit: &Credit{Page: "http://example.test"}},
		{Fetch: &Fetch{Source: "img", Path: "/x", Image: true}, Credit: &Credit{Author: "<b>A</b>"}},
		{Fetch: &Fetch{Source: "api", Path: "/x"}, State: json.RawMessage(`{`)},
	} {
		if s.Validate() == nil {
			t.Fatal("step accepted", s)
		}
	}
}
