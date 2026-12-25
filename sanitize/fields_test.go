// SPDX-License-Identifier: BSD-3-Clause

package sanitize

import (
	"strings"
	"testing"

	"github.com/sineferro/roost/internal/credential"
)

const (
	formType  = "application/x-www-form-urlencoded"
	partsType = "multipart/form-data; boundary=bnd"
)

// The fields of a request's body are told by what stands beside each value, however the client wrote the two, and a
// credential is redacted where it is written, with nothing else moved.
func TestRequestFields(t *testing.T) {
	part := func(head, body string) string { return "--bnd\r\n" + head + "\r\n\r\n" + body + "\r\n" }
	const (
		named = `Content-Disposition: form-data; name="password"`
		mode  = `Content-Disposition: form-data; name="mode"`
	)
	for name, c := range map[string]struct {
		part, typ, body string
		want            string // the body, its credentials redacted
		users           string
	}{
		"a part named password":        {part: "password", body: "tall fence", want: "<redacted:10>"},
		"one of digits, which is JSON": {part: "password", body: "7301", want: "<redacted:4>"},
		"a part named for a user":      {part: "username", body: "rvuser", want: "rvuser", users: "rvuser"},
		"a part named for a file":      {part: "UpdateFile", body: "tall fence", want: "tall fence"},
		"a form": {typ: formType, body: "user=rvuser&password=My+Pass%2BPhrase+77x&mode=on",
			want: "user=rvuser&password=<redacted:18>&mode=on", users: "rvuser"},
		"a form no type tells":  {body: "a=1&pwd=tall%20fence", want: "a=1&pwd=<redacted:10>"},
		"a form's escaped name": {typ: formType, body: "pass%77ord=tall", want: "pass%77ord=<redacted:4>"},
		"a name beside a secret": {typ: formType, body: "name=rvuser&password=x",
			want: "name=rvuser&password=<redacted:1>", users: "rvuser"},
		"a name beside none":     {typ: formType, body: "name=rvunit&mode=x", want: "name=rvunit&mode=x"},
		"JSON in a form's field": {typ: formType, body: "data=%7B%22Password%22%3A%22x%22%7D", want: "data=<redacted:30>"},
		"JSON of none in a field": {typ: formType, body: "data=%7B%22Mode%22%3A%22x%22%7D",
			want: "data=%7B%22Mode%22%3A%22x%22%7D"},
		"parts": {typ: partsType, body: part(named, "tall fence") + part(mode, "on") + "--bnd--\r\n",
			want: part(named, "<redacted:10>") + part(mode, "on") + "--bnd--\r\n"},
		"parts beside one of bytes": {typ: partsType, body: part("X-A: b", "\xff\xfe\x00") + part(named, "tall") + "--bnd--",
			want: part("X-A: b", "\xff\xfe\x00") + part(named, "<redacted:4>") + "--bnd--"},
		"parts with no type": {body: part(named, "tall") + "--bnd--", want: part(named, "<redacted:4>") + "--bnd--"},
		"a part cut short": {typ: partsType, body: "--bnd\r\n" + named + "\r\n\r\ntall fe",
			want: "--bnd\r\n" + named + "\r\n\r\n<redacted:7>"},
		"JSON in a part": {typ: partsType, body: part("X-A: b", `{"Password": "tall"}`),
			want: part("X-A: b", `{"Password": "<redacted:4>"}`)},
		"JSON": {body: `{"Pwd": "tall", "PinKey": 7301, "Mode": "on"}`,
			want: `{"Pwd": "<redacted:4>", "PinKey": "<redacted:4>", "Mode": "on"}`},
		"JSON cut short": {body: `{"Pwd": "tall", "Mo`, want: `{"Pwd": "<redacted:4>", "Mo`},
		"lines": {typ: "text/plain", body: "user: rvuser\npassword = tall fence \nmode = on\n",
			want: "user: rvuser\npassword = <redacted:10> \nmode = on\n", users: "rvuser"},
		"a command": {typ: "text/plain", body: "mount -o user=rvuser,pass=tall //h/s",
			want: "mount -o user=rvuser,pass=<redacted:4> //h/s", users: "rvuser"},
		"a command's option": {typ: "text/plain", body: "login --password 'tall fence' now",
			want: "login --password '<redacted:10>' now"},
		"elements": {typ: "text/xml", body: "<a><x:Password>tall fence</x:Password><b>on</b></a>",
			want: "<a><x:Password><redacted:10></x:Password><b>on</b></a>"},
		"a redaction already": {typ: formType, body: "password=<redacted:9>", want: "password=<redacted:9>"},
	} {
		t.Run(name, func(t *testing.T) {
			fs := newAttrIndex().fields(c.part, c.typ, []byte(c.body), 0)
			if got := string(blanked([]byte(c.body), fs)); got != c.want {
				t.Errorf("the body became %q, want %q", got, c.want)
			}
			var users []string
			for _, f := range fs {
				if f.kind == fieldAccount {
					users = append(users, f.value)
				}
			}
			if got := strings.Join(users, " "); got != c.users {
				t.Errorf("users %q, want %q", got, c.users)
			}
		})
	}
}

// Whatever a body holds, its fields stand in it, and once redacted it holds none that is not.
func FuzzRequestFields(f *testing.F) {
	for _, s := range []string{"a=1&password=x+y%2B",
		"--b\r\nContent-Disposition: form-data; name=\"password\"\r\n\r\nx\r\n--b--",
		`{"Password":"x","a":{"Key":7}}`, "password: x\nuser: y",
		"<Password>x</Password>", "run --password x", "pass=<redacted:3>x",
		`data={"Password":"x"}`, "auth=Basic x"} {
		for _, typ := range []string{"", formType, "multipart/form-data; boundary=b"} {
			f.Add("", typ, []byte(s))
		}
	}
	f.Add("password", "", []byte("x"))
	a := newAttrIndex()
	f.Fuzz(func(t *testing.T, name, typ string, data []byte) {
		fs := a.fields(name, typ, data, 0)
		for _, x := range fs {
			if x.start < 0 || x.end < x.start || x.end > len(data) {
				t.Fatalf("a field at [%d, %d) of %d bytes", x.start, x.end, len(data))
			}
		}
		out := blanked(data, fs)
		if again := blanked(out, a.fields(name, typ, out, 0)); string(again) != string(out) && !credential.Marked(string(again)) {
			t.Fatalf("%q became %q, then %q", data, out, again)
		}
	})
}

// A credential in a text of an answer is told by the name beside it and redacted there; prose about one is left.
func TestToldPairs(t *testing.T) {
	for in, want := range map[string]string{
		"mount -o user=x,pass=tall //h/s":     "mount -o user=x,pass=<redacted:4> //h/s",
		`login --password "tall fence" now`:   `login --password "<redacted:10>" now`,
		`{"BindPw": "tall", "Mode": "on"}`:    `{"BindPw": "<redacted:4>", "Mode": "on"}`,
		"bad password: tall":                  "bad password: <redacted:4>",
		"<Password>tall</Password>":           "<Password><redacted:4></Password>",
		"Authorization: Bearer abc.def":       "Authorization: Bearer <redacted:7>",
		"sent Basic cnY6dGFsbA== twice":       "sent Basic <redacted:12> twice",
		"password: the user must set it":      "password: the user must set it",
		"password: none":                      "password: none",
		"PasswordMode=strict":                 "PasswordMode=strict",
		"Basic instructions are in the guide": "Basic instructions are in the guide",
		"pass=<redacted:4>":                   "pass=<redacted:4>",
	} {
		if got := blankPairs(in); got != want {
			t.Errorf("%q became %q, want %q", in, got, want)
		}
	}
}

// A text redacted once tells no credential more.
func FuzzToldPairs(f *testing.F) {
	for _, s := range []string{"user=x,pass=tall", "--password 'a b' c", "password: tall, x", "Authorization: Basic cnY6dGFsbA==",
		"<Password>tall</Password>", `"pw": "a\"b"`, "token=token=x", "key=<redacted:4>x"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		if once := blankPairs(s); blankPairs(once) != once {
			t.Fatalf("%q became %q, then %q", s, once, blankPairs(once))
		}
	})
}
