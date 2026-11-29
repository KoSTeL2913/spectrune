package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLiveRoutingModeChanges(t *testing.T) {
	dir := t.TempDir()
	logPath := filepath.Join(dir, "commands")
	t.Setenv("ROUTING_TEST_LOG", logPath)
	t.Setenv("PATH", dir)
	for _, name := range []string{"ip", "resolvectl", "sysctl"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\nprintf '%s\\n' \"$*\" >> \"$ROUTING_TEST_LOG\"\n"), 0755); err != nil {
			t.Fatal(err)
		}
	}
	b := &LinuxBridge{profileName: "test-profile"}
	for _, tt := range []struct {
		name        string
		apps, lists []string
		routes      map[string]DomainRoute
		full        bool
	}{
		{"start full", nil, nil, nil, true},
		{"switch to domain only", nil, []string{"missing-list"}, nil, false},
		{"stay restricted with empty list", nil, []string{"another-missing-list"}, nil, false},
		{"add app", []string{"missing-app.desktop"}, []string{"missing-list"}, nil, false},
		{"remove domain list with app retained", []string{"missing-app.desktop"}, nil, nil, false},
		{"remove all selections", nil, nil, nil, true},
		{"assign domain list to tunnel", nil, nil, map[string]DomainRoute{"OPNsense": {Profile: "test-profile"}}, false},
		{"disable bound list", nil, nil, map[string]DomainRoute{"OPNsense": {Profile: "test-profile", Disabled: true}}, false},
		{"move domain list to a different tunnel", nil, nil, map[string]DomainRoute{"OPNsense": {Profile: "other-profile"}}, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if err := os.WriteFile(logPath, nil, 0600); err != nil {
				t.Fatal(err)
			}
			b.updateSelection(tt.apps, selectDomainLists(b.profileName, tt.lists, tt.routes))
			if b.full != tt.full {
				t.Fatalf("full = %v, want %v", b.full, tt.full)
			}
			log, err := os.ReadFile(logPath)
			if err != nil {
				t.Fatal(err)
			}
			if !tt.full && strings.Contains(string(log), "rule add not fwmark") {
				t.Fatalf("restricted selection installed catch-all: %s", log)
			}
			if (tt.name == "switch to domain only" || tt.name == "assign domain list to tunnel") && !strings.Contains(string(log), "rule del priority 31001") {
				t.Fatalf("full-tunnel rule was not removed: %s", log)
			}
		})
	}
}
