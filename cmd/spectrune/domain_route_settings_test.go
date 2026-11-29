package main

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestExplicitDomainOwnership(t *testing.T) {
	routes := map[string]DomainRoute{"work": {Profile: "third"}, "video": {Profile: "second"}}
	for _, tc := range []struct {
		profile        string
		included, want []string
	}{
		{"first", []string{"work", "other"}, []string{"other"}},
		{"second", []string{"work"}, []string{"video"}},
		{"third", nil, []string{"work"}},
	} {
		if got := selectDomainLists(tc.profile, tc.included, routes).active; !reflect.DeepEqual(got, tc.want) {
			t.Fatalf("%s got %v want %v", tc.profile, got, tc.want)
		}
	}
	routes["work"] = DomainRoute{Profile: "second"}
	if got := selectDomainLists("second", nil, routes).active; !reflect.DeepEqual(got, []string{"video", "work"}) {
		t.Fatalf("live reassignment: %v", got)
	}
	if got := selectDomainLists("third", []string{"work"}, routes).active; len(got) != 0 {
		t.Fatal("old owner still claims domain list")
	}
	delete(routes, "work")
	if got := selectDomainLists("first", []string{"work"}, routes).active; !reflect.DeepEqual(got, []string{"work"}) {
		t.Fatal("clearing assignment did not restore membership")
	}
}

func TestDisabledDomainBinding(t *testing.T) {
	routes := map[string]DomainRoute{
		"OPNsense": {Profile: "second", Disabled: true},
		"work":     {Profile: "first"},
	}
	data, err := json.Marshal(routes)
	if err != nil {
		t.Fatal(err)
	}
	var saved map[string]DomainRoute
	if err := json.Unmarshal(data, &saved); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(saved, routes) {
		t.Fatalf("round trip: got %v, want %v", saved, routes)
	}
	for _, profile := range []string{"first", "second"} {
		selection := selectDomainLists(profile, []string{"OPNsense"}, saved)
		for _, name := range selection.active {
			if name == "OPNsense" {
				t.Fatal("disabled list is active on", profile)
			}
		}
		if selection.fullTunnel(0) {
			t.Fatal("disabling the bound list enabled a full tunnel on", profile)
		}
	}
	saved["OPNsense"] = DomainRoute{Profile: "second"}
	selection := selectDomainLists("second", nil, saved)
	if selection.fullTunnel(0) || !reflect.DeepEqual(selection.explicit, []string{"OPNsense"}) {
		t.Fatalf("reenabled list: %+v", selection)
	}
}
