// SPDX-License-Identifier: BSD-3-Clause

package inband

import (
	"regexp"
	"slices"
	"testing"
)

// What is drawn for: one original for a MAC address, whatever else is made of it.
func TestOriginals(t *testing.T) {
	const mac, local = "mac 00005ea1b2c3", "mac 02005ea1b2c3"
	for in, want := range map[string][]string{
		"02-00-5e-ff-fe-a1-b2-c3":                            {mac},
		"00-00-5e-ff-fe-a1-b2-c3 02:00:5e:a1:b2:c3":          {local},
		"20:01:00:00:5e:a1:b2:c3 00:00:5e:a1:b2:c3":          {mac},
		"00:00:5e:12:34:a1:b2:c3 00:00:5e:a1:b2:c3":          {mac},
		"fe80::200:5eff:fea1:b2c3":                           {"ip fe80::200:5eff:fea1:b2c3", mac},
		"80000208fe8000000000000000005e0300a1b2c3":           {mac},
		"5001438012345678 50:01:43:80:12:34:56:78":           {"serial 5001438012345678"},
		"127.0.0.1 00:00:00:00:00:00 <redacted:12> 5a5a5a5a": nil,
	} {
		c := &Collector{Placeholder: listed}
		if err := c.Add(LSPCI, []byte("00:01.0 "+in+"\n")); err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, o := range c.Originals() {
			got = append(got, string(o.Class)+" "+o.Value)
		}
		if !slices.Equal(got, want) {
			t.Errorf("%s: %q, want %q", in, got, want)
		}
	}
}

// A host's short name in one file and its full one in another are one host.
func TestHostName(t *testing.T) {
	out := sanitized(t, map[Tool][]byte{LSHW: []byte(`{"id":"marble"}`),
		DMIDecode: []byte("\tRedfish Service Hostname: marble.rack.example.net\n")})
	host := regexp.MustCompile(`host-[0-9a-f]{8}`)
	if a, b := host.FindString(string(out[LSHW].Data)), host.FindString(string(out[DMIDecode].Data)); a == "" || a != b {
		t.Errorf("%q and %q", a, b)
	}
}
