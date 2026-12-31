// SPDX-License-Identifier: BSD-3-Clause

package crawl_test

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/sineferro/roost/crawl"
)

func TestScope(t *testing.T) {
	const logs, sensors = "/redfish/v1/Systems/*/LogServices/Events", "/redfish/v1/Chassis/1/Sensors/"
	s, err := crawl.ParseScope([]string{logs, sensors})
	if err != nil {
		t.Fatal(err)
	}
	for key, want := range map[string]bool{
		"/redfish/v1/Systems":                                      true,
		"/redfish/v1/Systems/a":                                    true,
		"/redfish/v1/Systems/a/LogServices":                        true,
		"/redfish/v1/Systems/a/LogServices/Events":                 true,
		"/redfish/v1/Systems/a/LogServices/Events/Entries?$skip=9": true,
		"/redfish/v1/Systems/b/LogServices/Events/Entries/1":       true,
		"/redfish/v1/Chassis/1/Sensors/T1":                         true,
		"/redfish/v1/Chassis/1":                                    true,
		"/redfish/v1":                                              true,
		"/redfish":                                                 false, // the versions, which are no way to a path
		"/redfish/v1/Systems/a/LogServices/Dump":                   false,
		"/redfish/v1/Systems/a/Processors":                         false,
		"/redfish/v1/Chassis/2":                                    false,
		"/redfish/v1/Chassis/1/SensorsOld":                         false,
		"/redfish/v1/Managers":                                     false,
	} {
		if got := s.Holds(key); got != want {
			t.Errorf("Holds(%q) = %v, want %v", key, got, want)
		}
	}
	if got, want := s.Seeds(), []string{"/redfish/v1/Systems", "/redfish/v1/Chassis/1/Sensors"}; !slices.Equal(got, want) {
		t.Errorf("Seeds = %q, want %q", got, want)
	}
	whole, err := crawl.ParseScope(nil)
	if err != nil || !whole.Holds("/redfish/v1/Managers") || !whole.Holds("/redfish") || len(whole.Seeds()) != 0 {
		t.Errorf("a scope of no path does not hold the whole service: %v", err)
	}
}

func TestScopeRefusals(t *testing.T) {
	many := make([]string, crawl.MaxScope+1)
	for i := range many {
		many[i] = "/redfish/v1/Chassis/" + strings.Repeat("x", i+1)
	}
	if _, err := crawl.ParseScope(many[1:]); err != nil {
		t.Errorf("%d paths: %v", crawl.MaxScope, err)
	}
	for name, paths := range map[string][]string{
		"too many":              many,
		"a blank":               {""},
		"the whole service":     {"/redfish/v1/"},
		"any resource":          {"/redfish/v1/*"},
		"outside":               {"/other/v1/Systems"},
		"another version":       {"/redfish/v2/Systems"},
		"relative":              {"Systems/1"},
		"a query for any":       {"/redfish/v1/Systems/*/Memory?$expand=."},
		"a query of nothing":    {"/redfish/v1/Systems?"},
		"a fragment":            {"/redfish/v1/Systems/1#/Status"},
		"part of a segment":     {"/redfish/v1/Systems/a*"},
		"an action":             {"/redfish/v1/Systems/1/Actions/Reset"},
		"a step up":             {"/redfish/v1/Systems/../Managers"},
		"one twice":             {"/redfish/v1/Systems", "/redfish/v1/Systems/"},
		"longer than any link":  {"/redfish/v1/" + strings.Repeat("x", crawl.MaxLink)},
		"a blank within others": {"/redfish/v1/Systems", ""},
	} {
		if _, err := crawl.ParseScope(paths); !errors.Is(err, crawl.ErrScope) {
			t.Errorf("%s: %v, want ErrScope", name, err)
		}
	}
}

// A path with a query is that one answer: what it holds of its members is not read again, one by one.
func TestScopeQuery(t *testing.T) {
	const all = "/redfish/v1/Chassis/1/Sensors?$expand=.($levels=1)"
	s, err := crawl.ParseScope([]string{all})
	if err != nil {
		t.Fatal(err)
	}
	for key, want := range map[string]bool{
		all: true,
		"/redfish/v1/Chassis/1/Sensors?$skip=50&$expand=.": true, // its next page
		"/redfish/v1/Chassis/1":                            true,
		"/redfish/v1/Chassis/1/Sensors":                    false,
		"/redfish/v1/Chassis/1/Sensors/T1":                 false,
		"/redfish/v1/Chassis/1/Sensors/T1?$x":              false,
	} {
		if got := s.Holds(key); got != want {
			t.Errorf("Holds(%q) = %v, want %v", key, got, want)
		}
	}
	if got := s.Seeds(); !slices.Equal(got, []string{all}) {
		t.Errorf("Seeds = %q, want the path with its query", got)
	}
}

func FuzzScope(f *testing.F) {
	f.Add("/redfish/v1/Systems/*/LogServices", "/redfish/v1/Systems/a/LogServices/Events")
	f.Add("/redfish/v1/Chassis/1/Sensors/", "/redfish/v1/Chassis/1")
	f.Add("/redfish/v1/Chassis/1/Sensors?$expand=.", "/redfish/v1/Chassis/1/Sensors?$skip=2")
	f.Add("/redfish/v1/Systems/a*", "/redfish/v1/Systems/ab")
	f.Fuzz(func(t *testing.T, path, key string) {
		s, err := crawl.ParseScope([]string{path})
		if err != nil {
			return
		}
		for _, seed := range s.Seeds() {
			if !crawl.Seedable(seed) || !s.Holds(seed) {
				t.Fatalf("the seed %q of %q is not one the crawl reads", seed, path)
			}
		}
		if s.Holds(key) && !s.Holds("/redfish/v1") {
			t.Fatalf("%q holds a resource and not the root it is reached from", path)
		}
	})
}
