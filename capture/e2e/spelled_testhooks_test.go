// SPDX-License-Identifier: BSD-3-Clause

//go:build testhooks

package e2e_test

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/sineferro/libhootl/net/wire"
	"github.com/sineferro/roost/sanitize"
	"github.com/sineferro/roost/testing/fixtures"
	"github.com/sineferro/roost/testing/stubbmc"
)

// TestSpelledSecrets pins that a BMC which repeats two secrets in the spellings of the usual encoders gets neither to those
// that a capture is shared with: not the password of the login, which the capture itself removes, nor that of another
// account, which only sanitizing finds, by the member that holds it.
//
// What stays is the password of the login escaped three times: twice, and then by the JSON of the body. The capture looks two
// escapes deep, and sanitizing does not know that password.
func TestSpelledSecrets(t *testing.T) {
	const (
		echo  = "/redfish/v1/Echo"
		login = `Hq7&x/Q"z9'Wm`
		other = `t<K4>v+B 2=n8`
	)
	echoed := regexp.MustCompile(`"/redfish/v1/Echo/(\d+)"`)
	deep := []string{"HTML in JSON", "JSON in JSON"}
	// inBody writes s as the JSON writers of C and C++ do, which leave < and & alone.
	inBody := func(s string) string {
		var b strings.Builder
		e := json.NewEncoder(&b)
		e.SetEscapeHTML(false)
		_ = e.Encode(s) // a string always encodes
		return strings.TrimSpace(b.String())
	}
	holds := func(dir, secret string) []string {
		var held []string
		for file, data := range treeOf(t, dir) {
			// A body is told by the spelling that it repeats, and any other file by its name.
			if m := echoed.FindStringSubmatch(data); m != nil && strings.Contains(file, "bodies/") {
				n, _ := strconv.Atoi(m[1])
				file = fixtures.Spellings(secret)[n].Name
			}
			for _, s := range fixtures.Spellings(secret) {
				once := inBody(s.Text)
				twice := inBody(once)
				if strings.Contains(data, s.Text) || strings.Contains(data, once[1:len(once)-1]) ||
					strings.Contains(data, twice[3:len(twice)-3]) {
					held = append(held, file)
				}
			}
		}
		slices.Sort(held)
		return slices.Compact(held)
	}
	inBubble(func(t *testing.T) {
		b := serveBare(t, func(sc *stubbmc.Script) {
			sc.Auth.Password = login
			paths := []string{echo}
			for i, s := range fixtures.Spellings(login) {
				o := fixtures.Spellings(other)[i]
				both := "set " + s.Text + " and " + o.Text
				path := fmt.Sprint(echo, "/", i)
				paths = append(paths, path)
				body := `{"@odata.id":` + inBody(path) + `,"Description":` + inBody(both) +
					`,"MessageArgs":[` + inBody(o.Text) + `]`
				if !strings.Contains(s.Name, "JSON") && !strings.Contains(s.Name, " in ") && s.Name != "a string of Go" {
					body += `,"Raw":` + inBody(`{"note":`+inBody(both)+`}`)
				}
				body += "}"
				sc.Rules = append(sc.Rules, answer("GET", path, 0, 200, []wire.Header{
					{Name: "Content-Type", Value: "application/json"}, {Name: "X-Echo", Value: "Basic " + s.Text},
					{Name: "X-Other", Value: "https://root:" + o.Text + "@198.51.100.7/"}}, body))
			}
			page := answer("GET", echo+"/page", 0, 200, []wire.Header{{Name: "Content-Type", Value: "text/html"}},
				"<p>"+fixtures.Spellings(login)[1].Text+" "+fixtures.Spellings(other)[1].Text+"</p>")
			sc.Rules = append(sc.Rules, page, at(echo, `{"@odata.id":"`+echo+`","Password":`+quoted(other)+`}`),
				at("/redfish/v1/", rootLinking(append(paths, echo+"/page")...)))
		})
		r, _ := newRun(t, b)
		r.Auth.Password = login
		wantClean(t, complete(t, r))
		if held := holds(r.Out.Path, login); !slices.Equal(held, deep) {
			t.Errorf("the capture holds the password of the login where it stands as %q, want %q alone", held, deep)
		}
		if held := holds(r.Out.Path, other); len(held) < len(fixtures.Spellings(other)) {
			t.Errorf("the capture holds the other secret only in %q", held)
		}

		dir := t.TempDir()
		key := filepath.Join(dir, "key")
		if err := os.WriteFile(key, []byte("0123456789abcdef0123456789abcdef"), 0o600); err != nil {
			t.Fatal(err)
		}
		out := filepath.Join(dir, "out", "capture")
		if err := os.Mkdir(filepath.Dir(out), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := sanitize.Run(t.Context(), r.Out.Path, sanitize.Settings{Key: key, Out: out}); err != nil {
			t.Logf("sanitize: %v", err) // a finding of a shape is no matter here
		}
		// The report shows the texts that the output holds, so a person can find these two.
		want := slices.Concat(deep, []string{"capture.sanitize-report.json"})
		if held := holds(filepath.Dir(out), login); !slices.Equal(held, want) {
			t.Errorf("the sanitized capture holds the password of the login where it stands as %q, want %q alone", held, want)
		}
		if held := holds(filepath.Dir(out), other); len(held) > 0 {
			t.Errorf("the sanitized capture holds the other secret in %q", held)
		}
		if len(treeOf(t, filepath.Dir(out))) < 10 {
			t.Error("there is no output")
		}
	})(t)
}
