package acquisitionconfig

import "testing"

func TestConnectorsDeclareTheirMediaKind(t *testing.T) {
	list := Connectors()
	if len(list) != 2 || ConnectorKind("radarr") != "films" || ConnectorKind("sonarr") != "series" || ConnectorKind("other") != "" {
		t.Fatal(list)
	}
	for _, c := range list {
		if id, ok := ConnectorFor(c.Kind); !ok || id != c.ID {
			t.Fatal(c, id)
		}
	}
	if _, ok := ConnectorFor("music"); ok {
		t.Fatal("music has no acquisition connector")
	}
	// The returned list is a copy: changing it does not approve a connector.
	list[0].ID = "other"
	if ConnectorKind("other") != "" || Connectors()[0].ID != "radarr" {
		t.Fatal("approved list changed by a caller")
	}
}

func TestReservedOwnerFollowsConnectorList(t *testing.T) {
	for _, owner := range []string{"mosaune.acquisition.radarr", "mosaune.acquisition.sonarr"} {
		if !ReservedOwner(owner) {
			t.Fatal("connector settings exposed", owner)
		}
	}
	for _, owner := range []string{"mosaune.acquisition.plan", "mosaune.acquisition.", "radarr", "mosaune.tmdb-search", "x.mosaune.acquisition.radarr"} {
		if ReservedOwner(owner) {
			t.Fatal("ordinary module reserved", owner)
		}
	}
}

func TestConfigurationDestinationBinding(t *testing.T) {
	old := Configuration{ID: "radarr", URL: "http://nas/radarr", Key: "private-key", Revision: 7}
	input := Configuration{ID: "radarr", URL: "http://nas/radarr/api/v3/"}
	got, err := PrepareConfiguration(input, old)
	if err != nil || got.URL != old.URL || got.Key != old.Key || got.Revision != 7 {
		t.Fatal(got, err)
	}
	for _, url := range []string{"http://other", "file:///x", "http://user:pass@nas", "http://nas?key=private", "http://nas?", "http://nas#x"} {
		input.URL = url
		if _, err = PrepareConfiguration(input, old); err == nil {
			t.Fatal("unsafe or changed address accepted", url)
		}
	}
	input.URL = old.URL
	input.ID = "sonarr"
	if _, err = PrepareConfiguration(input, old); err == nil {
		t.Fatal("cross connector reuse")
	}
	input.ID = old.ID
	input.Key = "bad\r\nkey"
	if _, err = PrepareConfiguration(input, old); err == nil {
		t.Fatal("header injection")
	}
}
