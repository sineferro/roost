// SPDX-License-Identifier: BSD-3-Clause

package sanitize

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/sineferro/roost/identity"
	"github.com/sineferro/roost/internal/rules"
)

// What a person should read is told once with its count; what is a setting, a component or a pseudonym is not told.
func TestPassingTells(t *testing.T) {
	p := newPassing()
	for _, v := range []string{"rack of Rv", "rack of Rv", "gpu-node12", "12345", "", "Enabled", "GPU 1", "PT5M", "host-0a1b2c3d",
		"<redacted:7>", "/redfish/v1/Systems/1", "0e:11:22:5a:44:55", "192.0.2.7", "--", "gpu-node7.dom-abc123de.invalid",
		"host-0a1b2c3d.dom-0a1b2c3d.invalid.", "Fan 3 of host-0a1b2c3d", "/redfish/v1/Systems/host-0a1b2c3d"} {
		p.tell("bodies/3.json", "Note", v)
	}
	want := []passedText{{"bodies", "Note", "rack of Rv", 10, 2}, {"bodies", "Note", "gpu-node12", 10, 1},
		{"bodies", "Note", "12345", 5, 1}, {"bodies", "Note", "gpu-node7.dom-abc123de.invalid", 30, 1},
		{"bodies", "Note", "Fan 3 of host-0a1b2c3d", 22, 1}}
	if !slices.Equal(p.list, want) {
		t.Errorf("told %+v, want %+v", p.list, want)
	}
	var none *passing
	none.tell("bodies/3.json", "Note", "rack of Rv")
}

// A reading changes from one pass to the next, so a plain number of one is not told; under any other name it is.
func TestReadingsAreNotTold(t *testing.T) {
	for body, want := range map[string][]string{
		`{"MetricValues": [{"MetricValue": "24.500000"}, {"MetricValue": "9007199254740993"}, {"MetricValue": "-1.5e9"}]}`: nil,
		`{"Reading": "123456.75"}`:                       nil,
		`{"MetricValue": "RVB7K2Q9M4X"}`:                 {"RVB7K2Q9M4X"},
		`{"MetricValue": "551209 units"}`:                {"551209 units"},
		`{"Oem": {"Rv": {"InventoryId": "5512098834"}}}`: {"5512098834"},
	} {
		if got := keptBy(t, body); !slices.Equal(got, want) {
			t.Errorf("%s: told %q, want %q", body, got, want)
		}
	}
}

func TestPassingBounds(t *testing.T) {
	p := newPassing()
	for i := range maxPassedOf + 5 {
		p.tell("bodies/1.json", "Note", fmt.Sprintf("Rvtext %d", i))
	}
	if last := p.list[len(p.list)-1]; len(p.list) != maxPassedOf+1 || last != (passedText{"bodies", "Note", "", 0, 5}) {
		t.Errorf("%d entries, the last %+v; want the rest of the field counted in one", len(p.list), last)
	}
	for i := range maxPassed + 5 {
		p.tell("bodies/1.json", fmt.Sprintf("Rv%d", i), "Rvtext")
	}
	if last := p.list[len(p.list)-1]; last.Field != "" || last.File != "bodies" || last.Count != maxPassedOf+1+5 ||
		len(p.list) != maxPassed+1 {
		t.Errorf("%d entries, the last %+v; want the rest of the file counted in one", len(p.list), last)
	}
	long := strings.Repeat("Rvtext ", maxPassedBytes/14) + "end"
	p.tell("metrics.prom", "note", long)
	if last := p.list[len(p.list)-1]; last.Text != long || last.Length != len(long) {
		t.Errorf("a long text is told by %d bytes of its %d, want it whole", len(last.Text), len(long))
	}
	p.tell("metrics.prom", "note", "a"+long)
	if last := p.list[len(p.list)-1]; last != (passedText{"metrics.prom", "", "", 0, 1}) {
		t.Errorf("past the bytes of all the last entry is of %q and %d bytes, want the rest counted", last.Field, len(last.Text))
	}
	p.tell("metrics.prom", "note", "short Rvtext")
	if last := p.list[len(p.list)-1]; last.Text != "short Rvtext" {
		t.Errorf("a text that still fits is not told: %+v", last)
	}
}

func TestHeaderOriginals(t *testing.T) {
	set, err := ruleSet(nil, "")
	if err != nil {
		t.Fatal(err)
	}
	host := func(v string) identity.Original { return identity.Original{Class: identity.Name, Value: v} }
	for _, c := range []struct {
		name, value string
		want        []identity.Original
	}{
		{"Via", "1.1 rvproxy:3128 (rvsquid), HTTP/2 db1", []identity.Original{host("rvproxy"), host("db1")}},
		{"X-Served-By", "rvcache-1, rvcache-2", []identity.Original{host("rvcache-1"), host("rvcache-2")}},
		{"X-Forwarded-For", "10.77.3.11, 127.0.0.1", []identity.Original{{Class: identity.IP, Value: "10.77.3.11"}}},
		{"X-Served-By", "0e:11:22:a3:44:55", []identity.Original{{Class: identity.MAC, Value: "0e:11:22:a3:44:55"}}},
		{"Forwarded", `for="[2001:db9::7]:80";host=rvhost;proto=https`,
			[]identity.Original{{Class: identity.IP, Value: "2001:db9::7"}, host("rvhost")}},
		{"X-Chassis-Serial", "RVB0001X", []identity.Original{{Class: identity.Serial, Value: "RVB0001X"}}},
		{"X-Backend-Hostname", "rvback", []identity.Original{host("rvback")}},
		{"Server", "rvhttpd/2.1", nil}, {"Location", "rvplace", nil}, {"Date", "Thu, 01 Jan 2026 00:00:00 GMT", nil},
	} {
		if got := headerOriginals(set, c.name, c.value); !slices.Equal(got, c.want) {
			t.Errorf("%s: %s names %+v, want %+v", c.name, c.value, got, c.want)
		}
	}
	for name, want := range map[string]bool{"X-Request-Id": true, "X-Correlation-ID": true, "X-Trace-Id": true,
		"traceparent": true, "X-Request-Time": false, "Array": false} {
		if got := numbersRequest(name); got != want {
			t.Errorf("numbersRequest(%s) = %v", name, got)
		}
	}
}

// A word goes where it stands apart, and nowhere inside another.
func TestOwnPlace(t *testing.T) {
	db := identity.Original{Class: identity.Name, Value: "db1"}
	p := &plan{words: map[identity.Original]string{db: "host-0a1b2c3d"}}
	if got, any := p.own("1.1 db1, db12 xdb1 db1", []identity.Original{db}); !any ||
		got != "1.1 host-0a1b2c3d, db12 xdb1 host-0a1b2c3d" {
		t.Errorf("became %q", got)
	}
	if got, any := p.own("db1", []identity.Original{{Class: identity.Name, Value: "db2"}}); any || got != "db1" {
		t.Errorf("became %q", got)
	}
}

func TestLabelOriginals(t *testing.T) {
	set, err := rules.Embedded("base")
	if err != nil {
		t.Fatal(err)
	}
	base, err := rules.New(set)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ label, value, want string }{
		{"instance", "rvhost:9400", "name rvhost"}, {"exported_pod", "rvpod-7f", "name rvpod-7f"},
		{"hostname", "rvhost", "name rvhost"},
		{"serial", "RVB0001X", "serial RVB0001X"}, {"UUID", "GPU-3f2a9c1e-7b4d-4e6f-9a10-2b3c4d5e6f70", ""}, {"gpu", "rv0", ""},
		{"namespace", "default", ""}, {"", "the serial RVB0001X", ""},
	} {
		got := ""
		for _, o := range labelOriginals(base, c.label, c.value) {
			got += string(o.Class) + " " + o.Value
		}
		if got != c.want {
			t.Errorf("%s=%q holds %q, want %q", c.label, c.value, got, c.want)
		}
	}
}
