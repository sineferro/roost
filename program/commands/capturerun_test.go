// SPDX-License-Identifier: BSD-3-Clause

package commands

import (
	"bufio"
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strings"
	"syscall"
	"testing"

	"github.com/sineferro/roost/capture"
	"github.com/sineferro/roost/platform/profile"
	"github.com/sineferro/roost/program/config"
)

func TestCaptureLogRedacts(t *testing.T) {
	var out bytes.Buffer
	const secret = "a-secret-value"
	log := captureLog(config.Env{Stderr: &out})
	for _, key := range []string{"X-Auth-Token", "Authorization", "Set-Cookie", "Cookie", "Proxy-Authorization", "X-CSRF-Token",
		"WWW-Authenticate", "Proxy-Authenticate", "Password"} {
		out.Reset()
		log.Info("line", key, secret, "target", "kept")
		if strings.Contains(out.String(), secret) || !strings.Contains(out.String(), "kept") {
			t.Errorf("logging %s: %q; want its value redacted and the others kept", key, out.String())
		}
	}
}

// TestSignals pins what each signal does to a run that no longer reacts to any: the first two are the run's, and the
// third ends the process. The run is this test in a process of its own.
func TestSignals(t *testing.T) {
	const child = "ROOST_TEST_SIGNALS"
	if os.Getenv(child) != "" {
		ctx, second, _ := signals(t.Context())
		fmt.Println("ready")
		<-ctx.Done()
		fmt.Println("first")
		<-second
		fmt.Println("second")
		select {}
	}
	run := exec.Command(os.Args[0], "-test.run=^TestSignals$", "-test.timeout=1m")
	run.Env = append(os.Environ(), child+"=1")
	out, err := run.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := run.Start(); err != nil {
		t.Fatal(err)
	}
	lines := bufio.NewScanner(out)
	for _, c := range []struct {
		says string
		then os.Signal
	}{{"ready", os.Interrupt}, {"first", syscall.SIGTERM}, {"second", syscall.SIGTERM}} {
		if !lines.Scan() || lines.Text() != c.says {
			t.Fatalf("the run says %q, want %q", lines.Text(), c.says)
		}
		if err := run.Process.Signal(c.then); err != nil {
			t.Fatal(err)
		}
	}
	_ = run.Wait()
	if ws := run.ProcessState.Sys().(syscall.WaitStatus); !ws.Signaled() || ws.Signal() != syscall.SIGTERM {
		t.Errorf("the run ended with %v, want it ended by the third signal", run.ProcessState)
	}
}

// A run that outlives the reader of its log leaves the programs it starts to end as they do.
func TestChildrenKeepSIGPIPE(t *testing.T) {
	if err := runCapture(t.Context(), config.Env{Stderr: os.Stderr}, nil); err == nil {
		t.Fatal("a run of no target did not end in an error")
	}
	child := exec.Command("sh", "-c", "kill -s PIPE $$; exit 0")
	_ = child.Run()
	if ws := child.ProcessState.Sys().(syscall.WaitStatus); !ws.Signaled() || ws.Signal() != syscall.SIGPIPE {
		t.Errorf("a child sent SIGPIPE ended with %v, want it ended by the signal", child.ProcessState)
	}
}

// Of the settings that capture itself reads, the help of --resume names those a resume takes and no other.
func TestResumeHelpNamesWhatAResumeTakes(t *testing.T) {
	i := slices.IndexFunc(captureFlags, func(f config.Flag) bool { return f.Name == "resume" })
	help := strings.FieldsFunc(captureFlags[i].Help, func(r rune) bool { return r == ' ' || r == ',' || r == ';' })
	for _, f := range capture.Flags() {
		if f.Where == config.Config || f.Where == config.Default || f.Secret || f.Name == "out" { // --out is the sanitizer's
			continue
		}
		_, _, err := capture.Reopen("", config.Effective{f.Name: {Val: "x", From: "flag"}}, profile.Table{})
		if err == nil {
			t.Fatalf("a resume of no directory took --%s", f.Name)
		}
		taken := !strings.Contains(err.Error(), "cannot be given")
		if named := slices.Contains(help, "--"+f.Name); named != taken {
			t.Errorf("--%s: named in the help %v, taken by a resume %v", f.Name, named, taken)
		}
	}
}
