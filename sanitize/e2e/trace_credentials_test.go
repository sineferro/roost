// SPDX-License-Identifier: BSD-3-Clause

package e2e_test

import (
	"encoding/base64"
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/sineferro/roost/internal/trace"
	"github.com/sineferro/roost/sanitize"
)

const (
	formType  = "application/x-www-form-urlencoded"
	partsType = "multipart/form-data; boundary=bnd"
	uploadURL = "/redfish/v1/UpdateService/upload"
)

// partOf is a part of a multipart body of partsType, less the boundary that ends the last one.
func partOf(name, body string) string {
	return "--bnd\r\nContent-Disposition: form-data; name=\"" + name + "\"\r\n\r\n" + body + "\r\n"
}

// partedTrace is a trace of one upload whose one part, named name, the proxy kept as a sidecar of its own, and of after.
func partedTrace(t *testing.T, name string, body []byte, after ...handLine) string {
	t.Helper()
	first := handLine{line: trace.Line{Method: "POST", RawPath: uploadURL, Path: uploadURL}, req: body, reqType: partsType}
	dir := handTrace(t, handHost, append([]handLine{first}, after...), "", nil)
	if err := os.Rename(filepath.Join(dir, "bodies/1.req"), filepath.Join(dir, "bodies/1.req.1")); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, trace.File)
	head, rest, _ := strings.Cut(string(readFile(t, p)), "\n")
	line, rest, _ := strings.Cut(rest, "\n")
	var l trace.Line
	if err := json.Unmarshal([]byte(line), &l); err != nil {
		t.Fatal(err)
	}
	b := l.ReqBody
	b.Parts = []trace.Part{{Headers: fields("Content-Disposition", `form-data; name="`+name+`"`), Len: b.Len, SHA256: b.SHA256,
		File: "bodies/1.req.1"}}
	b.File, b.Stored, b.Reason, b.Len = "", 0, trace.ReasonUpload, b.Len+100
	l.ReqBytes = b.Len
	data, err := json.Marshal(l)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(head+"\n"+string(data)+"\n"+rest), 0o600); err != nil {
		t.Fatal(err)
	}
	return dir
}

// generic are the notices that tell how a body was read, which an operator waives without a look at any value.
var generic = []string{"not-json", "encoded"}

// cleanTrace sanitizes the trace at dir, its generic notices waived, requires the output to be called clean, by verify
// too, and returns it.
func cleanTrace(t *testing.T, dir string) string {
	t.Helper()
	r, out := sanitizeHand(t, dir, testKey)
	var extra []string
	if r.code == 1 {
		var ws []waiverLine
		for _, f := range reportAt(t, out).Findings {
			if f.Kind != "notice" || !slices.Contains(generic, f.Matcher) {
				t.Errorf("a finding: %+v", f)
			}
			ws = append(ws, waiverFor(f, "how the body is written"))
		}
		extra = []string{"--waivers", writeTemp(t, "waivers", waivers(ws...))}
		r, out = sanitizeHand(t, dir, testKey, extra...)
	}
	if r.code != 0 {
		t.Fatalf("exit %d (%q), want 0", r.code, r.stderr)
	}
	list := ""
	if extra != nil {
		list = extra[1]
	}
	ts, err := sanitize.ScanTrace(t.Context(), out, "", list, func(trace.Line) bool { return false })
	if err != nil {
		t.Fatal(err)
	}
	defer ts.Close()
	if ts.Header.Sanitized == nil || len(ts.Findings) > 0 {
		t.Errorf("stamped %v, verify finds %+v; want a stamp and nothing", ts.Header.Sanitized != nil, ts.Findings)
	}
	return out
}

// written are the forms a value is met in: as it is, in JSON, in a URL, in a form and in base64.
func written(v string) []string {
	quoted, _ := json.Marshal(v)
	return []string{v, string(quoted[1 : len(quoted)-1]), url.PathEscape(v), url.QueryEscape(v),
		base64.StdEncoding.EncodeToString([]byte(v))}
}

// goneFrom requires no file of a clean output, nor its report, to hold v in any form, case aside.
func goneFrom(t *testing.T, out, v string) {
	t.Helper()
	all := files(t, out)
	all["report"] = readFile(t, filepath.Join(filepath.Dir(out), "report.json"))
	for name, data := range all {
		if plain, err := gunzipped(data); err == nil {
			data = plain
		}
		for _, s := range texts(data) {
			for _, w := range written(v) {
				if holdsFold(s, w) {
					t.Errorf("%s holds the value", name)
				}
			}
		}
	}
}

// requestPlaces are the places a client puts a login's user name and password in, each a request's type and its body.
var requestPlaces = map[string]func(user, pw string) (typ, body string){
	"JSON": func(user, pw string) (string, string) {
		data, _ := json.Marshal(map[string]string{"UserName": user, "Password": pw})
		return jsonType, string(data)
	},
	"a form": func(user, pw string) (string, string) {
		return formType, "username=" + url.QueryEscape(user) + "&password=" + url.QueryEscape(pw)
	},
	"a form no type tells": func(user, pw string) (string, string) {
		return "", "username=" + url.QueryEscape(user) + "&password=" + url.QueryEscape(pw)
	},
	"parts": func(user, pw string) (string, string) {
		return partsType, partOf("username", user) + partOf("password", pw) + partOf("file", "\xff\x00") + "--bnd--\r\n"
	},
	"parts cut short": func(user, pw string) (string, string) {
		return partsType, partOf("username", user) + strings.TrimSuffix(partOf("password", pw), "\r\n")
	},
	"JSON in a part": func(user, pw string) (string, string) {
		data, _ := json.Marshal(map[string]string{"UserName": user, "Password": pw})
		return partsType, partOf("UpdateParameters", string(data)) + "--bnd--\r\n"
	},
	"lines": func(user, pw string) (string, string) {
		return textType, "username: " + user + "\npassword: " + pw + "\n"
	},
	"elements": func(user, pw string) (string, string) {
		return "text/xml", "<Login><UserName>" + user + "</UserName><Password>" + pw + "</Password></Login>"
	},
}

// credentialValues are passwords of every strength that no text holds by chance.
var credentialValues = map[string]string{"strong": "rvPlanted40Zq", "strong, spaced": "Rv Planted+Phrase 77x",
	"letters": "quietharborlane", "short": "q7!pz", "digits": "73019428", "weak, spaced": "tall brown+fence"}

// answerPlaces are the places a BMC echoes a password in, each an answer to another request than the login's.
var answerPlaces = map[string]func(pw string) handLine{
	"a whole string": func(pw string) handLine { return get(sys, 200, jsonType, member("Name", pw)) },
	"prose":          func(pw string) handLine { return get(sys, 200, jsonType, member("Message", "tried "+pw+" twice")) },
	"a command": func(pw string) handLine {
		return get(sys, 200, jsonType, member("Command", "mount -o user=rvclerk31,pass="+pw+" //h/s"))
	},
	"a URL's login": func(pw string) handLine {
		return get(sys, 200, jsonType, member("Image", "smb://rvclerk31:"+url.PathEscape(pw)+"@files.example/x"))
	},
	"a URL's query": func(pw string) handLine {
		return get(sys, 200, jsonType, member("Image", "https://files.example/x?pw="+url.QueryEscape(pw)))
	},
	"a form's text": func(pw string) handLine {
		return get(sys, 200, jsonType, member("Sent", "a=1&code="+url.QueryEscape(pw)))
	},
	"JSON in a string": func(pw string) handLine {
		return get(sys, 200, jsonType, member("Message", member("Got", "tried "+pw+" twice")))
	},
	"an error page": func(pw string) handLine { return get(sys, 404, textType, "no login with "+pw+" here\n") },
	"a log's line":  func(pw string) handLine { return get(sys, 200, textType, "1 login failed pass="+pw+"\n") },
	"an event": func(pw string) handLine {
		return get(sys, 200, "text/event-stream", "id: 1\ndata: "+member("Message", "tried "+pw)+"\n\n")
	},
	"a body cut short": func(pw string) handLine {
		return get(sys, 200, jsonType, strings.TrimSuffix(member("Message", "tried "+pw), "\"}"))
	},
	"a header":   func(pw string) handLine { return withHeaders(get(sys, 200, jsonType, `{}`), "X-Note", "tried "+pw) },
	"its base64": func(pw string) handLine { return get(sys, 200, jsonType, member("Blob", basic("rvclerk31", pw))) },
}

// member is an object of one string member.
func member(name, v string) string {
	data, _ := json.Marshal(map[string]string{name: v})
	return string(data)
}

// A login's password, wherever its request puts it and in whatever form, is gone from an output called clean, with the
// echo of it in a later answer.
func TestTraceRequestCredentials(t *testing.T) {
	t.Parallel()
	const user = "rvclerk31"
	for what, pw := range credentialValues {
		for place, write := range requestPlaces {
			t.Run(place+", "+what, func(t *testing.T) {
				t.Parallel()
				typ, body := write(user, pw)
				echo, _ := json.Marshal(map[string]string{"Command": "login " + pw + " again", "Name": pw})
				out := cleanTrace(t, handTrace(t, handHost, []handLine{
					sent("POST", "/redfish/v1/Oem/Login", typ, body, 200, jsonType, `{}`),
					get(sys, 200, jsonType, string(echo))}, "", nil))
				goneFrom(t, out, pw)
				goneFrom(t, out, user)
			})
		}
		t.Run("a part kept alone, "+what, func(t *testing.T) {
			t.Parallel()
			goneFrom(t, cleanTrace(t, partedTrace(t, "password", []byte(pw))), pw)
		})
	}
	t.Run("a user name in a part kept alone", func(t *testing.T) {
		t.Parallel()
		goneFrom(t, cleanTrace(t, partedTrace(t, "username", []byte(user))), user)
	})
	t.Run("a part of no credential's name is left", func(t *testing.T) {
		t.Parallel()
		out := cleanTrace(t, partedTrace(t, "comment", []byte("a plain remark")))
		if got := string(readFile(t, filepath.Join(out, "bodies/1.req.1"))); got != "a plain remark" {
			t.Errorf("the part became %q", got)
		}
	})
}

// A password that a login's request shows is gone from an output called clean, wherever a later answer echoes it, in a
// credential header as well, and so are one that a header alone shows and one that only its label tells.
func TestTraceEchoedCredentials(t *testing.T) {
	t.Parallel()
	const user = "rvclerk31"
	ways := map[string]func(pw string) handLine{
		"in a body": func(pw string) handLine {
			typ, body := requestPlaces["JSON"](user, pw)
			return sent("POST", sessionsURL, typ, body, 401, jsonType, `{}`)
		},
		"in Basic": func(pw string) handLine { return get(sys, 200, jsonType, `{}`, "Authorization", basic(user, pw)) },
		"in a header": func(pw string) handLine {
			return get(sys, 200, jsonType, `{}`, "X-Auth-Token", pw)
		},
	}
	for what, pw := range credentialValues {
		for way, login := range ways {
			for place, echo := range answerPlaces {
				t.Run(what+" "+way+", "+place, func(t *testing.T) {
					t.Parallel()
					out := cleanTrace(t, handTrace(t, handHost, []handLine{login(pw), echo(pw)}, "", nil))
					goneFrom(t, out, pw)
					goneFrom(t, out, strings.TrimPrefix(basic(user, pw), "Basic "))
				})
			}
		}
	}
	for _, place := range []string{"a command", "a log's line", "a URL's login", "a URL's query"} {
		t.Run("told by its label alone, "+place, func(t *testing.T) {
			t.Parallel()
			const pw = "quietharborlane"
			goneFrom(t, cleanTrace(t, handTrace(t, handHost, []handLine{answerPlaces[place](pw)}, "", nil)), pw)
		})
	}
}

// The scan of a trace finds a credential by the place it stands in, whatever it looks like, so a trace that no sanitizer
// read is not called clean; a redaction there, and a challenge, are none.
func TestTraceCredentialPlaces(t *testing.T) {
	t.Parallel()
	const user, pw, head = "rvclerk31", "tallfence", "trace.jsonl"
	noted := func(name, value string) handLine { return get(sys, 200, jsonType, member(name, value)) }
	for name, c := range map[string]struct {
		line          func(pw string) handLine
		file, pointer string
	}{
		"a Basic header": {func(pw string) handLine {
			if !strings.HasPrefix(pw, "<") {
				pw = basic(user, pw)
			}
			return get(sys, 200, jsonType, `{}`, "Accept", "*/*", "Authorization", pw)
		}, head, "/2/reqHeaderList/1/1"},
		"a token in an answer": {func(pw string) handLine {
			return withHeaders(get(sys, 200, jsonType, `{}`), "X-Auth-Token", pw)
		}, head, "/2/respHeaderList/1/1"},
		"a query": {func(pw string) handLine {
			return get(sys+"?password="+pw, 200, jsonType, `{}`)
		}, head, "/2/rawPath"},
		"a member a rule names": {func(pw string) handLine { return noted("Password", pw) }, "bodies/1.resp", "/Password"},
		"a label in prose": {func(pw string) handLine {
			return noted("Message", "failed with pass="+pw)
		}, "bodies/1.resp", "/Message"},
		"a URL's login": {func(pw string) handLine {
			return noted("Image", "smb://rvclerk31:"+pw+"@192.0.2.9/x")
		}, "bodies/1.resp", "/Image"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			places := func(pw string) []string {
				return credentialPlaces(t, handTrace(t, handHost, []handLine{c.line(pw)}, "", nil))
			}
			if got := places(pw); !slices.Contains(got, c.file+" "+c.pointer) {
				t.Errorf("credentials at %q, want one at %s %s", got, c.file, c.pointer)
			}
			if got := places("<redacted:9>"); len(got) > 0 {
				t.Errorf("a redaction is found at %q", got)
			}
		})
	}
	for place, write := range requestPlaces {
		t.Run("a request's "+place, func(t *testing.T) {
			t.Parallel()
			typ, body := write(user, pw)
			login := sent("POST", "/redfish/v1/Oem/Login", typ, body, 200, jsonType, `{}`)
			got := credentialPlaces(t, handTrace(t, handHost, []handLine{login}, "", nil))
			if !slices.ContainsFunc(got, func(s string) bool { return strings.HasPrefix(s, "bodies/1.req") }) {
				t.Errorf("credentials at %q, want one in the request", got)
			}
		})
	}
	t.Run("a part kept alone", func(t *testing.T) {
		t.Parallel()
		if got := credentialPlaces(t, partedTrace(t, "password", []byte(pw))); !slices.Contains(got, "bodies/1.req.1 ") {
			t.Errorf("credentials at %q, want the part", got)
		}
	})
	t.Run("a challenge is none", func(t *testing.T) {
		t.Parallel()
		line := withHeaders(get(sys, 401, jsonType, `{}`), "WWW-Authenticate", `Basic realm="BMC"`)
		if got := credentialPlaces(t, handTrace(t, handHost, []handLine{line}, "", nil)); len(got) > 0 {
			t.Errorf("credentials at %q", got)
		}
	})
}

// credentialPlaces are the files and pointers at which verify's scan of the trace at dir finds a credential.
func credentialPlaces(t *testing.T, dir string) []string {
	t.Helper()
	ts, err := sanitize.ScanTrace(t.Context(), dir, "", "", func(trace.Line) bool { return false })
	if err != nil {
		t.Fatal(err)
	}
	defer ts.Close()
	var out []string
	for _, f := range ts.Findings {
		if f.Matcher == "credential" {
			out = append(out, f.File+" "+f.Pointer)
		}
	}
	return out
}
