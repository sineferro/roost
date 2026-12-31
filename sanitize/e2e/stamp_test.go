// SPDX-License-Identifier: BSD-3-Clause

package e2e_test

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sineferro/roost/format/capdir"
	"github.com/sineferro/roost/identity"
	"github.com/sineferro/roost/program/version"
	"github.com/sineferro/roost/testing/testkit"
)

// A clean run stamps its capture with what the report says of it, and a run with findings leaves none. The verify of one with
// no stamp says so in one line and passes.
func TestCaptureStamp(t *testing.T) {
	t.Parallel()
	in := small(t, nil, jsonAt(sys, `{"Name": "clean"}`))
	out, r := sanitized(t, in, testKey)
	z := openCapture(t, out).Capture.Sanitized
	if r.code != 0 || z == nil {
		t.Fatalf("exit %d (%s), stamp %+v; want a clean run and a stamp", r.code, r.stderr, z)
	}
	var report struct {
		Sanitizer  string             `json:"sanitizer"`
		Rules      []ruleFile         `json:"rules"`
		Pseudonyms identity.KeyedDraw `json:"pseudonyms"`
	}
	testkit.Must(t, json.Unmarshal(readFile(t, defaultReport(out)), &report))
	if z.Sanitizer != version.Build() || report.Sanitizer != z.Sanitizer || len(z.Rules) != len(report.Rules) ||
		z.Rules[0].SHA256 != report.Rules[0].SHA256 || z.Pseudonyms != (identity.Draw{Scheme: 1}) ||
		report.Pseudonyms != (identity.KeyedDraw{Scheme: 1, KeyID: wantKeyID(testKey)}) {
		t.Errorf("stamp %+v, report %+v; want them to agree, and the key's id in the report alone", z, report)
	}
	if v := runVerify(t, "--in", out); v.code != 0 || v.stderr != "" {
		t.Errorf("verify of a stamped capture: exit %d, %q", v.code, v.stderr)
	}

	file := filepath.Join(out, "capture.json")
	var doc map[string]any
	testkit.Must(t, json.Unmarshal(readFile(t, file), &doc))
	delete(doc, "sanitized")
	data, err := json.Marshal(doc)
	testkit.Must(t, err)
	writtenFile(t, file, data)
	if v := runVerify(t, "--in", out); v.code != 0 || v.stderr != "tyto capture verify: --in has "+capdir.Unstamped+"\n" {
		t.Errorf("verify of a capture with no stamp: exit %d, %q; want 0 and that alone", v.code, v.stderr)
	}

	found, r := sanitized(t, in, testKey, "--denylist", writeTemp(t, "deny", "clean\n"))
	if r.code != 1 {
		t.Fatalf("exit %d (%s), want 1 for a finding", r.code, strings.TrimSpace(r.stderr))
	}
	if z := openCapture(t, found).Capture.Sanitized; z != nil {
		t.Errorf("a run with findings left the stamp %+v", z)
	}
	if v := runVerify(t, "--in", found); strings.Contains(v.stderr, capdir.Unstamped) {
		t.Errorf("verify of a capture with the marker says that it has no stamp: %q", v.stderr)
	}
}

// Verify names the build that wrote an output of a later release, as the file says it.
func TestVerifyOfALaterRelease(t *testing.T) {
	t.Parallel()
	out, _ := sanitized(t, small(t, nil, jsonAt(sys, `{"Name": "clean"}`)), testKey)
	file := filepath.Join(out, "capture.json")
	var doc map[string]any
	testkit.Must(t, json.Unmarshal(readFile(t, file), &doc))
	doc["added"], doc["tool"] = 1, "roost capture v9.1.0"
	data, err := json.Marshal(doc)
	testkit.Must(t, err)
	writtenFile(t, file, data)
	const want = "tyto capture verify: the input is not an output it can scan: roost capture v9.1.0 wrote it, and a later " +
		"release may read it\n"
	if v := runVerify(t, "--in", out); v.code != 2 || v.stderr != want {
		t.Errorf("exit %d, %q; want 2, %q", v.code, v.stderr, want)
	}
}

// Verify refuses a capture whose stamp, or whose report, says that its pseudonyms were drawn by a scheme it does not have.
func TestVerifyOfALaterScheme(t *testing.T) {
	t.Parallel()
	in := small(t, nil, jsonAt(sys, `{"Name": "clean"}`))
	for what, c := range map[string]struct {
		file   func(out string) string
		member []string
	}{
		"capture": {func(out string) string { return filepath.Join(out, "capture.json") }, []string{"sanitized", "pseudonyms"}},
		"report":  {defaultReport, []string{"pseudonyms"}},
	} {
		out, _ := sanitized(t, in, testKey)
		var doc map[string]any
		testkit.Must(t, json.Unmarshal(readFile(t, c.file(out)), &doc))
		at := doc
		for _, m := range c.member {
			at = at[m].(map[string]any)
		}
		at["scheme"] = 2
		data, err := json.Marshal(doc)
		testkit.Must(t, err)
		writtenFile(t, c.file(out), data)
		want := "tyto capture verify: the " + what + "'s pseudonyms were drawn by a scheme that this build does not have; " +
			"a later release may\n"
		if v := runVerify(t, "--in", out); v.code != 2 || v.stderr != want {
			t.Errorf("exit %d, %q; want 2, %q", v.code, v.stderr, want)
		}
	}
}

// A rule file is often named after a site, so the run scans the names that its stamp will hold, as verify scans the stamp.
func TestStampIsScanned(t *testing.T) {
	t.Parallel()
	deny := writeTemp(t, "deny", "base\n")
	t.Run("a capture's", func(t *testing.T) {
		out, r := sanitized(t, small(t, nil, jsonAt(sys, `{"Name": "clean"}`)), testKey, "--denylist", deny)
		if r.code != 1 || !strings.Contains(string(readFile(t, defaultReport(out))), "/sanitized/rules/0/name") {
			t.Errorf("exit %d, %q; want 1 and the rule file's name found", r.code, r.stderr)
		}
		if z := openCapture(t, out).Capture.Sanitized; z != nil {
			t.Errorf("the output is stamped: %+v", z)
		}
	})
	t.Run("a trace's", func(t *testing.T) {
		out := filepath.Join(t.TempDir(), "trace")
		r := runCommand(t, "--trace", plainTrace(t), "--trace-out", out, "--key", keyFile(t, testKey), "--denylist", deny)
		if r.code != 1 || !strings.Contains(string(readFile(t, defaultReport(out))), "/sanitized/rules/0/name") {
			t.Errorf("exit %d, %q; want 1 and the rule file's name found", r.code, r.stderr)
		}
	})
}

func wantKeyID(key []byte) string {
	h := hmac.New(sha256.New, key)
	h.Write([]byte("tyto-key-id"))
	return hex.EncodeToString(h.Sum(nil))
}
