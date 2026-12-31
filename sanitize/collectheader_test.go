// SPDX-License-Identifier: BSD-3-Clause

package sanitize

import (
	"slices"
	"testing"

	"github.com/sineferro/roost/identity"
)

func TestHeaderOriginalsOfSeveralWords(t *testing.T) {
	set, err := ruleSet(nil, "")
	if err != nil {
		t.Fatal(err)
	}
	host := func(v string) identity.Original { return identity.Original{Class: identity.Name, Value: v} }
	for _, c := range []struct {
		name, value string
		want        []identity.Original
	}{
		{"X-Served-By", "node rv-r12u07 rack RV12", []identity.Original{host("rv-r12u07"), host("RV12")}},
		{"X-Served-By", "rvcache1 varnish/6.0, cache rv.example.org:80",
			[]identity.Original{host("rvcache1"), host("rv.example.org")}},
		{"X-Backend", "pool main 10.77.3.11", []identity.Original{{Class: identity.IP, Value: "10.77.3.11"}}},
		{"X-Node", "nic 0e:11:22:a3:44:55", []identity.Original{{Class: identity.MAC, Value: "0e:11:22:a3:44:55"}}},
		{"X-Node", "https://rvfront/ui up", []identity.Original{host("rvfront")}},
		{"X-Served-By", "rvfront", []identity.Original{host("rvfront")}},
		{"X-Served-By", "the main node", nil},
	} {
		if got := (*logins)(nil).headerOriginals(set, c.name, c.value); !slices.Equal(got, c.want) {
			t.Errorf("%s: %s names %+v, want %+v", c.name, c.value, got, c.want)
		}
	}
}
