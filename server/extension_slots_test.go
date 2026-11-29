package main

import (
	"encoding/json"
	"strings"
	"testing"
)

// Every host slot is described completely, so the management screen never
// needs a slot-specific branch or a fallback text.
func TestExtensionSlotsDescribeEveryKind(t *testing.T) {
	if len(extensionSlots) != len(extractionKinds) {
		t.Fatal("slot descriptions and extraction kinds differ", len(extensionSlots), len(extractionKinds))
	}
	for _, kind := range extractionKinds {
		s, ok := extensionSlots[kind]
		if !ok {
			t.Fatal("no description for", kind)
		}
		for name, value := range map[string]string{"name": s.Name, "family": s.Family, "tag": s.Tag, "summary": s.Summary, "offer": s.Offer, "access": s.Access, "selectLabel": s.SelectLabel, "selectedLabel": s.SelectedLabel, "removeWarning": s.RemoveWarning} {
			if strings.TrimSpace(value) == "" {
				t.Fatal(kind, "missing", name)
			}
		}
		if len(s.Details) == 0 {
			t.Fatal(kind, "missing details")
		}
		switch s.Refresh {
		case "", "detail", "catalogue", "extensions":
		default:
			t.Fatal(kind, "unknown refresh", s.Refresh)
		}
		// Connector names belong to the acquisition connectors, not to slot texts.
		encoded, _ := json.Marshal(s)
		if strings.Contains(strings.ToLower(string(encoded)), "radarr") || strings.Contains(strings.ToLower(string(encoded)), "sonarr") {
			t.Fatal(kind, "names a download connector")
		}
	}
}

func TestRecognitionPackagesServePresentationsHTTP(t *testing.T) {
	c, _, admin := accountFixture(t)
	admin.enter("setup", map[string]string{"name": "Admin", "password": accountTestPassword, "code": c.auth.code})
	w := admin.request("GET", "/api/v1/recognition-packages", nil)
	var body struct {
		Packages      []recognitionPackageView `json:"packages"`
		Presentations map[string]extensionSlot `json:"presentations"`
	}
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &body) != nil {
		t.Fatal(w.Code, w.Body.String())
	}
	if len(body.Packages) == 0 {
		t.Fatal("no packages listed")
	}
	for _, p := range body.Packages {
		if body.Presentations[p.Kind].Name == "" {
			t.Fatal("package without presentation", p.Kind)
		}
	}
}
