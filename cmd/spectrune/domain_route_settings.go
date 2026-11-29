package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"sync"
)

// An explicit owner overrides per-profile list membership.
type DomainRouteRequest struct {
	List, Profile string
	Disabled      bool
}

type DomainRoute struct {
	Profile  string
	Disabled bool
}

// Enabled bindings use the original on-disk string representation.
func (r DomainRoute) MarshalJSON() ([]byte, error) {
	if !r.Disabled {
		return json.Marshal(r.Profile)
	}
	type record DomainRoute
	return json.Marshal(record(r))
}

func (r *DomainRoute) UnmarshalJSON(data []byte) error {
	var profile string
	if err := json.Unmarshal(data, &profile); err == nil {
		*r = DomainRoute{Profile: profile}
		return nil
	}
	type record DomainRoute
	return json.Unmarshal(data, (*record)(r))
}

type domainSelection struct {
	active   []string
	explicit []string
	disabled int
	known    bool
}

func (d domainSelection) fullTunnel(appCount int) bool {
	return fullTunnelForSelection(appCount, d.restrictionCount())
}

func (d domainSelection) restrictionCount() int {
	if !d.known {
		return 1
	}
	return len(d.active) + d.disabled
}

var domainRouteMu sync.Mutex

func readDomainRoutes() (map[string]DomainRoute, error) {
	path, err := domainRouteSettingsPath()
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return map[string]DomainRoute{}, nil
	}
	if err != nil {
		return nil, err
	}
	var routes map[string]DomainRoute
	if err = json.Unmarshal(data, &routes); err != nil {
		return nil, err
	}
	if routes == nil {
		routes = map[string]DomainRoute{}
	}
	return routes, nil
}
func selectDomainLists(profile string, included []string, routes map[string]DomainRoute) domainSelection {
	d := domainSelection{active: []string{}, known: true}
	seen := map[string]bool{}
	for _, name := range included {
		if routes[name].Profile == "" {
			seen[name] = true
		}
	}
	for name, route := range routes {
		if route.Profile != profile || route.Profile == "" {
			continue
		}
		if route.Disabled {
			d.disabled++
			continue
		}
		seen[name] = true
		d.explicit = append(d.explicit, name)
	}
	for name := range seen {
		d.active = append(d.active, name)
	}
	sort.Strings(d.active)
	sort.Strings(d.explicit)
	return d
}

func profileDomainSelection(profile string, included []string) domainSelection {
	domainRouteMu.Lock()
	defer domainRouteMu.Unlock()
	routes, err := readDomainRoutes()
	if err != nil {
		return domainSelection{}
	}
	return selectDomainLists(profile, included, routes)
}

// GetDomainRoutes preserves the owner-only view used by older clients.
func (s *Service) GetDomainRoutes(req struct{}, reply *map[string]string) error {
	var routes map[string]DomainRoute
	if err := s.GetDomainRouteSettings(req, &routes); err != nil {
		return err
	}
	*reply = make(map[string]string, len(routes))
	for name, route := range routes {
		(*reply)[name] = route.Profile
	}
	return nil
}

func (s *Service) GetDomainRouteSettings(_ struct{}, reply *map[string]DomainRoute) error {
	domainRouteMu.Lock()
	defer domainRouteMu.Unlock()
	routes, err := readDomainRoutes()
	if err == nil {
		*reply = routes
	}
	return err
}
func (s *Service) SetDomainRoute(req DomainRouteRequest, _ *struct{}) error {
	if !profileNameIsValid(req.List) {
		return fmt.Errorf("invalid domain list name")
	}
	if _, err := loadDomainList(req.List); err != nil {
		return err
	}
	if req.Profile != "" {
		if _, err := loadProfile(req.Profile); err != nil {
			return err
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	domainRouteMu.Lock()
	routes, err := readDomainRoutes()
	if err == nil {
		if req.Profile == "" {
			delete(routes, req.List)
		} else {
			routes[req.List] = DomainRoute{Profile: req.Profile, Disabled: req.Disabled}
		}
		err = s.validateDomainRoutesLocked(routes)
		if err == nil {
			err = writeDomainRoutes(routes)
		}
	}
	domainRouteMu.Unlock()
	if err != nil {
		return err
	}
	return s.refreshDomainRoutesLocked()
}

// Caller holds domainRouteMu. Replace the complete settings file atomically.
func writeDomainRoutes(routes map[string]DomainRoute) error {
	path, err := domainRouteSettingsPath()
	if err != nil {
		return err
	}
	data, err := json.Marshal(routes)
	if err != nil {
		return err
	}
	if err = os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	if err = os.WriteFile(path+".tmp", data, 0600); err != nil {
		return err
	}
	return os.Rename(path+".tmp", path)
}
func changeDomainRouteReferences(list, oldProfile, newProfile string) error {
	domainRouteMu.Lock()
	defer domainRouteMu.Unlock()
	routes, err := readDomainRoutes()
	if err != nil {
		return err
	}
	changed := false
	for name, route := range routes {
		if list != "" && name == list {
			delete(routes, name)
			changed = true
		} else if oldProfile != "" && route.Profile == oldProfile {
			if newProfile == "" {
				delete(routes, name)
			} else {
				route.Profile = newProfile
				routes[name] = route
			}
			changed = true
		}
	}
	if changed {
		return writeDomainRoutes(routes)
	}
	return nil
}
