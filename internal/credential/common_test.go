// SPDX-License-Identifier: BSD-3-Clause

package credential

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"testing"
	"testing/iotest"
)

func TestIsCommon(t *testing.T) {
	for secret, want := range map[string]bool{"admin": true, "0penBmc": true, "p@ss/w1": true, "Administrator": true,
		"123456789012345": true, "fake-pass": false, "admin123": false, "": false, "correcthorsebattery": false,
		"1234567890123456": false} {
		if got := IsCommon(secret); got != want {
			t.Errorf("IsCommon(%q) = %v", secret, got)
		}
	}
}

// commonCases are texts, each with what it becomes where admin and 123456 are secrets.
var commonCases = []struct{ name, in, want string }{
	// where a BMC echoes a password
	{"a member's value", `{"Password":"admin","UserName":"root"}`, `{"Password":"<redacted:5>","UserName":"root"}`},
	{"an event destination", `{"Destination":"https://root:admin@192.0.2.1/events?key=123456"}`,
		`{"Destination":"https://root:<redacted:5>@192.0.2.1/events?key=<redacted:6>"}`},
	{"a dump in a string", `{"Dump":"user=root\npass=admin\nadmin\u003cadmin\u003e C:\\nadmin"}`,
		`{"Dump":"user=root\npass=<redacted:5>\n<redacted:5>\u003c<redacted:5>\u003e C:\\n<redacted:5>"}`},
	{"JSON in a string", `{"Log":"{\"Password\":\"admin\",\"Pin\":\"123456\"}"}`,
		`{"Log":"{\"Password\":\"<redacted:5>\",\"Pin\":\"<redacted:6>\"}"}`},
	{"its base64, whole", `{"Authorization":"Basic YWRtaW4="}`, `{"Authorization":"Basic <redacted:8>"}`},
	{"percent-encoded text", `{"Q":"a%3Dadmin%26b"}`, `{"Q":"a%3D<redacted:5>%26b"}`},
	{"every character escaped", `{"P":"\u0061\u0064\u006d\u0069\u006e"}`, `{"P":"<redacted:30>"}`},
	{"a user and a password with a slash between", `{"M":"log in as root/admin"}`, `{"M":"log in as root/<redacted:5>"}`},
	{"plain text", "password: 123456\nport 22, user admin.", "password: <redacted:6>\nport 22, user <redacted:5>."},
	{"a log that starts as JSON does", "[ERROR] password: 123456", "[ERROR] password: <redacted:6>"},
	{"a word that starts as one of JSON's", "[admin] 123456", "[<redacted:5>] <redacted:6>"},
	{"text after JSON", "{\"a\":123456}\npin 123456", "{\"a\":123456}\npin <redacted:6>"},
	{"a string a line breaks", "{\"a\":\"x\n\"admin\":123456", "{\"a\":\"x\n\"<redacted:5>\":<redacted:6>"},
	{"quotation marks past ASCII", "\u201cadmin\u201d", "\u201c<redacted:5>\u201d"},
	// where the same text is something else
	{"a number", `{"A":123456,"B":[123456, -123456.5]}`, `{"A":123456,"B":[123456, -123456.5]}`},
	{"a member's name", `{"admin":{"123456":[{"admin":1}]},"a":["admin"]}`,
		`{"admin":{"123456":[{"admin":1}]},"a":["<redacted:5>"]}`},
	{"a link", `{"@odata.id":"/redfish/v1/Roles/admin","U":"\/v1\/admin\/x","V":"https://bmc/admin"}`,
		`{"@odata.id":"/redfish/v1/Roles/admin","U":"\/v1\/admin\/x","V":"https://bmc/admin"}`},
	{"who and what a resource is", `{"Id":"admin","Name":"admin","UserName":"admin","RoleId" : "admin","Role":"admin"}`,
		`{"Id":"admin","Name":"admin","UserName":"admin","RoleId" : "admin","Role":"<redacted:5>"}`},
	{"more than a name in a name's place", `{"Name":"admin 123456"}`, `{"Name":"<redacted:5> <redacted:6>"}`},
	{"part of a word", `{"S":"SN1234567 X123456 Administrator admin-role sysadmin"}`,
		`{"S":"SN1234567 X123456 Administrator admin-role sysadmin"}`},
	{"part of an escape", `{"S":"\u03cadmin","T":"\nadmin"}`, `{"S":"\u03cadmin","T":"\n<redacted:5>"}`},
	{"a redaction", `{"S":"<redacted:123456>","T":<redacted:16>,"admin":1}`,
		`{"S":"<redacted:123456>","T":<redacted:16>,"admin":1}`},
}

// common holds the secrets of commonCases.
func common() *Common {
	var c Common
	c.Add("admin")
	c.Add("123456")
	return &c
}

func TestCommon(t *testing.T) {
	for _, c := range commonCases {
		t.Run(c.name, func(t *testing.T) {
			if got := common().String(c.in); got != c.want {
				t.Fatalf("String(%s)\n = %s\nwant %s", c.in, got, c.want)
			}
			// Behind more than one read ahead of blanks, however much each read gives.
			pad := strings.Repeat(" ", 200)
			for step := range 150 {
				got, err := io.ReadAll(common().Reader(&chunked{b: []byte(pad + c.in), step: step + 1}))
				if err != nil || string(got) != pad+c.want {
					t.Fatalf("read %d bytes at a time: %s (%v)", step+1, got, err)
				}
			}
		})
	}
	t.Run("a zero one holds none", func(t *testing.T) {
		if got := new(Common).String("admin"); got != "admin" {
			t.Errorf("String = %q", got)
		}
	})
	t.Run("a user and a password together, in base64", func(t *testing.T) {
		var c Common
		c.Add("admin:123456")
		in := `{"H":"Basic ` + base64.StdEncoding.EncodeToString([]byte("admin:123456")) + `"}`
		if got := c.String(in); got != `{"H":"Basic <redacted:16>"}` {
			t.Errorf("String = %s", got)
		}
	})
	t.Run("nested past the bound it is text", func(t *testing.T) {
		in := strings.Repeat("[", maxNest) + "123456"
		if got := common().String(in); got != in {
			t.Error("a number at the bound was replaced")
		}
		if got := common().String("[" + in); !strings.HasSuffix(got, "["+Redaction(6)) {
			t.Error("a number past the bound was kept")
		}
	})
	t.Run("an unclean end", func(t *testing.T) {
		fault := errors.New("cut")
		for in, want := range map[string]string{`{"P":"adm`: `{"P":"<redacted:3>`, `{"P":"xadm`: `{"P":"xadm`,
			`{"N":123`: `{"N":123`, `{"P":"admin`: `{"P":"<redacted:5>`} {
			got, err := io.ReadAll(common().Reader(io.MultiReader(strings.NewReader(in), iotest.ErrReader(fault))))
			if string(got) != want || err != fault {
				t.Errorf("read %s: %s (%v), want %s and the fault", in, got, err, want)
			}
		}
	})
}

// What a secret of signs may equal of the JSON around the strings is no secret, and what of a text is one still.
func TestCommonStructure(t *testing.T) {
	for _, c := range []struct{ name, secret, in, want string }{
		{"brackets that close more than is open", "}}", "{}}", "{<redacted:2>"},
		{"a number and a bracket", "0}", `{"a":0}`, `{"a":0}`},
		{"a word of JSON's", "true", `{"a":true,"b":"true"}`, `{"a":true,"b":"<redacted:4>"}`},
		{"what separates members", `","`, `["a","b"]`, `["a","b"]`},
		{"the end of a string and what follows", `a"}`, `{"b":"a"}`, `{"b":"a"}`},
		{"the first half of an escape", `a\`, `{"b":"a\"c"}`, `{"b":"a\"c"}`},
		{"the same text escaped", `a"}`, `{"b":"a\"}"}`, `{"b":"<redacted:4>"}`},
		{"brackets in a string", "}]", `{"b":"x }]"}`, `{"b":"x <redacted:2>"}`},
		{"brackets of a text", "}]", "x }]", "x <redacted:2>"},
		{"what starts as JSON and ends as text", "0]pw", "[0]pw 0]pw", "[<redacted:4> <redacted:4>"},
	} {
		t.Run(c.name, func(t *testing.T) {
			var s Common
			s.Add(c.secret)
			if got := s.String(c.in); got != c.want {
				t.Errorf("String(%s) = %s, want %s", c.in, got, c.want)
			}
		})
	}
}

// FuzzCommon holds that a JSON object or array stays JSON and that a body is replaced the same however it is read,
// whatever the secret; and that a second pass changes nothing, where the secrets are words.
func FuzzCommon(f *testing.F) {
	for _, c := range commonCases {
		f.Add("", c.in, 7)
	}
	for _, c := range [][2]string{{"}}", "{}}"}, {"0}", `{"a":0}`}, {`a\`, `{"b":"a\"c"}`}, {`a"}`, `{"b":"a"}`},
		{"t", "[t"}, {"[t", "[true]"}, {"]]", "[[[]]]"}} {
		f.Add(c[0], c[1], 1)
	}
	f.Fuzz(func(t *testing.T, secret, in string, step int) {
		c := common()
		if secret != "" {
			c.Add(secret)
		}
		out := c.String(in)
		object := strings.IndexAny(strings.TrimLeft(in, " \t\r\n"), "{[") == 0 // a number alone may be a text's
		if object && json.Valid([]byte(in)) && !json.Valid([]byte(out)) {
			t.Fatalf("%q became %q, which is no JSON", in, out)
		}
		if again := c.String(out); secret == "" && again != out {
			t.Fatalf("%q became %q, and then %q", in, out, again)
		}
		got, err := io.ReadAll(c.Reader(&chunked{b: []byte(in), step: 1 + max(0, step)%200}))
		if err != nil || string(got) != out {
			t.Fatalf("%q read in steps: %q (%v), want %q", in, got, err, out)
		}
	})
}
