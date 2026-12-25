// SPDX-License-Identifier: BSD-3-Clause

package e2e_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

const (
	inbandDMI = "# dmidecode 3.3\nSystem Information\n\tManufacturer: Example Systems\n\tSerial Number: QB7Y2231904\n" +
		"\tUUID: 6f1d2c3b-4a59-4687-9786-a5b4c3d2e1f0\n\tAsset Tag: N/A\n"
	inbandPCI = "01:00.0 Ethernet controller [0200]: Example Adapter [1234:7000]\n\tCapabilities: [48] Vital Product Data\n" +
		"\t\t\t[PN] Part number: EX7000\n\t\t\t[SN] Serial number: EXNIC00001234\n" +
		"\tCapabilities: [140 v1] Device Serial Number 00-00-5e-ff-ff-a1-b2-c3\n"
	inbandSys = "/sys/devices/pci0000:00/0000:00:01.0/0000:01:00.0/net/enx00005ea1b2c3\n/sys/devices/quux-QB7Y2231904\n"
	inbandHW  = `{"id": "marble-n17", "serial": "QB7Y2231904", "children": [{"id": "network", "serial": "00:00:5e:a1:b2:c3"}]}`
)

// inbandDir is a directory of one machine's in-band output, under the tools' names.
func inbandDir(t *testing.T) string {
	return ipmiDir(t, map[string]string{"dmidecode": inbandDMI, "lspci-vvv": inbandPCI,
		"sys-devices": inbandSys, "lshw.json": inbandHW})
}

// leftInband is what of inbandDir's identifiers a text holds.
func leftInband(text string) []string {
	var left []string
	for _, v := range []string{"qb7y2231904", "6f1d2c3b", "exnic00001234", "a1-b2-c3", "a1b2c3", "a1:b2:c3", "marble"} {
		if strings.Contains(strings.ToLower(text), v) {
			left = append(left, v)
		}
	}
	return left
}

func TestInband(t *testing.T) {
	t.Parallel()
	t.Run("a machine's files are sanitized under one mapping, reported, and clean for verify", func(t *testing.T) {
		in := inbandDir(t)
		writtenFile(t, filepath.Join(in, "notes"), []byte("marble"))
		out, r := sanitized(t, in, testKey)
		all := outputFiles(t, out)
		if r.code != 0 || len(all) != 4 || !absent(t, filepath.Join(out, "UNSANITIZED")) {
			t.Fatalf("exit %d with %d files (stderr %q), want 0 and 4, unmarked", r.code, len(all), r.stderr)
		}
		report := string(readFile(t, defaultReport(out)))
		for name, data := range withReport(t, out) {
			if left := leftInband(string(data)); left != nil {
				t.Errorf("%s holds %q", name, left)
			}
		}
		serial := regexp.MustCompile(`serial-[0-9a-f]{6}-[0-9a-f]{6}`)
		if a, b := serial.FindString(string(all["dmidecode"])), serial.FindString(string(all["lshw.json"])); a == "" || a != b {
			t.Errorf("one serial number became %q and %q", a, b)
		}
		nic := regexp.MustCompile(`enx00005e(5a[0-9a-f]{4})`).FindStringSubmatch(string(all["sys-devices"]))
		if nic == nil || !strings.Contains(strings.ReplaceAll(string(all["lspci-vvv"]), "-", ""), "00005effff"+nic[1]) ||
			!strings.Contains(strings.ReplaceAll(string(all["lshw.json"]), ":", ""), "00005e"+nic[1]) {
			t.Errorf("one MAC address became several: %q", all)
		}
		var doc struct {
			Ignored int              `json:"ignored"`
			Unread  []map[string]any `json:"unread"`
		}
		if err := json.Unmarshal([]byte(report), &doc); err != nil {
			t.Fatal(err)
		}
		if n := reportOf(t, out).Counts; n.Redacted != 1 || n.Classes["mac"] != 1 || n.Classes["serial"] != 2 {
			t.Errorf("counts %+v", n)
		}
		if doc.Ignored != 1 || len(doc.Unread) != 1 || doc.Unread[0]["file"] != "sys-devices" ||
			doc.Unread[0]["shape"] != "aaaa-AA9A9999999" || doc.Unread[0]["count"] != 1.0 || doc.Unread[0]["length"] != 16.0 {
			t.Errorf("ignored %d, unread %v", doc.Ignored, doc.Unread)
		}
		if v := runVerify(t, "--in", out); v.code != 0 {
			t.Errorf("verify of the output: exit %d (%q)", v.code, v.stderr)
		}
	})
	t.Run("verify of the raw files finds what is there and quotes none of it", func(t *testing.T) {
		v := runVerify(t, "--in", inbandDir(t))
		if v.code != 1 || leftInband(v.text()) != nil {
			t.Errorf("exit %d, %q", v.code, v.text())
		}
		for _, want := range []string{`"dmidecode" at "/3"`, `"dmidecode" at "/4"`, `"lspci-vvv" at "/3"`, `"lspci-vvv" at "/4"`,
			`"lshw.json" at "/0"`, `"sys-devices" at "/0"`, `"sys-devices" at "/1"`} {
			if !strings.Contains(v.stderr, want) {
				t.Errorf("no finding in %s: %q", want, v.stderr)
			}
		}
	})
	t.Run("verify finds a value that is never kept, whatever its form", func(t *testing.T) {
		in := ipmiDir(t, map[string]string{"dmidecode": "OEM-specific Type\n\tStrings:\n\t\tlonely\n",
			"sys-devices": "/sys/devices/virtual/block/lonely\n"})
		v := runVerify(t, "--in", in)
		if v.code != 1 || !strings.Contains(v.stderr, `"dmidecode" at "/2"`) ||
			!strings.Contains(v.stderr, `"sys-devices" at "/0"`) {
			t.Errorf("exit %d, %q", v.code, v.stderr)
		}
	})
	t.Run("--tools names the files, whatever they are called, and the output has the tools' names", func(t *testing.T) {
		in := ipmiDir(t, map[string]string{"marble-n17.dmi.txt": inbandDMI, "dmidecode": "not read"})
		out, r := sanitized(t, in, testKey, "--tools", "marble-n17.dmi.txt=dmidecode")
		all := outputFiles(t, out)
		if r.code != 0 || len(all) != 1 || leftInband(string(all["dmidecode"])) != nil {
			t.Errorf("exit %d, files %q", r.code, all)
		}
	})
	t.Run("a denylist's word is a finding, the output stays marked, and its waiver lets it go", func(t *testing.T) {
		in, deny := inbandDir(t), writeTemp(t, "deny", "Example Adapter\n")
		out, r := sanitized(t, in, testKey, "--denylist", deny)
		rep := reportOf(t, out)
		if r.code != 1 || absent(t, filepath.Join(out, "UNSANITIZED")) || len(rep.Findings) != 1 ||
			rep.Findings[0].Context != "<match>" {
			t.Fatalf("exit %d, findings %+v", r.code, rep.Findings)
		}
		// With no denylist the scan sees nothing, and the marker says that a run did.
		if v := runVerify(t, "--in", out); v.code != 1 || !strings.Contains(v.stderr, "still holds the marker UNSANITIZED") {
			t.Errorf("verify of the marked output: exit %d (%q), want 1 naming the marker", v.code, v.stderr)
		}
		waiver := writeTemp(t, "waivers", waivers(waiverFor(rep.Findings[0], "a product's name")))
		if _, r := sanitized(t, in, testKey, "--denylist", deny, "--waivers", waiver); r.code != 0 {
			t.Errorf("waived: exit %d (%q)", r.code, r.stderr)
		}
	})
	t.Run("a machine's identity map carries its pseudonyms into a later run with the same key", func(t *testing.T) {
		m := filepath.Join(t.TempDir(), "map")
		first, _ := sanitized(t, inbandDir(t), testKey, "--emit-map", m)
		later := ipmiDir(t, map[string]string{"lspci": "00:01.0 Bridge: board QB7Y2231904\n"})
		out, r := sanitized(t, later, testKey, "--map-in", m)
		serial := regexp.MustCompile(`serial-[0-9a-f]{6}-[0-9a-f]{6}`)
		a, b := serial.Find(outputFiles(t, first)["dmidecode"]), serial.Find(outputFiles(t, out)["lspci"])
		if r.code != 0 || len(a) == 0 || !slices.Equal(a, b) {
			t.Errorf("exit %d, %q then %q", r.code, a, b)
		}
	})
	t.Run("refusals quote nothing of the input and leave nothing", func(t *testing.T) {
		in, key := inbandDir(t), keyFile(t, testKey)
		writtenFile(t, filepath.Join(in, "other"), []byte("marble\n"))
		run := func(what, want string, args ...string) {
			t.Helper()
			out := filepath.Join(t.TempDir(), "out")
			r := runSanitize(t, append([]string{"--in", in, "--out", out, "--key", key}, args...)...)
			if r.code != 2 || !strings.Contains(r.stderr, want) || leftInband(r.text()) != nil || !absent(t, out) ||
				!absent(t, defaultReport(out)) {
				t.Errorf("%s: exit %d (%q), want 2 with %q and nothing left", what, r.code, r.stderr, want)
			}
		}
		run("a file of no tool's form", "file of dmidecode is not in its tool's form", "--tools", "other=dmidecode")
		writtenFile(t, filepath.Join(in, "none"), nil)
		run("an empty file", "file of lshw.json is empty", "--tools", "none=lshw.json")
		run("a file that is not there", "file of lspci is missing", "--tools", "absent=lspci")
		run("a tool that is none", "a tool that is none of lspci", "--tools", "other=lsusb")
		run("two files of one tool", "two files of one tool", "--tools", "other=lspci,lspci-vvv=lspci")
		run("one file twice", "each file once", "--tools", "other=lspci,other=dmidecode")
		run("no tool", "FILE=TOOL", "--tools", "other")
		run("a file outside", "outside --in", "--tools", "../other=lspci")
		run("a metrics file with it", "are of a capture", "--metrics", filepath.Join(in, "other"), "--metrics-out",
			filepath.Join(t.TempDir(), "m"))
	})
	t.Run("a file past its bound is refused, and a listing has a bound of its own", func(t *testing.T) {
		for name, size := range map[string]int64{"lspci": 16<<20 + 1, "sys-devices": 256<<20 + 1} {
			in := inbandDir(t)
			big := filepath.Join(in, name)
			writtenFile(t, big, nil)
			if err := os.Truncate(big, size); err != nil {
				t.Fatal(err)
			}
			v := runCommand(t, "verify", "--in", in)
			if v.code != 2 || !strings.Contains(v.stderr, name+" is missing, unreadable or too large") {
				t.Errorf("%s: exit %d (%q)", name, v.code, v.stderr)
			}
			os.Remove(big)
			writtenFile(t, big, nil)
			if err := os.Truncate(big, size-1); err != nil { // of zeros, which are no tool's form
				t.Fatal(err)
			}
			if v := runCommand(t, "verify", "--in", in); v.code != 2 || strings.Contains(v.stderr, "too large") {
				t.Errorf("%s within its bound: exit %d (%q)", name, v.code, v.stderr)
			}
		}
	})
	t.Run("a file with a tool's name beside IPMI dumps is one that the output leaves out", func(t *testing.T) {
		out, r := sanitized(t, ipmiDir(t, map[string]string{"fru": " Board Product : X\n", "lspci": inbandPCI}), testKey)
		if all := outputFiles(t, out); r.code != 0 || len(all) != 1 || all["fru"] == nil {
			t.Errorf("exit %d (%q), files %q", r.code, r.stderr, all)
		}
	})
	t.Run("verify refuses an output that holds another file, by its name", func(t *testing.T) {
		out, _ := sanitized(t, inbandDir(t), testKey)
		writtenFile(t, filepath.Join(out, "lspci-new.txt"), []byte("marble"))
		if v := runVerify(t, "--in", out); v.code != 2 || !strings.Contains(v.stderr, `"lspci-new.txt"`) ||
			strings.Contains(v.stderr, "marble") {
			t.Errorf("exit %d (%q), want 2 naming the file", v.code, v.stderr)
		}
	})
	t.Run("what is lost is told, and plainly where it is most of a file", func(t *testing.T) {
		in := inbandDir(t)
		_, r := sanitized(t, in, testKey)
		if !strings.Contains(r.stderr, "sys-devices: 1 values of 16 bytes") || strings.Contains(r.stderr, "most of the file") ||
			strings.Contains(r.stderr, "dmidecode: ") {
			t.Errorf("stderr %q", r.stderr)
		}
		writtenFile(t, filepath.Join(in, "dmidecode"), []byte(strings.ReplaceAll(inbandDMI, "\t", "        ")))
		_, r = sanitized(t, in, testKey)
		if r.code != 0 || !strings.Contains(r.stderr, "dmidecode: 4 values of ") ||
			strings.Count(r.stderr, "which is most of the file") != 1 {
			t.Errorf("exit %d, stderr %q", r.code, r.stderr)
		}
	})
	t.Run("the report of a clean run lists the texts that were kept, and that of one with a finding none", func(t *testing.T) {
		in := ipmiDir(t, map[string]string{"dmidecode": inbandDMI + "\tFamily: at lonely S/N Q\n\tVersion: Not Present\n"})
		type entry struct {
			File, Field, Text string
			Length, Count     int
		}
		kept := func(args ...string) (int, []entry) {
			out, r := sanitized(t, in, testKey, args...)
			var doc struct{ Kept []entry }
			if err := json.Unmarshal(readFile(t, defaultReport(out)), &doc); err != nil {
				t.Fatal(err)
			}
			return r.code, doc.Kept
		}
		want := []entry{{"dmidecode", "manufacturer", "Example Systems", 15, 1},
			{"dmidecode", "family", "at lonely S/N <redacted:1>", 26, 1}}
		if code, got := kept(); code != 0 || !slices.Equal(got, want) {
			t.Errorf("exit %d, kept %+v, want %+v", code, got, want)
		}
		if code, got := kept("--denylist", writeTemp(t, "deny", "lonely\n")); code != 1 || got != nil {
			t.Errorf("exit %d, kept %+v, want none beside a finding", code, got)
		}
	})
}
