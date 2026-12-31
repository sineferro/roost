// SPDX-License-Identifier: BSD-3-Clause

package sanitize

import (
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"html"
	"net/url"
	"strconv"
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
	s := &sweeper{}
	for _, v := range []string{hardPassword, weakPassword, holdsSerial, innerSecret, "0000", "abc", "Operator", "LogEntryV12",
		shortPassword} {
		s.secret(v, v == "Operator" || v == "LogEntryV12", nil)
	}
	for _, v := range []string{plainSerial, longSerial} {
		s.text(identity.Serial, "SER"+v[len(v)-3:], v)
	}
	if err := s.build(); err != nil {
		t.Fatal(err)
	}
	return s
}

func in64(v string) string { return base64.StdEncoding.EncodeToString([]byte(v)) }

// What the report shows of a name hides a secret in it, however it is spelled.
func TestMaskSecrets(t *testing.T) {
	s := secretSweeper(t)
	for _, spelled := range []string{hardPassword, html.EscapeString(hardPassword), in64(hardPassword), in64(weakPassword)} {
		if got := maskWith(s.masks, "Note "+spelled); got != "Note "+hidden {
			t.Errorf("%q is shown as %q", spelled, got)
		}
		if len(s.spans("Note "+spelled)) == 0 {
			t.Errorf("%q is not known to hold what the report must not quote", spelled)
		}
	}
}

func TestSecretsBounds(t *testing.T) {
	long := strings.Repeat("&x", rules.MaxValue)
	s := &sweeper{}
	s.secret(long, false, nil)
	if err := s.build(); err != nil {
		t.Fatal(err)
	}
	if got := s.str("x " + long); got != "x "+redaction(len(long)) {
		t.Errorf("a long secret became %.40q", got)
	}
	s = &sweeper{}
	for i := range 40 {
		s.secret(strings.Repeat("&", rules.MaxValue-8)+strconv.Itoa(i), false, nil)
	}
	if err := s.build(); !errors.Is(err, errTooSecret) {
		t.Errorf("secrets of more than the most: %v, want errTooSecret", err)
	}
}

// What a text holds still is judged as a secret where it is one, though another value has its text too.
func TestNameThatIsASecret(t *testing.T) {
	s := &sweeper{}
	s.text(identity.Name, "host-0a1b2c3d", "Rvmonde")
	s.secret("rvmonde", false, nil)
	if err := s.build(); err != nil {
		t.Fatal(err)
	}
	if got := s.sweep("xRvmonde", false).places; len(got) != 1 || got[0].class != identity.Secret || got[0].at != 1 {
		t.Errorf("it is left as %+v", got)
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

// FuzzCoded holds that what a check by decoding finds lies within the text.
func FuzzCoded(f *testing.F) {
	for _, text := range []string{"", hardPassword, in64("root:" + hardPassword),
		"is swordfish, " + url.QueryEscape(hardPassword),
		in64(html.EscapeString(hardPassword)), `\u0041\x`} {
		f.Add(text)
	}
	s := secretSweeper(f)
	f.Fuzz(func(t *testing.T, text string) {
		for _, l := range s.coded(text) {
			if l.at < 0 || l.text == "" || !strings.HasPrefix(text[min(l.at, len(text)):], l.text) {
				t.Fatalf("%q: a coded secret %q at %d", text, l.text, l.at)
			}
		}
	})
}

// A password that is an ordinary word goes where a name says that it is one, also where no rule reads the document.
func TestConfirmed(t *testing.T) {
	s := &sweeper{}
	s.secret("admin", false, nil)
	s.secret(hardPassword, false, nil)
	if err := s.build(); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		text string
		path []string
		want bool
	}{{"Admin", []string{"Password", ""}, true}, {"Admin", []string{"UserName"}, false}, {"guest", []string{"Password"}, false},
		{hardPassword, []string{"Password"}, false}} {
		if got := s.confirmed(c.text, c.path); got != c.want {
			t.Errorf("%s at %q: %v, want %v", c.text, c.path, got, c.want)
		}
	}
}
