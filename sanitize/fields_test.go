// SPDX-License-Identifier: BSD-3-Clause

package sanitize

import (
	"slices"
	"strings"
	"testing"

	"github.com/sineferro/libhootl/redact/credential"
	"github.com/sineferro/libhootl/redact/textpair"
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
			want: "mount -o user=rvuser,pass=<redacted:10>", users: "rvuser"},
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

// A text is searched only where a word of pairWords or userWords stands, so every name that is read must hold one.
func TestNamesHoldTheirWords(t *testing.T) {
	names := slices.Concat(secretEnds, secretLastWords, []string{"password", "passwd", "pwd", "passphrase", "secret", "community",
		"token", "credential", "authorization", "psk", "pass", "authenticationkey", "privkey", "keytab", "accesskeys", "auth"})
	for _, n := range names {
		if credField(n) && !textpair.HasFold(n, pairWords...) {
			t.Errorf("%s is a credential's name and holds no word of one", n)
		}
	}
	for _, n := range []string{"username", "user", "userid", "login", "loginname", "account", "accountname"} {
		if !userName(n) || !textpair.HasFold(n, userWords...) {
			t.Errorf("%s is a user's name and holds no word of one", n)
		}
	}
}

// Whatever a body holds, its fields stand in it, and once redacted it holds none that is not.
func FuzzRequestFields(f *testing.F) {
	for _, s := range []string{"a=1&password=x+y%2B",
		"--b\r\nContent-Disposition: form-data; name=\"password\"\r\n\r\nx\r\n--b--",
		`{"Password":"x","a":{"Key":7}}`, "password: x\nuser: y",
		"<Password>x</Password>", "run --password x", "pass=<redacted:3>x",
		`data={"Password":"x"}`, "auth=Basic x", "!pAss==0 0",
		"pAss:<0A>!00", "!pAss=0 )"} {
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
		out := blankedAs(data, func(data []byte) []field { return a.fields(name, typ, data, 0) })
		if again := blanked(out, a.fields(name, typ, out, 0)); string(again) != string(out) && !credential.Marked(string(again)) {
			t.Fatalf("%q became %q, then %q", data, out, again)
		}
	})
}

// A credential in a text of an answer is told by the name beside it and redacted there; prose about one is left.
func TestToldPairs(t *testing.T) {
	for in, want := range map[string]string{
		"mount -o user=x,pass=tall //h/s":     "mount -o user=x,pass=<redacted:10>",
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
		"Authorization=Bearer <redacted:7>":   "Authorization=Bearer <redacted:7>",
	} {
		if got := blankPairs(in); got != want {
			t.Errorf("%q became %q, want %q", in, got, want)
		}
	}
}

// A password goes whole however a log cuts, escapes or puts it, and whatever signs it holds.
func TestToldPairsWhole(t *testing.T) {
	for in, want := range map[string]string{
		`log: password="tall fence`:                     `log: password="<redacted:10>`,
		`body {"Password":"tall`:                        `body {"Password":"<redacted:4>`,
		`req {\"User\":\"x\",\"Password\":\"tall\"} ok`: `req {\"User\":\"x\",\"Password\":\"<redacted:4>\"} ok`,
		`req {\\\"Password\\\":\\\"tall\\\"} ok`:        `req {\\\"Password\\\":\\\"<redacted:4>\\\"} ok`,
		`body="{\"Password\":\"tall" ok`:                `body="{\"Password\":\"<redacted:4>" ok`,
		`{\"Password\":\"ta\\\"ll\",\"a\":1}`:           `{\"Password\":\"<redacted:8>\",\"a\":1}`,
		`password="ta"ll" ok`:                           `password="<redacted:5>" ok`,
		`password=[tall] ok`:                            `password=[<redacted:4>] ok`,
		`password=(tall) ok`:                            `password=(<redacted:4>) ok`,
		`password=<tall4> ok`:                           `password=<redacted:7> ok`,
		`Password[tallfence7] set`:                      `Password[<redacted:10>] set`,
		`password => tall`:                              `password => <redacted:4>`,
		`password == tall`:                              `password == <redacted:4>`,
		`password:= tall`:                               `password:= <redacted:4>`,
		`password=[tall failed`:                         `password=<redacted:12>`,
		`pwds ["tall","fence"]`:                         `pwds ["tall","fence"]`,

		`{"a": {"Password": 48291133}}`:               `{"a": {"Password": <redacted:8>}}`,
		`password="<redacted:4>`:                      `password="<redacted:4>`,
		`set password=ta&ll failed`:                   `set password=<redacted:12>`,
		`set password=ta,ll|7`:                        `set password=<redacted:7>`,
		`set password=ta;ll'(<\7`:                     `set password=<redacted:10>`,
		`set password=&tall`:                          `set password=<redacted:5>`,
		`set password=7,tall`:                         `set password=<redacted:6>`,
		`set password=tall fence 7, user=x`:           `set password=<redacted:12>, user=x`,
		`user=a,password=b,mode=c`:                    `user=a,password=<redacted:1>,mode=c`,
		`a?password=b&$top=7`:                         `a?password=<redacted:1>&$top=7`,
		"password=tall fence\nfan 3 went":             "password=<redacted:10>\nfan 3 went",
		`password=tall fence token=abc77 went`:        `password=<redacted:10> token=<redacted:5> went`,
		`run --password=tall --user x`:                `run --password=<redacted:4> --user x`,
		`run --password ta&ll now`:                    `run --password <redacted:5> now`,
		`run --password tall, then`:                   `run --password <redacted:4>, then`,
		`password: 'tall' in use`:                     `password: '<redacted:4>' in use`,
		`<note>password=tall</note>`:                  `<note>password=<redacted:11>`,
		`password=<redacted:4>&ll7 went`:              `password=<redacted:21>`,
		`password=<redacted:4> went`:                  `password=<redacted:4> went`,
		`password=tall sent Basic cnY6dGFsbA== twice`: `password=<redacted:34>`,
	} {
		if got := blankPairs(in); got != want {
			t.Errorf("%q became %q, want %q", in, got, want)
		}
	}
}

// In a list of three entries or more, each a name, a colon and a value, a password ends with its entry. Any other text does not
// say that, and what follows a password there may be of it.
func TestToldPairsListed(t *testing.T) {
	for in, want := range map[string]string{
		"AdminPassword:rv-Tall7,BootMode:Uefi,Turbo:On": "AdminPassword:<redacted:8>,BootMode:Uefi,Turbo:On",
		"BootMode:Uefi,Turbo:,AdminPassword:tall\n":     "BootMode:Uefi,Turbo:,AdminPassword:<redacted:4>\n",
		"APassword:ta11,BPassword:ta22,CPassword:ta33,DPassword:ta44,EPassword:ta55,Turbo:On": "APassword:<redacted:4>," +
			"BPassword:<redacted:4>,CPassword:<redacted:4>,DPassword:<redacted:4>,EPassword:<redacted:4>,Turbo:On",
		"AdminPassword:<redacted:8>,BootMode:Uefi,UserPassword:tall": "AdminPassword:<redacted:8>,BootMode:Uefi," +
			"UserPassword:<redacted:4>",

		"AdminPassword:ta,ll,BootMode:Uefi,Turbo:On":     "AdminPassword:<redacted:28>",
		"AdminPassword:ta,l:l,BootMode:Uefi,Turbo:On":    "AdminPassword:<redacted:29>",
		"BootMode:Uefi,Turbo:On,AdminPassword:ta,ll":     "BootMode:Uefi,Turbo:On,AdminPassword:<redacted:5>",
		"AdminPassword:ta,Turbo:On":                      "AdminPassword:<redacted:11>",
		"AdminPassword:ta4 ll,BootMode:Uefi,Turbo:On":    "AdminPassword:<redacted:29>",
		"set AdminPassword:ta,BootMode:Uefi,Turbo:On":    "set AdminPassword:<redacted:25>",
		"AdminPassword:\"ta,BootMode:Uefi\",Turbo:On":    "AdminPassword:\"<redacted:16>\",Turbo:On",
		"AdminPassword=ta,BootMode:Uefi,Turbo:On,Fan:On": "AdminPassword=<redacted:32>",
	} {
		if got := blankPairs(in); got != want {
			t.Errorf("%q became %q, want %q", in, got, want)
		}
	}
}

// A password's name may have words after it, or stand in an element's attribute; some commands tell of one by an option.
func TestToldPairsNames(t *testing.T) {
	for in, want := range map[string]string{
		"SNMP community string: tall":                         "SNMP community string: <redacted:4>",
		"community name = tall":                               "community name = <redacted:4>",
		"Password is: tall":                                   "Password is: <redacted:4>",
		"password (new): tall":                                "password (new): <redacted:4>",
		"password for user rv: tall":                          "password for user rv: <redacted:4>",
		`<Attribute Name="Users.2#Password">tall</Attribute>`: `<Attribute Name="Users.2#Password"><redacted:4></Attribute>`,
		`<Param name="password" value="tall"/>`:               `<Param name="password" value="<redacted:4>"/>`,
		`<password><![CDATA[tall]]></password>`:               `<password><![CDATA[<redacted:4>]]></password>`,
		"log: <Password>tall":                                 "log: <Password><redacted:4>",
		"ipmitool -H h -p 623 -U rv -P tall chassis":          "ipmitool -H h -p 623 -U rv -P <redacted:4> chassis",
		"curl -k -u rv:tall https://h/":                       "curl -k -u rv:<redacted:4> https://h/",
		"curl --user rv:tall https://h/":                      "curl --user rv:<redacted:4> https://h/",
		"curl --proxy-user=rv:tall https://h/":                "curl --proxy-user=rv:<redacted:4> https://h/",
		"sshpass -p tall ssh h":                               "sshpass -p <redacted:4> ssh h",
		"sshpass -p password=ta,ll ssh h":                     "sshpass -p <redacted:20>",
		"token of password: tall":                             "token of password: <redacted:4>",
	} {
		if got := blankPairs(in); got != want {
			t.Errorf("%q became %q, want %q", in, got, want)
		}
	}
}

// A text redacted once tells no credential more.
func FuzzToldPairs(f *testing.F) {
	for _, s := range []string{"user=x,pass=tall", "--password 'a b' c", "password: tall, x", "Authorization: Basic cnY6dGFsbA==",
		"<Password>tall</Password>", `"pw": "a\"b"`, "token=token=x", "token=token A", "key=<redacted:4>x",
		`pw:pw:" 0"`, "keY=<keY==0000", "AdminPw:tall,Mode:x,Turbo:On", "AdminPw:<redacted:4>,UserPw:tall,Turbo:"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		if once := blankPairs(s); blankPairs(once) != once {
			t.Fatalf("%q became %q, then %q", s, once, blankPairs(once))
		}
	})
}
