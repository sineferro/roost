// SPDX-License-Identifier: BSD-3-Clause

package e2e_test

import (
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"html"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sineferro/roost/internal/trace"
	"github.com/sineferro/roost/testing/fixtures"
)

// spelledSecrets are passwords with every kind of special character among them.
var spelledSecrets = []string{`Hq7&x/Q"z9'Wm`, `t<K4>v+B 2=n8`, `Gr\5%Lp#0@:e`, "Zo\u00e97~pa\u20acR3s", "PlainWord73kX"}

// wantUnspelled requires no file of out, nor the report, to hold a spelling of secret, and as a control that all files of in
// together hold each of them. A spelling may stand in a string of JSON, which may stand in another.
func wantUnspelled(t *testing.T, secret, in, out, report string) {
	t.Helper()
	all := files(t, out)
	all["the report"] = readFile(t, report)
	holds := func(text, spelled string) bool {
		once := strings.Trim(inJSON(spelled), `"`)
		return strings.Contains(text, spelled) || strings.Contains(text, once) ||
			strings.Contains(text, strings.Trim(inJSON(once), `"`))
	}
	var before []string
	for _, data := range files(t, in) {
		before = append(before, texts(data)...)
	}
	given := strings.Join(before, "\n")
	for _, s := range fixtures.Spellings(secret) {
		if !holds(given, s.Text) {
			t.Fatalf("the input does not hold the secret as %s", s.Name)
		}
		for name, data := range all {
			for _, text := range append(texts(data), string(data)) {
				if holds(text, s.Text) {
					t.Errorf("%s holds the secret as %s", name, s.Name)
				}
			}
		}
	}
}

// inJSON is v as a JSON string.
func inJSON(v string) string {
	b, _ := json.Marshal(v)
	return string(b)
}

// A secret that a rule finds in one body is taken out of all others, however the BMC spells it there, and out of the report.
func TestSpelledSecret(t *testing.T) {
	t.Parallel()
	for i, secret := range spelledSecrets {
		for place, body := range map[string]func(string) served{
			"a description": func(s string) served {
				return jsonAt(sys+"/n", `{"Description":`+inJSON("set to "+s+" today")+`}`)
			},
			"glued to a name": func(s string) served {
				return jsonAt(sys+"/n", `{"Description":`+inJSON("PASS_"+s+"x")+`}`)
			},
			"the message of a log entry": func(s string) served {
				return jsonAt("/redfish/v1/Managers/1/LogServices/Log/Entries/1", `{"@odata.type":"#LogEntry.v1_9_0.LogEntry",`+
					`"Message":`+inJSON("login of root with "+s+" failed")+`,"MessageArgs":[`+inJSON(s)+`]}`)
			},
			"JSON in a string": func(s string) served {
				return jsonAt(sys+"/n", `{"Oem":{"Raw":`+inJSON(`{"note":`+inJSON("it is "+s)+`}`)+`}}`)
			},
			"a page of HTML": func(s string) served {
				return served{sys + "/n", "<html><p title=\"" + s + "\">" + s + "</p></html>",
					[][2]string{{"Content-Type", "text/html"}}}
			},
			"headers": func(s string) served {
				return served{sys + "/n", `{}`, [][2]string{{"Content-Type", "application/json"}, {"X-Echo", "Basic " + s},
					{"Location", "https://root:" + s + "@198.51.100.7/next"}, {"Link", "</a?p=" + s + ">; rel=x"}}}
			},
		} {
			t.Run(fmt.Sprintf("%d in %s", i, place), func(t *testing.T) {
				rs := []served{jsonAt(sys, `{"Password":`+inJSON(secret)+`}`)}
				for n, s := range fixtures.Spellings(secret) {
					r := body(s.Text)
					r.url += fmt.Sprint(n)
					rs = append(rs, r)
				}
				in := small(t, nil, rs...)
				out, r := sanitized(t, in, testKey, "--keep-logs")
				if r.code != 0 && r.code != 1 {
					t.Fatalf("exit %d (%s)", r.code, r.stderr)
				}
				wantUnspelled(t, secret, in, out, defaultReport(out))
			})
		}
	}
}

// What a client sent to log in is taken out of a whole trace, however the answers to it and to other requests spell it.
func TestSpelledSecretInTrace(t *testing.T) {
	t.Parallel()
	for i, secret := range spelledSecrets {
		t.Run(fmt.Sprint(i), func(t *testing.T) {
			lines := []handLine{sent("POST", accountsURL, jsonType,
				`{"UserName":"root","Password":`+inJSON(secret)+`}`, 400, jsonType, `{}`)}
			for _, s := range fixtures.Spellings(secret) {
				l := get("/redfish/v1/Echo", 200, jsonType, `{"Description":`+inJSON("set to "+s.Text)+`,`+
					inJSON("n"+s.Text)+`:1}`)
				lines = append(lines, withHeaders(l, "X-Echo", "is "+s.Text), sent("POST", accountsURL, jsonType,
					`{"Password":`+inJSON(secret)+`}`, 400, "text/html", "<p>"+s.Text+"</p>"))
			}
			in := handTrace(t, handHost, lines, "", nil)
			r, out := sanitizeHand(t, in, testKey)
			if r.code != 0 && r.code != 1 {
				t.Fatalf("exit %d (%s)", r.code, r.stderr)
			}
			wantUnspelled(t, secret, in, out, filepath.Join(filepath.Dir(out), "report.json"))
			if tr := readTraced(t, out); len(tr.Lines) != len(lines) || tr.Header.Format != trace.Format {
				t.Errorf("the trace has %d lines, want %d", len(tr.Lines), len(lines))
			}
		})
	}
}

// In the answer to the request that gave it even a short secret goes, within other letters too, in any case and spelling.
func TestShortSecretSpelledInItsAnswer(t *testing.T) {
	t.Parallel()
	const secret = "aB&1"
	page := "x" + secret + "y xaB&amp;1y xAB&amp;1y xab%261y"
	in := handTrace(t, handHost, []handLine{
		sent("POST", accountsURL, jsonType, `{"UserName":"root","Password":`+inJSON(secret)+`}`, 400, "text/html", page),
	}, "", nil)
	r, out := sanitizeHand(t, in, testKey)
	if r.code != 0 && r.code != 1 {
		t.Fatalf("exit %d (%s)", r.code, r.stderr)
	}
	const want = "x<redacted:4>y x<redacted:8>y x<redacted:8>y x<redacted:6>y"
	found := false
	for _, data := range files(t, out) {
		found = found || strings.Contains(string(data), want)
	}
	if !found {
		t.Errorf("no answer is %q", want)
	}
}

// A secret in the name of a member stays, as the names are never rewritten, and is a finding however it is spelled, which
// does not quote it.
func TestSpelledSecretInName(t *testing.T) {
	t.Parallel()
	const secret = `Hq7&x/Q"z9'Wm`
	for _, s := range fixtures.Spellings(secret) {
		t.Run(s.Name, func(t *testing.T) {
			out, r := sanitized(t, small(t, nil, jsonAt(sys, `{"Password":`+inJSON(secret)+`}`),
				jsonAt(sys+"/n", `{`+inJSON("Note "+s.Text)+`:1}`)), testKey)
			if r.code != 1 {
				t.Errorf("exit %d, want 1, a finding", r.code)
			}
			for _, text := range texts(readFile(t, defaultReport(out))) {
				if strings.Contains(text, s.Text) {
					t.Errorf("the report holds it: %q", text)
				}
			}
		})
	}
}

// The community string of an IPMI dump is taken out of the event log beside it.
func TestSpelledSecretInIPMI(t *testing.T) {
	t.Parallel()
	const secret = `Hq7&x/Q"z9'Wm`
	var log strings.Builder
	for i, s := range fixtures.Spellings(secret) {
		fmt.Fprintf(&log, "%4x | 01/02/2026 | 10:11:12 | Unknown | set %s again | Asserted\n", i+1, s.Text)
	}
	in := ipmiDir(t, map[string]string{"lan-print": "SNMP Community String   : " + secret + "\n", "sel": log.String()})
	out, r := sanitized(t, in, testKey)
	if r.code != 0 && r.code != 1 {
		t.Fatalf("exit %d (%s)", r.code, r.stderr)
	}
	wantUnspelled(t, secret, in, out, defaultReport(out))
}

// A spelling that the sweep does not know stays in the output, and is a finding there, so the run does not pass.
func TestSecretSpelledUnknown(t *testing.T) {
	t.Parallel()
	const secret = `Hq7&x/Q"z9'Wm`
	coded := base64.StdEncoding.EncodeToString([]byte(hex.EncodeToString([]byte(html.EscapeString(secret)))))
	out, r := sanitized(t, small(t, nil, jsonAt(sys, `{"Password":`+inJSON(secret)+`}`),
		jsonAt(sys+"/n", `{"Description":`+inJSON("set to "+coded+" today")+`}`)), testKey)
	report := string(readFile(t, defaultReport(out)))
	if r.code != 1 || !strings.Contains(report, `"matcher": "kept-secret"`) ||
		!strings.Contains(report, `"offset": 7,`) ||
		!strings.Contains(report, `"pointer": "/Description"`) {
		t.Errorf("exit %d, want 1 and a kept-secret finding at the description:\n%s", r.code, report)
	}
}
