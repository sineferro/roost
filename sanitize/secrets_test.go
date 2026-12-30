// SPDX-License-Identifier: BSD-3-Clause

package sanitize

import (
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"html"
	"net/url"
	"strings"
	"testing"

	"github.com/sineferro/roost/identity"
	"github.com/sineferro/roost/internal/rules"
)

const (
	hardPassword = `Hq7&x/Q"z9'Wm`
	weakPassword = "swordfish"
	// holdsSerial is a password with the serial number in it, and longSerial a serial number with a password in it.
	plainSerial   = "QXB0099812"
	holdsSerial   = `p&QXB0099812!x`
	innerSecret   = "Kd83hQx2"
	longSerial    = "SN-Kd83hQx2-7741"
	shortPassword = "Zq4!"
)

// secretSweeper sweeps the passwords and serial numbers above, and the words Operator and LogEntryV12 as passwords too.
func secretSweeper(t testing.TB) *sweeper {
	t.Helper()
	s, spelled := &sweeper{}, &secrets{}
	for _, v := range []string{hardPassword, weakPassword, holdsSerial, innerSecret, "0000", "abc", "Operator", "LogEntryV12",
		shortPassword} {
		word := v == "Operator" || v == "LogEntryV12"
		s.add(v, pattern{repl: constant(redaction(len(v))), class: string(identity.Secret), whole: word})
		if err := spelled.add(v, word); err != nil {
			t.Fatal(err)
		}
	}
	for _, v := range []string{plainSerial, longSerial} {
		s.add(v, pattern{repl: constant("SER" + v[len(v)-3:]), class: string(identity.Serial)})
	}
	s.addSpelled(spelled)
	s.build()
	return s
}

func in64(v string) string { return base64.StdEncoding.EncodeToString([]byte(v)) }

func TestSweepSecrets(t *testing.T) {
	s := secretSweeper(t)
	hexed := hex.EncodeToString([]byte(hardPassword))
	for _, c := range []struct{ name, in, want string }{
		{"a secret takes as many bytes as it is written in", "a " + html.EscapeString(hardPassword) + " b",
			"a " + redaction(len(html.EscapeString(hardPassword))) + " b"},
		{"glued to letters", "PASS" + hardPassword + "x", "PASS<redacted:13>x"},
		{"in another case, as a word", "the KD83HQX2 key", "the <redacted:8> key"},
		{"two side by side", hexed + html.EscapeString(hardPassword), redaction(len(hexed)) + "<redacted:25>"},
		{"a redaction is not swept again", "<redacted:12> 0000 <redacted:1>", "<redacted:12> <redacted:4> <redacted:1>"},
		{"a secret that holds a serial number goes whole", "x " + holdsSerial + " y", "x <redacted:14> y"},
		{"and so does it escaped", "x " + html.EscapeString(holdsSerial) + " y", "x <redacted:18> y"},
		{"in a URL a redaction is escaped too", "x " + url.QueryEscape(holdsSerial) + " y", "x %3Credacted:14%3E y"},
		{"the serial number alone", "x " + plainSerial + " y", "x SER812 y"},
		{"a serial number that holds a secret", "x " + longSerial + " y", "x SER741 y"},
		{"a weak secret as a word", "is swordfish.", "is <redacted:9>."},
		{"a weak secret in base64", "is " + in64(weakPassword), "is <redacted:12>"},
		{"a weak secret in hex", "is " + hex.EncodeToString([]byte(weakPassword)), "is <redacted:18>"},
		{"a weak secret within a word", "two swordfishes", "two swordfishes"},
		{"a number within a number", "at 10000 rpm, id 7e0000a1", "at 10000 rpm, id 7e0000a1"},
		{"a word that is a secret, whole", "Operator", "Operator"},
		{"another", "LogEntryV12", "LogEntryV12"},
		{"a word in a link", "/x/Operator/y", "/x/Operator/y"},
		{"another in a link", "/x/LogEntryV12/y", "/x/LogEntryV12/y"},
		{"a weak secret after an escape", `up\nswordfish`, `up\n<redacted:9>`},
		{"in a text", "set to Operator now", "set to <redacted:8> now"},
		{"such a word within another", "two LogEntryV12s", "two LogEntryV12s"},
		{"in base64", "is " + in64("Operator"), "is <redacted:12>"},
		{"a secret of three bytes, as it is alone", "abc 616263 YWJj", "<redacted:3> 616263 YWJj"},
		{"a secret of four", "is " + in64(shortPassword), "is <redacted:8>"},
		{"no secret", "the fan at 40% & up, see http://h/a&amp;d", "the fan at 40% & up, see http://h/a&amp;d"},
	} {
		if got := s.sweep(c.in, false).text; got != c.want {
			t.Errorf("%s: %q became %q, want %q", c.name, c.in, got, c.want)
		}
	}
}

// What the report shows of a name hides a secret in it, however it is spelled.
func TestMaskSecrets(t *testing.T) {
	s := secretSweeper(t)
	for _, spelled := range []string{hardPassword, html.EscapeString(hardPassword), in64(hardPassword), in64(weakPassword)} {
		if got := maskWith(s.masks, "Note "+spelled); got != "Note "+hidden {
			t.Errorf("%q is shown as %q", spelled, got)
		}
		if len(s.spans("Note "+spelled, false)) == 0 {
			t.Errorf("%q is not known to hold what the report must not quote", spelled)
		}
	}
}

func TestSecretsBounds(t *testing.T) {
	s := &secrets{}
	for _, v := range []string{"a&b", strings.Repeat("&", rules.MaxValue+1)} {
		if err := s.add(v, false); err != nil || s.bytes != 0 || s.in("x "+html.EscapeString(v)) != nil {
			t.Errorf("a secret of %d bytes: %v, %d bytes; want it left to the sweep", len(v), err, s.bytes)
		}
	}
	s.bytes = maxSpelledBytes - 4
	if err := s.add("a&bc", false); err != nil || len(s.in("a&amp;bc")) != 1 {
		t.Errorf("the last secret that fits: %v", err)
	}
	if err := s.add("a&bd", false); !errors.Is(err, errTooSecret) {
		t.Errorf("one more: %v, want errTooSecret", err)
	}
	if (*secrets)(nil).in("a&amp;bc") != nil {
		t.Error("no secrets found one")
	}
}

// The check of the output knows nothing of what the sweep looks for, so it finds each spelling by itself, and some that the sweep
// does not know.
func TestCoded(t *testing.T) {
	s := secretSweeper(t)
	at := func(text string) [][2]int {
		var out [][2]int
		for _, l := range s.coded(text) {
			out = append(out, [2]int{l.at, l.at + len(l.text)})
		}
		return out
	}
	quoted, _ := json.Marshal(hardPassword)
	inJSON := strings.Trim(string(quoted), `"`)
	user := "root:" + hardPassword
	for _, spelled := range []string{
		html.EscapeString(hardPassword), html.EscapeString(html.EscapeString(hardPassword)), inJSON,
		strings.ReplaceAll(strings.ReplaceAll(inJSON, `\`, `\\`), `"`, `\"`), strings.ReplaceAll(inJSON, "/", `\/`),
		`Hq7\x26x\/Q\x22z9\'Wm`, url.QueryEscape(hardPassword), url.PathEscape(hardPassword),
		hex.EncodeToString([]byte(hardPassword)),
		strings.ToUpper(hex.EncodeToString([]byte(hardPassword))), in64(hardPassword), in64(user),
		in64("a" + user), in64("ab" + user),
		base64.RawURLEncoding.EncodeToString([]byte(user + " ok")),
	} {
		if len(at("is "+spelled+" now")) == 0 {
			t.Errorf("not found in %q", spelled)
		}
	}
	deep := in64(html.EscapeString(hardPassword))
	if s.sweep(deep, false).text != deep {
		t.Error("the sweep finds an escaped secret in base64 now: choose another that it does not")
	}
	for _, before := range []string{"x", "/x", "x/y"} {
		if got := at(before + deep); len(got) == 0 || got[0][0] != 0 {
			t.Errorf("after %q an escaped secret in base64 is found at %v", before, got)
		}
	}
	for _, after := range []string{"", "x", "xy", "xyz"} {
		if got := at(strings.TrimRight(deep, "=") + after); len(got) == 0 {
			t.Errorf("before %q an escaped secret in base64 is not found", after)
		}
	}
	inURL := base64.RawURLEncoding.EncodeToString([]byte("\xfb\xef>>>???" + html.EscapeString(hardPassword)))
	if got := at(inURL); !strings.Contains(inURL, "-") || !strings.Contains(inURL, "_") || len(got) == 0 {
		t.Errorf("an escaped secret is not found in %q", inURL)
	}
	if got := at(deep + " and " + deep); len(got) != 2 {
		t.Errorf("of two escaped secrets in base64 %d are found", len(got))
	}
	if got := at("a" + hex.EncodeToString([]byte(html.EscapeString(hardPassword)))); len(got) == 0 {
		t.Error("an escaped secret in hex is not found after another digit")
	}
	for _, c := range []struct {
		name, in string
		want     [2]int
	}{
		{"an escaped secret in base64", "is " + deep + " now", [2]int{3, 3 + len(strings.TrimRight(deep, "="))}},
		{"base64 in base64", in64(in64("root:" + hardPassword)), [2]int{0, len(in64(in64("root:" + hardPassword)))}},
		{"hex in base64", in64(hex.EncodeToString([]byte(innerSecret))), [2]int{0, 22}},
		{"a weak password of a user", "Basic " + in64("root:abc"), [2]int{6, 17}},
		{"escaped three times", html.EscapeString(html.EscapeString(html.EscapeString(hardPassword))), [2]int{0, 49}},
	} {
		if got := at(c.in); len(got) == 0 || got[0] != c.want {
			t.Errorf("%s: found at %v, want %v first", c.name, got, c.want)
		}
	}
	for _, in := range []string{"", "plain text", hardPassword, shortPassword, "%30%30%30%30", in64("the abc of 0000"),
		in64("root:abcd"),
		in64("Operator"), "two swordfishes", strings.Repeat("QUJD", 64), html.EscapeString("a & b < c"), "%41 twoswordfishes",
		`n:\u00300\u00300`,
		in64(plainSerial)} {
		if got := at(in); got != nil {
			t.Errorf("%q: a secret at %v", in, got)
		}
	}
	if (&sweeper{}).coded(deep) != nil {
		t.Error("a sweep of no secrets found one")
	}
}

// FuzzSecrets holds the spans that the secrets of a run give to what the library makes of the text: replaced one by one, they
// give it again. What a check by decoding finds lies within the text.
func FuzzSecrets(f *testing.F) {
	for _, text := range []string{"", hardPassword, "a <redacted:3> " + html.EscapeString(hardPassword) +
		in64("root:"+hardPassword),
		"is swordfish, " + url.QueryEscape(hardPassword) + "Kd83hQx2", "<redacted:",
		in64(html.EscapeString(hardPassword)), `\u0041\x`} {
		f.Add(text)
	}
	s := secretSweeper(f)
	f.Fuzz(func(t *testing.T, text string) {
		for _, scrub := range []func(string) string{s.spelled.any.String, s.spelled.common.String} {
			var got, want strings.Builder
			at := 0
			for _, sp := range redactedIn(text, scrub) {
				if sp[0] < at || sp[1] <= sp[0] || sp[1] > len(text) {
					t.Fatalf("%q: a secret at %v, after %d", text, sp, at)
				}
				got.WriteString(text[at:sp[0]] + redaction(sp[1]-sp[0]))
				at = sp[1]
			}
			got.WriteString(text[at:])
			at = 0
			for _, m := range append(markers(text), [2]int{len(text), len(text)}) {
				want.WriteString(scrub(text[at:m[0]]) + text[m[0]:m[1]])
				at = m[1]
			}
			if got.String() != want.String() {
				t.Fatalf("%q: the spans make it %q, the library %q", text, got.String(), want.String())
			}
		}
		for _, l := range s.coded(text) {
			if l.at < 0 || l.text == "" || !strings.HasPrefix(text[min(l.at, len(text)):], l.text) {
				t.Fatalf("%q: a coded secret %q at %d", text, l.text, l.at)
			}
		}
	})
}
