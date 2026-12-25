// SPDX-License-Identifier: BSD-3-Clause

package e2e_test

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/sineferro/roost/characterize"
	"github.com/sineferro/roost/program/exit"
	"github.com/sineferro/roost/testing/authortest"
	"github.com/sineferro/roost/testing/machines"
)

// Over every capture of a roost, a capture the aids cannot read is judged alone, by name and in the words of its refusal,
// and the rest are read; named alone, it is still refused.
func TestJudgedAlone(t *testing.T) {
	t.Parallel()
	t.Run("T-ROOST-088", func(t *testing.T) {
		const (
			none   = "the capture records no family: capture tag gives it one"
			family = "the capture is of a family that is neither the roost's nor built in"
			report = "the capture's sanitize report is missing or does not verify"
			cut    = family + ", and it did not complete, so capture tag cannot give it one"
		)
		dir := authortest.Empty(t)
		authortest.Probed(t, dir, "", "plain", "alpha")
		authortest.CaptureAs(t, dir, "plain", "beta", "")
		authortest.Capture(t, dir, "plain", "gamma")
		if err := os.Remove(filepath.Join(dir, "captures/sanitized/gamma.sanitize-report.json")); err != nil {
			t.Fatal(err)
		}
		authortest.CaptureAs(t, dir, "plain", "delta", "")
		authortest.Stopped(t, dir, "delta")
		want := map[string]string{"alpha": "", "beta": none, "gamma": report, "delta": cut}
		t.Run("gaps lists each refused capture with why, and the others' gaps", func(t *testing.T) {
			all, err := characterize.Find(characterize.Request{Roost: dir})
			if err != nil || len(all) != 4 {
				t.Fatalf("Find = %+v, %v, want the four captures", all, err)
			}
			for _, g := range all {
				if g.Refused != want[g.Capture] || (g.Refused == "") == (len(g.Gaps) == 0) {
					t.Errorf("capture %s: refused %q with gaps %v, want %q, and gaps only where it is read", g.Capture,
						g.Refused, g.Gaps, want[g.Capture])
				}
				if line := g.Capture + "\trefused\t-\t1\t" + g.Refused + "\n"; g.Refused != "" && g.Text() != line {
					t.Errorf("capture %s is listed %q, want %q", g.Capture, g.Text(), line)
				}
			}
		})
		t.Run("propose judges each refused capture with why, and proposes for the others", func(t *testing.T) {
			all, err := characterize.Propose(characterize.Request{Roost: dir})
			if err != nil || len(all) != 4 {
				t.Fatalf("Propose = %+v, %v, want the four captures", all, err)
			}
			for _, p := range all {
				fs := fragments(t, p.Text())
				refused := of(fs, characterize.Refused)
				switch why := want[p.Capture]; {
				case why == "" && (len(refused) != 0 || len(fs) == 0):
					t.Errorf("capture %s: proposed %+v, want its proposals and no refusal", p.Capture, fs)
				case why != "" && (len(fs) != 1 || len(refused) != 1 || refused[0].YAML != "" ||
					!slices.Equal(refused[0].Judgements, []string{why})):
					t.Errorf("capture %s: proposed %+v, want the judgement %q alone", p.Capture, fs, why)
				}
			}
		})
		t.Run("the command lists them and exits 1, in text and in --json", func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			code := program([]string{"gaps", "--roost", dir}, &stdout, &stderr)
			if code != int(exit.Findings) || !strings.Contains(stdout.String(), "\nbeta\trefused\t-\t1\t"+none+"\n") {
				t.Errorf("exited %d, printing %q and saying %q", code, stdout.String(), stderr.String())
			}
			stdout.Reset()
			code = program([]string{"gaps", "--roost", dir, "--json"}, &stdout, &stderr)
			gamma := `{"capture":"gamma","gaps":[],"refused":"` + report + `"}`
			if code != int(exit.Findings) || !strings.Contains(stdout.String(), gamma) {
				t.Errorf("exited %d, printing %q", code, stdout.String())
			}
		})
		t.Run("a roost whose one capture is refused lists it and exits 1", func(t *testing.T) {
			only := authortest.Empty(t)
			authortest.CaptureAs(t, only, "plain", "beta", "")
			var stdout, stderr bytes.Buffer
			code := program([]string{"gaps", "--roost", only}, &stdout, &stderr)
			if code != int(exit.Findings) || stdout.String() != "beta\trefused\t-\t1\t"+none+"\n" {
				t.Errorf("exited %d, printing %q and saying %q", code, stdout.String(), stderr.String())
			}
		})
		t.Run("a capture the importer refuses is listed in the importer's words", func(t *testing.T) {
			dir := authortest.Roost(t, "plain", "cap")
			authortest.Probed(t, dir, "", "plain", "alpha")
			if _, err := characterize.Scaffold(t.Context(),
				characterize.Request{Roost: dir, Capture: "cap", Platform: "scaf"}); err != nil {
				t.Fatalf("Scaffold = %v", err)
			}
			sets, err := filepath.Glob(filepath.Join(dir, "platforms/scaf/controllers/bmc/*.yaml"))
			if err != nil || len(sets) != 1 {
				t.Fatalf("sets %v, %v, want one", sets, err)
			}
			at, _ := filepath.Rel(dir, sets[0])
			authortest.Edit(t, dir, at, "  - sanitized: cap\n",
				"  - sanitized: cap\n    defects:\n      - path: /redfish/v1\n        breaks: duplicate-name\n")
			all, err := characterize.Find(characterize.Request{Roost: dir})
			if err != nil || len(all) != 2 || all[1].Capture != "cap" ||
				!strings.HasPrefix(all[1].Refused, "importer: a declared defect does not hold") || all[0].Refused != "" {
				t.Errorf("Find = %+v, %v, want cap refused as the importer refuses it, and alpha read", all, err)
			}
		})
		t.Run("a verify finding refuses the run, as it is no gap", func(t *testing.T) {
			dir := authortest.Empty(t)
			authortest.Probed(t, dir, "", "plain", "alpha")
			authortest.Probed(t, dir, machines.Crafted(t, machines.Replace("machines/plain.yaml", "      Name: System\n",
				"      Name: System\n      Model: LEAKY9\n")), "plain", "beta")
			list := filepath.Join(t.TempDir(), "deny")
			if err := os.WriteFile(list, []byte("LEAKY9\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			_, err := characterize.Find(characterize.Request{Roost: dir, Denylist: list})
			if !errors.Is(err, characterize.ErrFinding) ||
				!strings.HasSuffix(err.Error(), ": capture beta") {
				t.Errorf("Find = %v, want %v of beta", err, characterize.ErrFinding)
			}
			_, err = characterize.Propose(characterize.Request{Roost: dir, Denylist: list})
			if !errors.Is(err, characterize.ErrFinding) {
				t.Errorf("Propose = %v, want %v", err, characterize.ErrFinding)
			}
			var stdout, stderr bytes.Buffer
			code := program([]string{"gaps", "--roost", dir, "--denylist", list}, &stdout, &stderr)
			if code != int(exit.Policy) || stdout.Len() != 0 {
				t.Errorf("exited %d, printing %q and saying %q", code, stdout.String(), stderr.String())
			}
		})
		t.Run("a capture whose marker cannot be looked for refuses the run", func(t *testing.T) {
			if os.Geteuid() == 0 {
				t.Skip("root reads a directory its mode shuts")
			}
			dir := authortest.Empty(t)
			authortest.Probed(t, dir, "", "plain", "alpha")
			authortest.Probed(t, dir, "", "plain", "beta")
			shut := filepath.Join(dir, "captures/sanitized/beta")
			if err := os.Chmod(shut, 0); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = os.Chmod(shut, 0o700) })
			if _, err := characterize.Find(characterize.Request{Roost: dir}); !errors.Is(err, characterize.ErrMarker) {
				t.Errorf("Find = %v, want %v", err, characterize.ErrMarker)
			}
		})
		t.Run("a refused capture named alone is still refused", func(t *testing.T) {
			_, err := characterize.Find(characterize.Request{Roost: dir, Capture: "beta"})
			if !errors.Is(err, characterize.ErrNoFamily) {
				t.Errorf("Find = %v, want %v", err, characterize.ErrNoFamily)
			}
			_, err = characterize.Propose(characterize.Request{Roost: dir, Capture: "gamma"})
			if !errors.Is(err, characterize.ErrReport) {
				t.Errorf("Propose = %v, want %v", err, characterize.ErrReport)
			}
		})
	})
}
