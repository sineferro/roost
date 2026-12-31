// SPDX-License-Identifier: BSD-3-Clause

package e2e_test

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/sineferro/roost/format/capdir"
	"github.com/sineferro/roost/program/exit"
	"github.com/sineferro/roost/sanitize"
	"github.com/sineferro/roost/testing/fixtures"
	"github.com/sineferro/roost/testing/testkit"
)

const mapSuffix = ".sanitize-map.jsonl"

// variableLine is a line of a map that is a variable's, or none if its name is empty.
type variableLine struct {
	Name  string `json:"variable"`
	Kind  string `json:"kind"`
	Value string `json:"value"`
	From  string `json:"from"`
}

// variablesIn are the variables of the map beside out.
func variablesIn(t *testing.T, out string) []variableLine {
	t.Helper()
	var list []variableLine
	for line := range bytes.Lines(readFile(t, out+mapSuffix)) {
		var v variableLine
		if err := json.Unmarshal(line, &v); err != nil {
			t.Fatalf("a line of the map: %v", err)
		}
		if v.Name != "" {
			list = append(list, v)
		}
	}
	return list
}

// filled fills the output at in with values, which are lines of the YAML list, and returns the new one.
func filled(t *testing.T, in, values, key string) (string, error) {
	t.Helper()
	out := filepath.Join(t.TempDir(), "filled")
	doc := "apiVersion: roost/v1\nkind: VariableValues\nvalues: {" + values + "}\n"
	return out, sanitize.Fill(t.Context(), sanitize.Filling{In: in, Values: writeTemp(t, "values.yaml", doc), Out: out, Key: key})
}

// firstValues are the values of the output at in, as a file to fill with.
func firstValues(t *testing.T, in string) string {
	t.Helper()
	var b bytes.Buffer
	if err := sanitize.VariablesOf(in, "", &b); err != nil {
		t.Fatal(err)
	}
	return writeTemp(t, "first.yaml", b.String())
}

// standsIn says whether text holds v, and not as a part of a longer number.
func standsIn(text, v string) bool {
	digit := func(s string, i int) bool { return i >= 0 && i < len(s) && s[i] >= '0' && s[i] <= '9' }
	for at := 0; ; at++ {
		i := strings.Index(text[at:], v)
		if i < 0 {
			return false
		}
		if at += i; !digit(text, at-1) && !digit(text, at+len(v)) {
			return true
		}
	}
}

// goesRound holds what every clean output keeps: all of its variables may become others, after which none of the first stands
// anywhere, and with the first ones it is the first output again, byte for byte, with its map and, where the capture was the
// only output, its report.
func goesRound(t *testing.T, out string, alone bool) {
	t.Helper()
	next, err := filled(t, out, "", keyFile(t, otherKey))
	if err != nil {
		t.Errorf("the output cannot be filled: %v", err)
		return
	}
	drawn := map[string]bool{} // an address may have become what another was
	for _, v := range variablesIn(t, next) {
		drawn[strings.ToLower(v.Value)] = true
	}
	texts := wholeSnapshot(t, next)
	for name, e := range texts {
		e.data = strings.ToLower(e.data)
		texts[name] = e
	}
	for _, v := range variablesIn(t, out) {
		if len(v.Value) < 12 || drawn[strings.ToLower(v.Value)] {
			continue
		}
		for name, e := range texts {
			if standsIn(e.data, strings.ToLower(v.Value)) {
				t.Errorf("%s of the filled output still holds what %s was", name, v.Name)
			}
		}
	}
	again := filepath.Join(t.TempDir(), "again")
	if err := sanitize.Fill(t.Context(), sanitize.Filling{In: next, Values: firstValues(t, out), Out: again}); err != nil {
		t.Errorf("the filled output cannot be filled again: %v", err)
		return
	}
	sameSnapshot(t, "the output filled with its first values", snapshot(t, out), snapshot(t, again))
	for _, suffix := range []string{mapSuffix, ".sanitize-report.json"} {
		was, err := os.ReadFile(out + suffix)
		if err == nil && (alone || suffix == mapSuffix) && !bytes.Equal(was, readFile(t, again+suffix)) {
			now := readFile(t, again+suffix)
			at := 0
			for at < min(len(was), len(now)) && was[at] == now[at] {
				at++
			}
			t.Errorf("filled with its first values it has another %s: %q, was %q", suffix[1:],
				now[max(at-90, 0):min(at+60, len(now))], was[max(at-90, 0):min(at+60, len(was))])
		}
	}
}

// rvMachine is a capture of an invented machine, whose values stand in the forms that a BMC writes them in.
func rvMachine(t testing.TB) string {
	t.Helper()
	const mac, serial = "0e:11:22:a1:b2:c3", "RVSER21799"
	return small(t, func(c *capdir.Capture) { c.Target, c.Note = "https://rvbmc07.lab.example", "rack of "+serial },
		jsonAt("/redfish/v1/Managers/BMC", `{"Id": "BMC", "SerialNumber": "RVB0008X", "HostName": "rvbmc07.lab.example"}`),
		jsonAt("/redfish/v1/Managers/BMC/EthernetInterfaces/eth0", `{"Id": "eth0", "MACAddress": "`+mac+`",`+
			` "Dump": "0E-11-22-A1-B2-C3", "IPv6Addresses": [{"Address": "fe80::c11:22ff:fea1:b2c3"}],`+
			` "NTPServers": ["time7.lab.example"], "Oem": {"Blob": "`+
			base64.StdEncoding.EncodeToString([]byte("0e1122a1b2c3 "+serial))+`"}}`),
		jsonAt("/redfish/v1/Chassis/Tray_GPU_1", `{"Id": "Tray_GPU_1", "SerialNumber": "`+serial+`", "Links": {"Self":`+
			` {"@odata.id": "/redfish/v1/Chassis/Tray_GPU_1/Units/`+serial+`"}}}`),
		jsonAt("/redfish/v1/AccountService/Accounts/2", `{"Id": "2", "UserName": "rvperson", "Password": "rvsecret-9"}`))
}

// A value that is given stands at every place of its variable, in the notation and the base64 of each, and moves what follows
// from it; the rest stays.
func TestFill(t *testing.T) {
	t.Parallel()
	in, r := sanitized(t, rvMachine(t), testKey)
	if r.code != 0 {
		t.Fatalf("exit %d (%s)", r.code, r.stderr)
	}
	out, err := filled(t, in, `bmc.mac: "02:00:5e:10:00:01", gpu1.serial: "ALPHA-0001", bmc.host: alpha-bmc,`+
		` account.2.user: ada, site.ntp1: clock, site.domain: alpha.example`, "")
	if err != nil {
		t.Fatal(err)
	}
	eth, gpu := decoded(t, bodyFor(t, out, "/redfish/v1/Managers/BMC/EthernetInterfaces/eth0")),
		decoded(t, bodyFor(t, out, "/redfish/v1/Chassis/Tray_GPU_1"))
	account, bmc := decoded(t, bodyFor(t, out, "/redfish/v1/AccountService/Accounts/2")),
		decoded(t, bodyFor(t, out, "/redfish/v1/Managers/BMC"))
	link := stringAt(t, decoded(t, bodyFor(t, in, "/redfish/v1/Managers/BMC/EthernetInterfaces/eth0")),
		"/IPv6Addresses/0/Address")
	for _, c := range []struct {
		doc       any
		ptr, want string
	}{
		{eth, "/MACAddress", "02:00:5e:10:00:01"}, {eth, "/Dump", "02-00-5E-10-00-01"},
		{eth, "/IPv6Addresses/0/Address", strings.Join(append(strings.Split(link, ":")[:4], "0:5eff:fe10:1"), ":")},
		{eth, "/NTPServers/0", "clock.alpha.example"},
		{gpu, "/SerialNumber", "ALPHA-0001"},
		{gpu, "/Links/Self/@odata.id", "/redfish/v1/Chassis/Tray_GPU_1/Units/ALPHA-0001"},
		{eth, "/Oem/Blob", base64.StdEncoding.EncodeToString([]byte("02005e100001 ALPHA-0001"))},
		{account, "/UserName", "ada"}, {account, "/Password", "<redacted:10>"}, {bmc, "/HostName", "alpha-bmc.alpha.example"},
		{bmc, "/SerialNumber", stringAt(t, decoded(t, bodyFor(t, in, "/redfish/v1/Managers/BMC")), "/SerialNumber")},
	} {
		if got := stringAt(t, c.doc, c.ptr); got != c.want {
			t.Errorf("%s is %q, want %q", c.ptr, got, c.want)
		}
	}
	if c := openCapture(t, out); c.Capture.Target != "https://alpha-bmc.alpha.example" || c.Capture.Note != "rack of ALPHA-0001" {
		t.Errorf("the capture is of %q, %q", c.Capture.Target, c.Capture.Note)
	}
	v := runVerify(t, "--in", out)
	if v.code != 0 || !strings.Contains(v.stderr, "variables were filled with values that are no stand-ins") {
		t.Errorf("verify exits %d and says %q", v.code, v.stderr)
	}
	testkit.Must(t, os.Remove(out+mapSuffix))
	if v := runVerify(t, "--in", out); v.code == 0 {
		t.Errorf("without the map, which says what was filled, verify exits %d", v.code)
	}
}

// A GUID that no MAC address of the capture tells of is one variable in all its spellings, and a domain is that also where a
// distinguished name has it.
func TestFillSpellings(t *testing.T) {
	t.Parallel()
	in, r := sanitized(t, small(t, nil, jsonAt(sys, `{"HostName": "dc01.rvcorp.example", "PortGUID": "fcb1d70300a1354b",`+
		` "NodeGUID": "fcb1:d703:00a1:354b", "MixedGUID": "FCb1d70300a1354b", "Description": "of FC:B1:D7:03:00:A1:35:4B",`+
		` "Oem": {"Lower": "CN=svc,DC=rvcorp,DC=example", "Upper": "DC=RVCORP, DC=EXAMPLE"}}`)), testKey)
	if r.code != 0 {
		t.Fatalf("exit %d (%s)", r.code, r.stderr)
	}
	guid := ""
	for _, v := range variablesIn(t, in) {
		if v.Kind == "hex" {
			guid += v.Name
		}
		if v.Kind == "dn" && !strings.HasPrefix(v.From, "system.host.domain") {
			t.Errorf("%s follows from %q", v.Name, v.From)
		}
	}
	out, err := filled(t, in, guid+`: 98039b0300aabbcc, system.host.domain: alpha.example`, "")
	if err != nil {
		t.Fatal(err)
	}
	doc := decoded(t, bodyFor(t, out, sys))
	for ptr, want := range map[string]string{"/PortGUID": "98039b0300aabbcc", "/NodeGUID": "9803:9b03:00aa:bbcc",
		"/MixedGUID": "98039b0300aabbcc", "/Description": "of 98:03:9B:03:00:AA:BB:CC",
		"/Oem/Lower": "CN=svc,dc=alpha,dc=example", "/Oem/Upper": "DC=ALPHA, DC=EXAMPLE"} {
		if got := stringAt(t, doc, ptr); got != want {
			t.Errorf("%s is %q, want %q", ptr, got, want)
		}
	}
	if v := runVerify(t, "--in", out); v.code != 0 {
		t.Errorf("verify exits %d (%s)", v.code, v.stderr)
	}
	for _, v := range variablesIn(t, in) {
		if v.Kind == "dn" {
			_, err := filled(t, in, v.Name+`: "dc=rvplanted"`, "")
			if err == nil || !strings.Contains(err.Error(), "cannot be set") {
				t.Errorf("%s was set: %v", v.Name, err)
			}
		}
	}
}

// Two hosts whose names hold one serial number stay two when it changes, and when a key draws it.
func TestFillOneSerialInTwoHosts(t *testing.T) {
	t.Parallel()
	in, r := sanitized(t, small(t, nil,
		jsonAt(sys, `{"SerialNumber": "RVX77812345", "HostName": "node-RVX77812345"}`),
		jsonAt("/redfish/v1/Managers/BMC", `{"HostName": "bmc-RVX77812345", "Description": "unit RVX77812345 by hand"}`)),
		testKey)
	if r.code != 0 {
		t.Fatalf("exit %d (%s)", r.code, r.stderr)
	}
	goesRound(t, in, true)
	out, err := filled(t, in, `system.serial: A1`, "")
	if err != nil {
		t.Fatal(err)
	}
	var hosts []string
	for _, at := range []string{sys, "/redfish/v1/Managers/BMC"} {
		hosts = append(hosts, stringAt(t, decoded(t, bodyFor(t, out, at)), "/HostName"))
	}
	slices.Sort(hosts)
	if !slices.Equal(hosts, []string{"host-a1", "host-a1-2"}) {
		t.Errorf("the hosts are %q", hosts)
	}
	kept := decoded(t, readFile(t, defaultReport(out)))
	text, _ := valueAt(kept, "/kept/0/text")
	if n, _ := valueAt(kept, "/kept/0/length"); text != "unit A1 by hand" || fmt.Sprint(n) != "15" {
		t.Errorf("the report has %q of the length %v", text, n)
	}
}

// The listings of a machine's own tools are filled as a capture is, a MAC address in the name of an interface and in a GUID too.
func TestFillInband(t *testing.T) {
	t.Parallel()
	in, r := sanitized(t, inbandDir(t), testKey)
	if r.code != 0 {
		t.Fatalf("exit %d (%s)", r.code, r.stderr)
	}
	out, err := filled(t, in, `mac1: "02:00:5e:10:00:01", serial1: ALPHA-0001`, "")
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string][]string{"dmidecode": {"Serial Number: ALPHA-0001\n"},
		"lspci-vvv": {" 02-00-5e-ff-ff-10-00-01\n"}, "sys-devices": {"/net/enx02005e100001\n"},
		"lshw.json": {`"02:00:5e:10:00:01"`, `"ALPHA-0001"`}} {
		text := string(readFile(t, filepath.Join(out, name)))
		for _, w := range want {
			if !strings.Contains(text, w) {
				t.Errorf("%s has no %q: %s", name, w, text)
			}
		}
	}
}

// A whole machine goes round too, whatever the key draws for it.
func TestFillGoesRound(t *testing.T) {
	t.Parallel()
	in := filepath.Join(t.TempDir(), "built")
	if _, err := fixtures.Build(mockup, in, fixtures.CaptureDir, 1, now, nil); err != nil {
		t.Fatal(err)
	}
	for i := range 4 {
		sanitized(t, in, fmt.Appendf(nil, "%032d", i)) // which goes round where it is clean
	}
}

// What a fill refuses it names, and it leaves nothing.
func TestFillRefuses(t *testing.T) {
	t.Parallel()
	in, _ := sanitized(t, rvMachine(t), testKey)
	other, _ := sanitized(t, small(t, nil, jsonAt(sys, `{"SerialNumber": "RVSER90001"}`)), testKey)
	paths, _ := sanitized(t, small(t, nil, jsonAt("/redfish/v1/Chassis/C/Drives/Slot1", `{"Id": "Slot1"}`),
		jsonAt("/redfish/v1/Chassis/C/Drives/RVSER21799", `{"SerialNumber": "RVSER21799"}`)), testKey)
	var drive string
	for _, v := range variablesIn(t, paths) {
		if v.Kind == "serial" {
			drive = v.Name
		}
	}
	marked, r := sanitized(t, small(t, nil, jsonAt(sys, `{"Oem": {"Note": "write to ops@rv-other.example"}}`)), testKey)
	if r.code != 1 {
		t.Fatalf("the marked one exited %d", r.code)
	}
	for name, c := range map[string]struct{ in, of, values, want string }{
		"no such variable":     {in, in, `gpu9.serial: X1`, `no variable "gpu9.serial"`},
		"a value of no MAC":    {in, in, `bmc.mac: rvplanted`, "bmc.mac takes the MAC address of one card"},
		"a sign it lacks":      {in, in, `gpu1.serial: "a<b"`, "gpu1.serial takes 1 to 128 of the characters"},
		"two that are one":     {in, in, `gpu1.serial: X1, bmc.serial: x1`, "gpu1.serial and bmc.serial would be the same"},
		"a URL that is there":  {paths, paths, drive + `: Slot1`, "two resources of the capture would have the same URL"},
		"the map of another":   {in, other, ``, "the map is not of this capture"},
		"an output not usable": {marked, marked, ``, "it still has its marker"},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			doc := writeTemp(t, "values.yaml", "apiVersion: roost/v1\nkind: VariableValues\nvalues: {"+c.values+"}\n")
			err := sanitize.Fill(t.Context(), sanitize.Filling{In: c.in, Map: c.of + mapSuffix, Values: doc,
				Out: filepath.Join(dir, "out")})
			if exit.Code(err) != 2 || !strings.Contains(err.Error(), c.want) {
				t.Errorf("it says %v, want %q", err, c.want)
			}
			if left := entries(t, dir); len(left) > 0 {
				t.Errorf("it left %q", left)
			}
		})
	}
}

// The map holds none of the originals.
func TestMapHoldsNoOriginal(t *testing.T) {
	t.Parallel()
	out, _ := sanitized(t, rvMachine(t), testKey)
	text := strings.ToLower(string(readFile(t, out+mapSuffix)))
	for _, v := range []string{"a1:b2:c3", "a1b2c3", "rvser21799", "rvb0008x", "rvbmc07", "lab.example", "rvperson",
		"rvsecret", "time7"} {
		if strings.Contains(text, v) {
			t.Errorf("the map holds %q", v)
		}
	}
}

// A value of the input that a stand-in holds on purpose costs nothing. One that it holds by chance costs the map that variable.
func TestMapOfHeldValues(t *testing.T) {
	t.Parallel()
	body := `{"MACAddress": "0E:11:22:33:44:55", "UUID": "3b1f8a52-7c1e-4b7a-9d55-0c2e6f7a8b91", "HostName": "rvhost7",` +
		` "AssetTag": "%s", "SerialNumber": "5A5A5A5A"}`
	run := func(tag string) (map[string]string, ran) {
		in := small(t, func(c *capdir.Capture) { c.Target = "https://rvhost7" }, jsonAt(sys, fmt.Sprintf(body, tag)))
		out, r := sanitized(t, in, testKey)
		kinds := map[string]string{}
		for _, v := range variablesIn(t, out) {
			kinds[v.Kind] = v.Value
		}
		return kinds, r
	}
	const said = "a variable of the kind host is not in the map"
	kinds, r := run("0E:11:22")
	if r.code != 0 || kinds["mac"] == "" || kinds["uuid"] == "" || kinds["host"] == "" || strings.Contains(r.text(), said) {
		t.Fatalf("with the maker's digits and 5a5a5a5a: exit %d, %v (%s)", r.code, kinds, r.text())
	}
	kinds, r = run(strings.TrimPrefix(kinds["host"], "host-"))
	if r.code != 0 || kinds["host"] != "" || kinds["mac"] == "" || !strings.Contains(r.text(), said) {
		t.Errorf("with what was drawn for a host: exit %d, %v (%s)", r.code, kinds, r.text())
	}
}

// FuzzFill holds that whatever a body holds, its clean output can be filled and filled back, and that a map which is cut off or
// broken is refused or read, and ends in no fault.
func FuzzFill(f *testing.F) {
	for _, s := range []string{`{"SerialNumber": "RVSER21799", "Note": "of RVSER21799"}`, `{"MACAddress": "0e:11:22:a1:b2:c3"}`,
		`{"HostName": "rv7.lab.example", "a": "aHR0cHM6Ly9ydjcubGFiLmV4YW1wbGUv"}`, `{"Address": "::ffff:10.77.66.55"}`,
		`{"MACAddress": "0E:11:22:33:44:55", "AssetTag": "0E:11:22", "UUID": "3b1f8a52-7c1e-4b7a-9d55-0c2e6f7a8b91",` +
			` "SerialNumber": "5A5A5A5A"}`} {
		f.Add(s, uint16(300), byte(0))
		f.Add(s, uint16(90), byte('"'))
	}
	f.Fuzz(func(t *testing.T, body string, at uint16, sign byte) {
		if len(body) > 4096 {
			return
		}
		out := filepath.Join(t.TempDir(), "out")
		r := runCommand(t, "--in", small(t, nil, jsonAt(sys, body)), "--out", out, "--key", keyFile(t, testKey))
		if r.code == 5 {
			t.Fatalf("sanitize exits 5 (%q)", r.stderr)
		}
		if r.code != 0 {
			return
		}
		goesRound(t, out, true)
		data := readFile(t, out+mapSuffix)
		if i := int(at) % len(data); sign == 0 {
			data = data[:i]
		} else {
			data[i] = sign
		}
		err := sanitize.Fill(t.Context(), sanitize.Filling{In: out, Map: writeTemp(t, "map", string(data)),
			Values: firstValues(t, out), Out: filepath.Join(t.TempDir(), "next")})
		if c := exit.Code(err); c != 0 && c != 2 {
			t.Errorf("a broken map: %v", err)
		}
	})
}
