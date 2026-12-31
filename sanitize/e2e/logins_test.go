// SPDX-License-Identifier: BSD-3-Clause

package e2e_test

import (
	"encoding/base64"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/sineferro/roost/sanitize"
	"github.com/sineferro/roost/testing/testkit"
)

// loginTexts are texts with the login of a URL whose password begins with rvtall, and what is left of each: a form in which HOST
// is an invented one.
var loginTexts = map[string][2]string{
	"a domain":           {`smb://RVLAB\rvops:rvtall-1x@rvfile.example/a.iso`, `smb://<redacted:11>:<redacted:9>@HOST/a.iso`},
	"a domain, and more": {`smb://RVLAB\rvops:rvtall/#1x@rvfile.example/a.iso`, `smb://<redacted:11>:<redacted:10>@HOST/a.iso`},
	"a quote":            {`https://rvops:rvtall"1x@rvfile.example/a.iso`, `https://<redacted:5>:<redacted:9>@HOST/a.iso`},
	"a backslash":        {`https://rvops:rvtall\1x@rvfile.example/a.iso`, `https://<redacted:5>:<redacted:9>@HOST/a.iso`},
	"a slash first":      {`https://rvops:/rvtall1x@rvfile.example/a.iso`, `https://<redacted:5>:<redacted:9>@HOST/a.iso`},
	"in a log": {`mount smb://RVLAB\rvops:rvtall'1x@rvfile.example, retry`,
		`mount smb://<redacted:11>:<redacted:9>@HOST, retry`},
	"escaped slashes": {`sent "smb:\/\/rvops:rvtall-1x@rvfile.example\/a"`,
		`sent "smb:\/\/<redacted:5>:<redacted:9>@HOST\/a"`},
	"a scheme with a digit": {`ALL_PROXY=socks5://rvops:rvtall-1x@rvfile.example`,
		`ALL_PROXY=socks5://<redacted:5>:<redacted:9>@HOST`},
	// What may be a login goes too, and is told of.
	"a domain and a slash": {`smb://RVLAB/rvops:rvtall-1x@rvfile.example/a.iso`, `smb://<redacted:21>@HOST/a.iso`},
	"a blank":              {`smb://rvops:rvtall -1x@rvfile.example/a.iso`, `smb://<redacted:16>@HOST/a.iso`},
	"digits first":         {`smb://rvops:4471/rvtall1x@rvfile.example/a.iso`, `smb://<redacted:19>@HOST/a.iso`},
	"cut off":              {`mount smb://rvops:rvtall`, `mount smb://<redacted:12>`},
	"cut off, and a word":  {`mount smb://rvops:rvtall failed`, `mount smb://<redacted:12> failed`},
	"escaped as a whole": {`GET smb%3A%2F%2Frvops%3Arvtall-1x%40rvfile.example%2Fa`,
		`GET smb%3A%2F%2F<redacted:17>%40HOST%2Fa`},
	"no scheme":          {`scp rvops:rvtall-1x@rvfile.example:/a.iso`, `scp <redacted:15>@HOST:/a.iso`},
	"no scheme, a path":  {`curl -k rvops:rvtall-1x@rvfile.example/a.iso`, `curl -k <redacted:15>@HOST/a.iso`},
	"no scheme, no path": {`rvops:rvtall-1x@rvfile`, `<redacted:22>`},
	"two lines":          {"mount smb://rvops:rvta\nrvtall-1x@rvfile.example/a.iso", `mount smb://<redacted:20>@HOST/a.iso`},
	"two lines, cut off": {"mount smb://rvops:rvta\nrvtall-1x failed", `mount smb://<redacted:20> failed`},
}

// unclearTexts are those of which nobody can say that they are a login.
var unclearTexts = map[string]bool{"a domain and a slash": true, "a blank": true, "digits first": true, "cut off": true,
	"cut off, and a word": true, "escaped as a whole": true, "no scheme": true, "no scheme, a path": true,
	"no scheme, no path": true, "two lines": true, "two lines, cut off": true}

// The login of a URL goes whole wherever it stands. One that is not plain is a finding as well.
func TestLoginsOfURLs(t *testing.T) {
	t.Parallel()
	places := map[string]struct {
		serve func(text string) served
		read  func(t *testing.T, out string) string
		at    string // the finding's pointer
	}{
		"a member": {func(v string) served { return jsonAt(sys, classify("Rv", v)) },
			func(t *testing.T, out string) string { return stringAt(t, decoded(t, bodyFor(t, out, sys)), "/Rv") }, "/<match>"},
		"an image": {func(v string) served {
			return jsonAt(sys, classify("@odata.type", "#VirtualMedia.v1_6_0.VirtualMedia", "Image", v))
		}, func(t *testing.T, out string) string { return stringAt(t, decoded(t, bodyFor(t, out, sys)), "/Image") }, "/Image"},
		"a text": {func(v string) served { return served{sys, v, [][2]string{{"Content-Type", "text/plain"}}} },
			func(t *testing.T, out string) string { return string(bodyFor(t, out, sys)) }, ""},
	}
	for where, place := range places {
		for name, c := range loginTexts {
			t.Run(where+", "+name, func(t *testing.T) {
				t.Parallel()
				out, r := sanitized(t, small(t, nil, place.serve(c[0])), testKey)
				got, found := place.read(t, out), false
				for _, f := range reportOf(t, out).Findings {
					found = found || f.Matcher == "login" && f.Pointer == place.at && f.Length > 0
				}
				if v := runCommand(t, "verify", "--in", out); v.code != 0 && where != "a text" {
					t.Errorf("verify exits %d: %s", v.code, v.stderr)
				}
				code := 0
				if unclearTexts[name] {
					code = 1
				}
				form := strings.ReplaceAll(regexp.QuoteMeta(c[1]), "HOST", `host-[0-9a-f]{8}\.dom-[0-9a-f]{8}\.invalid`)
				if where == "an image" && unclearTexts[name] {
					// The path that the image has if there is no login is an original too, and has the host in it.
					form = strings.Replace(form, `host-[0-9a-f]{8}\.dom-[0-9a-f]{8}\.invalid/a\.iso`,
						`[a-z0-9.\-]+/[a-z]\.iso`, 1)
				}
				if where == "an image" {
					form = strings.Replace(form, `a\.iso`, `[^/]+`, 1)
				}
				if !regexp.MustCompile("^"+form+"$").MatchString(got) || found != (code == 1) ||
					r.code != code && where != "a text" {
					t.Errorf("exit %d, a finding %v, the text became %q, want %s", r.code, found, got, form)
				}
				if left := remaining(t, out, r, "rvtall", "rvops", "RVLAB", "rvfile"); len(left) > 0 {
					t.Errorf("%q remain", left)
				}
			})
		}
	}
}

// What a waiver says decides what stands in the output: with members of the finding alone the text stays hidden. With its URL and
// the word that this is no login the text is read as if no login were in it, so its host, its path and its query are replaced as
// those of any URL.
func TestUnclearLoginIsSettled(t *testing.T) {
	t.Parallel()
	serve := func(v string) served {
		return jsonAt(sys, classify("@odata.type", "#VirtualMedia.v1_6_0.VirtualMedia", "Image", v, "Rv", "got "+v))
	}
	for name, c := range map[string]struct {
		text, plain string // the text, and one that differs in having nothing that looks like a login
		length      int
		gone        []string
	}{
		"a path with an @": {"https://rvnas7q:8443/rvcustomer/bios@v2/a.iso", "https://rvnas7q:8443/rvcustomer/bios_v2/a.iso", 28,
			[]string{"rvcustomer", "bios"}},
		"a query with an @": {"https://rvnas7q:8443/rvcustomer?x@rvhome", "https://rvnas7q:8443/rvcustomer?x_rvhome", 25,
			[]string{"rvcustomer", "rvhome"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			in := small(t, nil, serve(c.text))
			out, r := sanitized(t, in, testKey)
			var fs []reportFinding
			for _, f := range reportOf(t, out).Findings {
				if f.Matcher != "login" || f.Kind != "notice" || f.URL == "" || strings.Contains(f.Context, "rv") {
					t.Errorf("%+v", f)
				}
				fs = append(fs, f)
			}
			if r.code != 1 || len(fs) != 2 || fs[0].URL != fs[1].URL {
				t.Fatalf("exit %d, findings %+v; want two of one text", r.code, fs)
			}
			gone := slices.Concat(c.gone, []string{"rvnas7q"})
			if left := remaining(t, out, r, gone...); len(left) > 0 {
				t.Errorf("%q remain where it is hidden", left)
			}
			image := func(out string) string { return stringAt(t, decoded(t, bodyFor(t, out, sys)), "/Image") }
			if fs[0].Length != c.length {
				t.Errorf("the finding's length is %d, want %d", fs[0].Length, c.length)
			}
			w := credWaiverFor(fs[0], "", c.length)
			copied := w
			copied.URL = fs[0].URL
			for _, w := range []waiverLine{w, copied} {
				hidden, r := sanitized(t, in, testKey, "--waivers", writeTemp(t, "waivers.jsonl", waivers(w)))
				if got := image(hidden); r.code != 0 || !strings.HasPrefix(got, "https://<redacted:") {
					t.Errorf("exit %d and %q where a waiver leaves it hidden", r.code, got)
				}
			}
			wrong := copied
			wrong.Length, wrong.None = c.length+1, true
			hidden, r := sanitized(t, in, testKey, "--waivers", writeTemp(t, "waivers.jsonl", waivers(wrong)))
			if got := image(hidden); r.code != 1 || !strings.HasPrefix(got, "https://<redacted:") {
				t.Errorf("exit %d and %q with a wrong length", r.code, got)
			}
			w = copied
			w.None = true
			open, r := sanitized(t, in, testKey, "--waivers", writeTemp(t, "waivers.jsonl", waivers(w)))
			if left := remaining(t, open, r, gone...); r.code != 0 || len(left) > 0 {
				t.Errorf("exit %d, %q remain, %+v", r.code, left, reportOf(t, open).Findings)
			}
			if u := reportOf(t, open).UnusedWaivers; len(u) > 0 {
				t.Errorf("unused: %+v", u)
			}
			if v := runCommand(t, "verify", "--in", open); v.code != 0 {
				t.Errorf("verify exits %d: %s", v.code, v.stderr)
			}
			plain, _ := sanitized(t, small(t, nil, serve(c.plain)), testKey)
			got, want := image(open), image(plain)
			host, _, _ := strings.Cut(strings.TrimPrefix(want, "https://"), "/")
			if !strings.HasPrefix(got, "https://"+host+"/") || len(got) != len(want) {
				t.Errorf("read as %q; without anything like a login it is %q", got, want)
			}
		})
	}
}

// A waiver's URL is of one text, so that a login which comes to stand in the same place, and as long, stays hidden.
func TestWaiverOfAnotherText(t *testing.T) {
	t.Parallel()
	run := func(text, waiver string) (string, ran, []reportFinding) {
		args := []string{}
		if waiver != "" {
			args = []string{"--waivers", writeTemp(t, "waivers.jsonl", waiver)}
		}
		out, r := sanitized(t, small(t, nil, jsonAt(sys, classify("Rv", text))), testKey, args...)
		return out, r, reportOf(t, out).Findings
	}
	_, _, fs := run("https://rvweb:8443/rvhome@home", "")
	if len(fs) != 1 {
		t.Fatalf("%+v", fs)
	}
	w := credWaiverFor(fs[0], "", len("rvweb:8443/rvhome"))
	w.URL, w.None = fs[0].URL, true
	out, r, _ := run("https://rvops:4471/rvtall@home", waivers(w))
	if left := remaining(t, out, r, "rvtall", "rvops"); r.code != 1 || len(left) > 0 {
		t.Errorf("exit %d, %q remain", r.code, left)
	}
}

// A password that the capture tells elsewhere goes whole, though its @ makes a part of it look like a login.
func TestKnownSecretInLogin(t *testing.T) {
	t.Parallel()
	const password = "rvta@ll/rvword1x"
	out, r := sanitized(t, small(t, nil, jsonAt(sys, classify("Password", password, "Rv", "echo rvops:"+password))), testKey)
	if got := stringAt(t, decoded(t, bodyFor(t, out, sys)), "/Rv"); got != "echo <redacted:22>" {
		t.Errorf("exit %d: %q", r.code, got)
	}
}

// A waiver that shows a text says so by a word of its own, and gives the text's mark and its length.
func TestWaiversOfLoginsAreWhole(t *testing.T) {
	t.Parallel()
	const start = `{"waivers":2}` + "\n" + `{"file":"a","pointer":"/x","offset":0,"matcher":"login","reason":"r"`
	for members, ok := range map[string]bool{
		`,"length":9`:                                                 true,
		`,"length":9,"url":"5f0c1d2e3a4b5c6d"`:                        true,
		`,"length":9,"url":"5f0c1d2e3a4b5c6d","notLogin":true`:        true,
		`,"url":"5f0c1d2e3a4b5c6d"`:                                   false,
		`,"url":"5f0c1d2e3a4b5c6d","notLogin":true`:                   false,
		`,"length":9,"notLogin":true`:                                 false,
		`,"length":9,"url":"5f0c1d2e","notLogin":true`:                false,
		`,"length":9,"url":"5f0c1d2e3a4b5c6d","notLogin":"certainly"`: false,
	} {
		if _, err := sanitize.ParseWaivers([]byte(start + members + "}\n")); (err == nil) != ok {
			t.Errorf("%s: %v", members, err)
		}
	}
}

// Base64 that holds a login whose secret the run hid is no finding, but one with anything else in it is, as it may be a secret.
func TestHiddenLoginInBase64(t *testing.T) {
	t.Parallel()
	const secret = "Hq7&x/Qz9'Wm-4%kP"
	for _, c := range []struct {
		text string
		want int
	}{{"rvperson-of-the-lab:" + secret, 0}, {"Rv4: a text of forty and more signs, 5 9", 1}} {
		body := `{"UserName": "rvperson-of-the-lab", "Password": "` + secret + `", "Oem": {"Blob": "` +
			base64.StdEncoding.EncodeToString([]byte(c.text)) + `"}}`
		if out, r := sanitized(t, small(t, nil, jsonAt(sys, body)), testKey); r.code != c.want {
			t.Errorf("%q: exit %d, want %d (%+v, %s)", c.text, r.code, c.want, reportOf(t, out).Findings, bodyFor(t, out, sys))
		}
	}
	for text, want := range map[string]int{"user-780c16e9:<redacted:23> and more": 1, "user-780c16e9:a:<redacted:23>": 1,
		"user-780c16e9:<redacted:0023>.....": 1, "user-780c16e9-of-them:<redacted:23>": 0} {
		body := `{"Oem": {"Blob": "` + base64.StdEncoding.EncodeToString([]byte(text)) + `"}}`
		out := small(t, nil, jsonAt(sys, body))
		testkit.Must(t, os.Remove(filepath.Join(out, "UNSANITIZED")))
		if v := runVerify(t, "--in", out); strings.Count(v.stderr, "finding in \"bodies") != want {
			t.Errorf("%q: verify says %q, want %d findings", text, v.stderr, want)
		}
	}
}
