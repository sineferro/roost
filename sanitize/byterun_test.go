// SPDX-License-Identifier: BSD-3-Clause

package sanitize

import (
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/sineferro/roost/identity"
)

const (
	knownSerial = "RVB2K9Q7741"
	knownSecret = "rv-Pass-4471"
	knownName   = "Rvmond"
	knownHost   = "rvh7"
	knownMAC    = "02:00:5e:5a:7e:91"
	knownIP     = "10.44.17.93"
	knownIPv6   = "2001:db8::4a59:4687:9786:a5b4"
	knownUUID   = "6f1d2c3b-4a59-4687-9786-a5b4c3d2e1f0"
)

// knowing is a sweeper that knows one serial number, one secret and two names.
func knowing(t testing.TB) *sweeper {
	t.Helper()
	s := &sweeper{}
	s.add(knownSerial, pattern{class: string(identity.Serial), repl: func(string) string { return "RVDRAWN0001" }})
	s.add(knownSecret, pattern{class: string(identity.Secret), repl: func(string) string { return redaction(len(knownSecret)) }})
	s.add(knownName, pattern{class: string(identity.Name), repl: func(string) string { return "host-0a1b2c3d" }})
	s.add(knownHost, pattern{class: string(identity.Name), repl: func(string) string { return "host-0a1b2c3e" }})
	spelled := &secrets{}
	if err := spelled.add(knownSecret, false); err != nil {
		t.Fatal(err)
	}
	s.addSpelled(spelled)
	for v, c := range map[string]identity.Class{knownMAC: identity.MAC, knownIP: identity.IP, knownIPv6: identity.IP,
		knownUUID: identity.UUID, "10.0.0.1": identity.IP, "10.44.0.7": identity.IP, "::ffff:10.44.17.94": identity.IP,
		"10.44.17.95/24": identity.IP, "00:00:00:00:00:01": identity.MAC} {
		s.add(v, pattern{class: string(c), repl: func(string) string { return "drawn" }})
		s.raw.add(c, v)
	}
	s.build()
	return s
}

// bytesAs writes every byte of v by format, with sep between.
func bytesAs(v, format, sep string) string {
	var out []string
	for _, c := range []byte(v) {
		out = append(out, fmt.Sprintf(format, c))
	}
	return strings.Join(out, sep)
}

func TestSpelledBytesGo(t *testing.T) {
	s := knowing(t)
	for _, v := range []string{knownSerial, knownSecret} {
		b64 := base64.StdEncoding.EncodeToString([]byte("id " + v + " end"))
		utf16 := strings.Join(strings.Split(v, ""), "\x00") + "\x00"
		for what, in := range map[string]string{
			"nothing between": bytesAs(v, "%02x", ""), "blanks": bytesAs(v, "%02X", " "), "commas": bytesAs(v, "%02x", ","),
			"commas and blanks": bytesAs(v, "0x%02x", ", "), "colons": bytesAs(v, "%02x", ":"), "dashes": bytesAs(v, "%02x", "-"),
			"escapes": bytesAs(v, `\x%02x`, ""), "dots": bytesAs(v, "%02x", "."),
			"decimal": bytesAs(v, "%d", " "), "a list": bytesAs(v, "%d", ", "),
			"words of two bytes":    strings.ReplaceAll(bytesAs(v+"\x00"[:len(v)%2], "%02x", " ")+" ", " ", ""),
			"other bytes around":    "00 0b " + bytesAs(v, "%02x", " ") + " 00 ff",
			"two bytes a character": bytesAs(utf16, "%02x", " "),
			"half a byte before":    "a" + bytesAs(v, "%02x", ""),
			"a line break":          bytesAs(v[:5], "%02x", " ") + "\n" + bytesAs(v[5:], "%02x", " "),
			"a dump":                strings.TrimSpace(hex.Dump([]byte("0123456789" + v))),
			"base64 of lines":       b64[:7] + "\n" + b64[7:], "base64 of indented lines": b64[:9] + "\r\n  " + b64[9:],
		} {
			got := s.sweep("raw: "+in+" (end)", false)
			want := "raw: " + redaction(len(in)) + " (end)"
			if what == "a dump" { // its last line's column has room for the end too
				want = "raw: " + redaction(len(in)+len(" (end)"))
			}
			if got.text != want {
				t.Errorf("%s: %q became %q", what, in, got.text)
			}
		}
	}
}

// An address or a UUID goes too where its own bytes are written as numbers, but not where they are its text.
func TestRawBytesGo(t *testing.T) {
	s := knowing(t)
	const uuid = "6f 1d 2c 3b 4a 59 46 87 97 86 a5 b4 c3 d2 e1 f0"
	for in, goes := range map[string]string{
		"rsp: 11 02 00 5e 5a 7e 91":     "11 02 00 5e 5a 7e 91",
		"0x02 0x00 0x5e 0x5a 0x7e 0x91": "0x02 0x00 0x5e 0x5a 0x7e 0x91",
		"2 0 94 90 126 145":             "2 0 94 90 126 145",
		"rsp: 0a 2c 11 5d":              "0a 2c 11 5d",
		"rsp: 00 0a 2c 11 5d":           "00 0a 2c 11 5d",
		"rsp: 00 0a 2c 11 5e":           "00 0a 2c 11 5e",
		"rsp: 00 0a 2c 11 5f":           "00 0a 2c 11 5f",
		"10, 44, 17, 93":                "10, 44, 17, 93",
		"at 0x0a2c115d":                 "0x0a2c115d",
		uuid:                            uuid,
		"3b 2c 1d 6f 59 4a 87 46 97 86 a5 b4 c3 d2 e1 f0":   "3b 2c 1d 6f 59 4a 87 46 97 86 a5 b4 c3 d2 e1 f0",
		"f0 e1 d2 c3 b4 a5 86 97 87 46 59 4a 3b 2c 1d 6f":   "f0 e1 d2 c3 b4 a5 86 97 87 46 59 4a 3b 2c 1d 6f",
		"20 01 0d b8 00 00 00 00 4a 59 46 87 97 86 a5 b4 .": "20 01 0d b8 00 00 00 00 4a 59 46 87 97 86 a5 b4",
	} {
		if got, want := s.sweep(in, false).text, strings.Replace(in, goes, redaction(len(goes)), 1); got != want {
			t.Errorf("%q became %q, want %q", in, got, want)
		}
	}
	for in, want := range map[string]string{
		knownMAC + " 10 20": "drawn 10 20", "11:" + knownMAC + ":12": "11:drawn:12", knownUUID + ", 7": "drawn, 7",
		knownIP + " 7": "drawn 7", "at " + knownIP + " up": "at drawn up", "log_" + knownIPv6: "log_drawn",
		"10 0 0 1": "10 0 0 1", "10 44 0 7": "10 44 0 7",
		"0a 2c 11 5d 00 01": "0a 2c 11 5d 00 01", "00 00 00 00 00 01": "00 00 00 00 00 01",
		"02005e5a7e91": "02005e5a7e91",
	} {
		if got := s.sweep(in, false).text; got != want {
			t.Errorf("%q became %q, want %q", in, got, want)
		}
	}
}

// Numbers that spell nothing known stay byte for byte.
func TestOtherBytesStay(t *testing.T) {
	s := knowing(t)
	for _, in := range []string{
		"raw: 00 0b 52 56 42 32 4b 39 00 ff", "02:00:00:aa:bb:cc", "7d4f5b1e-22c3-4a19-9b10-0f55a1c0de77",
		"2001:db8:52:56::4232", "4.10.25.37 of 2025-01-02T03:04:05Z", "SEL 82, 86, 66, 50", strings.Repeat("9f86d081", 8),
		// A certificate spells its subject, whose words are names.
		bytesAs("\x06"+knownName+"\x0b", "%02x", ""), base64.StdEncoding.EncodeToString([]byte("O=" + knownName + ", C=US")),
		hex.Dump([]byte("nothing of note stands in these")), "a line\nand another\n" + strings.Repeat("QUJDREVG\n", 4),
	} {
		if got := s.sweep(in, false); got.text != in {
			t.Errorf("%q became %q", in, got.text)
		}
	}
}

// Of base64 over many lines only those that the secret stands on go, and none for one that a single line holds.
func TestBrokenBase64KeepsOtherLines(t *testing.T) {
	s := knowing(t)
	b64 := base64.StdEncoding.EncodeToString([]byte(strings.Repeat("abc", 5) + knownSecret + strings.Repeat("xyz", 9)))
	var lines []string
	for at := 0; at < len(b64); at += 24 {
		lines = append(lines, b64[at:min(at+24, len(b64))])
	}
	want := lines[2]
	got := s.sweep("cert\n"+strings.Join(lines, "\n"), false).text
	if !strings.HasPrefix(got, "cert\n"+redaction(49)+"\n") || !strings.HasSuffix(got, "\n"+want) {
		t.Errorf("became %q", got)
	}
	one := base64.StdEncoding.EncodeToString([]byte(knownSecret))
	if got := s.sweep("echo "+one+"\necho more", false).text; got != "echo "+redaction(len(one))+"\necho more" {
		t.Errorf("a secret on one line: %q", got)
	}
	one = base64.StdEncoding.EncodeToString([]byte("sn=" + knownSerial + ";"))
	if got := s.sweep("echo "+one+"\necho more", false).text; got != "echo "+redaction(len(one))+"\necho more" {
		t.Errorf("a serial number on one line: %q", got)
	}
}

// Lines break base64 and hex anywhere, and what stands before a run may be of its alphabet too: a group starts at any character.
func TestBrokenRunsGoWhereverTheyStart(t *testing.T) {
	s := knowing(t)
	broken := func(run string) string { return run[:12] + "\n" + run[12:] }
	std := base64.StdEncoding.EncodeToString([]byte("id " + knownSecret + " end"))
	for what, in := range map[string]string{
		"a group at 0": broken(std), "at 1": broken("a" + std), "at 2": broken("ab" + std), "at 3": broken("abc" + std),
		"with no padding": broken(base64.RawStdEncoding.EncodeToString([]byte("a" + knownSecret))),
		"for URLs": broken(strings.NewReplacer("+", "-", "/", "_").Replace(
			base64.StdEncoding.EncodeToString([]byte("\xfb\xef\xbe\xff\xff\xff" + knownSecret)))),
		"hex, a byte across lines":         broken(bytesAs(knownSecret, "%02x", "")),
		"hex after half a byte, the same":  broken("a" + bytesAs(knownSecret, "%02x", "")),
		"a serial number's, and no secret": broken(bytesAs(knownSerial, "%02X", "")),
	} {
		if got := s.sweep("raw: "+in+" (end)", false).text; got != "raw: "+redaction(len(in))+" (end)" {
			t.Errorf("%s: %q became %q", what, in, got)
		}
	}
}

// A secret that is a machine's name too is one in base64, where names stay.
func TestBrokenRunsOfASecretName(t *testing.T) {
	s := &sweeper{}
	for _, c := range []identity.Class{identity.Name, identity.Secret} {
		s.add(knownName, pattern{class: string(c), repl: func(string) string { return "drawn" }})
	}
	spelled := &secrets{}
	if err := spelled.add(knownName, false); err != nil {
		t.Fatal(err)
	}
	s.addSpelled(spelled)
	s.build()
	in := base64.StdEncoding.EncodeToString([]byte("id " + knownName + " end"))
	in = in[:6] + "\n" + in[6:]
	if got := s.sweep(in, false).text; got != redaction(len(in)) {
		t.Errorf("became %q", got)
	}
}

// A report hides the numbers too, and a host's name with a digit goes, however short.
func TestSpelledBytesAreMasked(t *testing.T) {
	s := knowing(t)
	in := bytesAs(knownSerial, "%02x", " ")
	if got := s.masks("raw " + in); !slices.Contains(got, [2]int{4, 4 + len(in)}) {
		t.Errorf("masked %v, want the whole of %q", got, in)
	}
	if got := s.spans("raw "+in, true); !slices.Contains(got, [2]int{4, 4 + len(in)}) {
		t.Errorf("an original is told at %v, want the whole of %q", got, in)
	}
	in = bytesAs("a "+knownHost, "%02x", ":")
	if got := s.sweep(in, false).text; got != redaction(len(in)) {
		t.Errorf("a host's name became %q", got)
	}
}

func TestByteArrays(t *testing.T) {
	s := knowing(t)
	list := bytesAs(knownSerial, "%d", ", ")
	for body, want := range map[string]int{
		`{"a": [` + list + `]}`:                                      len(knownSerial),
		`{"a": [[1, 2], [ 0,` + list + `,0 ], "x"]}`:                 len(knownSerial) + 2,
		`["` + bytesAs(knownSecret, "0x%02x", `","`) + `"]`:          len(knownSecret),
		`["` + bytesAs(knownSecret, "%02X", `", "`) + `"]`:           len(knownSecret),
		`["` + bytesAs(knownSecret, "%d", `", "`) + `"]`:             len(knownSecret),
		`{"a": "[` + list + `]"}`:                                    0, // a document of its own, swept as one
		`{"a": [82, 86, 66, 50, 75]}`:                                0,
		`{"a": [` + list + `, 256]}`:                                 0,
		`{"a": [[82,86,66,50],[75,57,81,55],[55,52,49,0]]}`:          12,
		`[["RV", 1], [[82,86,66,50],[75,57,81,55,55,52,49]]]`:        11,
		`{"a": ["dump:", "52 56 42 32 4b 39", "51 37 37 34 31 00"]}`: 2,
		`{"a": ["00000: 52 56 42 32  |RVB2|", "00004: 4b 39 51 37  |K9Q7|", "00008: 37 34 31 00", "0000c: 01 02"]}`: 4,
		// What one string holds its own sweep has.
		`{"a": ["fan 2", "52 56 42 32 4b 39 51 37 37 34 31", "fan 3"]}`: 0,
		`["` + bytesAs(knownSerial, "%02x", " ") + ` zz", "31 z"]`:      0,
		`{"a": [2, 0, 94, 90, 126, 145]}`:                               6,
		`{"a": [2, 0, 94, 90, 126, -111]}`:                              6, // bytes with a sign
		`{"a": [17, 2, 0, 94, 90, 126, 145, 7]}`:                        8,
		`{"a": [0, 10, 44, 17, 93]}`:                                    5,
		`{"a": [10, 44, 17, 93, 0, 0]}`:                                 0,
		`{"a": {"b": 82, "c": 86, "d": 66, "e": 50}}`:                   0,
		`{"a": [82, 86`:             0,
		`{"a": [[` + list + `], [1`: len(knownSerial), // a document that is cut short
		`["`:                        0,
	} {
		all, first := s.byteArrays([]byte(body))
		if len(all) != want || len(first) != min(want, 1) {
			t.Errorf("%s: %d elements in %d arrays, want %d", body, len(all), len(first), want)
		}
	}
}

// FuzzByteRuns fuzzes the reading of numbers: each run stands in the text, and only a text with what is known loses anything.
func FuzzByteRuns(f *testing.F) {
	for _, s := range []string{bytesAs(knownSerial, "%02x", " "), hex.Dump([]byte("0123456789" + knownSecret)),
		"0x", `\x`, "52  |a|\n0010: 5",
		"[82,-1,\"0x5\"]", `[[82,86],["52 56 42","32 4b"],{"a":[1]}]`, "02 00 5e 5a 7e 91",
		"QUJD\nREVG=\n\n=", "a\r\r\n", "1  \n"} {
		f.Add(s)
	}
	s := knowing(f)
	f.Fuzz(func(t *testing.T, in string) {
		for _, r := range s.spelledBytes(in) {
			if r[0] < 0 || r[0] >= r[1] || r[1] > len(in) {
				t.Fatalf("%q has a run at %v", in, r)
			}
		}
		all, _ := s.byteArrays([]byte(in))
		for at := range all {
			if at >= len(in) {
				t.Fatalf("%q has an element at %d", in, at)
			}
		}
	})
}
