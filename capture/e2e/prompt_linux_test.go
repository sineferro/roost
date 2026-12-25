// SPDX-License-Identifier: BSD-3-Clause

package e2e_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"github.com/sineferro/roost/program/exit"
)

// openPTY returns a pseudo-terminal's controlling side and the terminal a program reads.
func openPTY(t *testing.T) (control, term *os.File) {
	t.Helper()
	fd, err := unix.Open("/dev/ptmx", unix.O_RDWR|unix.O_NOCTTY|unix.O_CLOEXEC, 0)
	if errors.Is(err, fs.ErrNotExist) {
		t.Skip("no /dev/ptmx here to make a terminal from")
	}
	if err != nil {
		t.Fatal(err)
	}
	control = os.NewFile(uintptr(fd), "ptmx")
	t.Cleanup(func() { control.Close() })
	if err := unix.IoctlSetPointerInt(fd, unix.TIOCSPTLCK, 0); err != nil {
		t.Fatal(err)
	}
	n, err := unix.IoctlGetInt(fd, unix.TIOCGPTN)
	if err != nil {
		t.Fatal(err)
	}
	term, err = os.OpenFile(fmt.Sprintf("/dev/pts/%d", n), os.O_RDWR|unix.O_NOCTTY, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { term.Close() })
	return control, term
}

// echoOff waits for the terminal to stop echoing; a result on done first fails the test.
func echoOff[T any](t *testing.T, term *os.File, done <-chan T) {
	t.Helper()
	for deadline := time.Now().Add(wallLimit(t)); ; {
		select {
		case r := <-done:
			t.Fatalf("returned %v before turning echo off", r)
		default:
		}
		if !echoing(t, term) {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("echo never went off for the password")
		}
	}
}

func echoing(t *testing.T, term *os.File) bool {
	t.Helper()
	tio, err := unix.IoctlGetTermios(int(term.Fd()), unix.TCGETS)
	if err != nil {
		t.Fatal(err)
	}
	return tio.Lflag&unix.ECHO != 0
}

// promptBuffer is the prompt's stderr, read by the test while the prompt writes it.
type promptBuffer struct {
	mu    sync.Mutex
	b     bytes.Buffer
	wrote chan struct{}
}

func newPromptBuffer() *promptBuffer { return &promptBuffer{wrote: make(chan struct{})} }

func (p *promptBuffer) Write(b []byte) (int, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	close(p.wrote)
	p.wrote = make(chan struct{})
	return p.b.Write(b)
}

func (p *promptBuffer) String() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.b.String()
}

// shown copies what the terminal shows into a promptBuffer, until the terminal side is closed; the
// returned function waits for that end.
func shown(control *os.File) (*promptBuffer, func()) {
	p := newPromptBuffer()
	ended := make(chan struct{})
	go func() {
		defer close(ended)
		_, _ = io.Copy(p, control) // ends in EIO once the terminal side is closed
	}()
	return p, func() { <-ended }
}

// asked waits for the prompt to ask for what; a result on done first fails the test.
func asked[T any](t *testing.T, p *promptBuffer, what string, done <-chan T) {
	t.Helper()
	deadline := time.After(wallLimit(t))
	for {
		p.mu.Lock()
		shown, wrote := p.b.String(), p.wrote
		p.mu.Unlock()
		if strings.Contains(strings.ToLower(shown), what) {
			return
		}
		select {
		case <-wrote:
		case r := <-done:
			t.Fatalf("returned %v before asking for the %s", r, what)
		case <-deadline:
			t.Fatalf("stderr %q never asked for the %s", shown, what)
		}
	}
}

func TestPrompt(t *testing.T) {
	t.Run("on a terminal: the user visible, the password without echo, prompts on stderr", func(t *testing.T) {
		withoutTytoEnv(t)
		control, term := openPTY(t)
		prompt, closed := shown(control)
		b := serve(t, nil) // which takes the user and the password typed, and no other
		done := make(chan error, 1)
		go func() {
			done <- invoked(t.Context(), term, term, cliArgs(t, "https://"+b.Addr(), "plat", "--out",
				filepath.Join(t.TempDir(), "out"))...)
		}()
		asked(t, prompt, "user", done)
		if _, err := io.WriteString(control, user+"\n"); err != nil {
			t.Fatal(err)
		}
		asked(t, prompt, "password", done)
		echoOff(t, term, done)
		if _, err := io.WriteString(control, password+"\n"); err != nil {
			t.Fatal(err)
		}
		select {
		case err := <-done:
			if err != nil {
				t.Fatalf("the command exited %d, want 0 with what was typed", exit.Code(err))
			}
		case <-time.After(wallLimit(t)):
			t.Fatal("the command did not end")
		}
		if !echoing(t, term) {
			t.Error("echo is still off after the password")
		}
		term.Close()
		closed()
		asks := prompt.String()
		if !strings.HasPrefix(asks, "User: "+user+"\r\nPassword: \r\n") || strings.Contains(asks, password) {
			t.Fatalf("the terminal showed %q; want a prompt for the user, it echoed, then one for the password, "+
				"and no password", asks)
		}
	})

	t.Run("stderr not a terminal: a usage error, nothing asked", func(t *testing.T) {
		withoutTytoEnv(t)
		_, term := openPTY(t)
		stderr, err := os.Create(filepath.Join(t.TempDir(), "stderr"))
		if err != nil {
			t.Fatal(err)
		}
		defer stderr.Close()
		ctx, cancel := context.WithTimeout(t.Context(), wallLimit(t))
		defer cancel()
		b, out := serve(t, nil), filepath.Join(t.TempDir(), "out")
		err = invoked(ctx, term, stderr, cliArgs(t, "https://"+b.Addr(), "plat", "--out", out)...)
		if exit.Code(err) != 2 || ctx.Err() != nil {
			t.Fatalf("the command exited %d; want a usage error at once", exit.Code(err))
		}
		const refusal = "tyto capture: TYTO_USER and TYTO_PASSWORD are not both set, and standard input and error are not " +
			"both terminals\n"
		if said, err := os.ReadFile(stderr.Name()); err != nil || string(said) != refusal {
			t.Fatalf("stderr holds %q (%v); want the refusal alone, nothing asked", said, err)
		}
		if !echoing(t, term) {
			t.Error("echo is off")
		}
		nothingReached(t, b, out)
	})
}

func TestCommandPrompt(t *testing.T) {
	withCredentials(t)
	os.Unsetenv("TYTO_PASSWORD")
	control, term := openPTY(t)
	b := serve(t, nil)
	done := make(chan error, 1)
	go func() {
		done <- invoked(t.Context(), term, term, cliArgs(t, "https://"+b.Addr(), "plat", "--out",
			filepath.Join(t.TempDir(), "out"))...)
	}()
	echoOff(t, term, done)
	if _, err := io.WriteString(control, password+"\n"); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if code := exit.Code(err); code != 0 {
			t.Fatalf("command exited %d, want 0", code)
		}
	case <-time.After(wallLimit(t)):
		t.Fatal("the command did not end")
	}
}

// A signal at the prompt must leave the terminal as it found it: the password prompt turns echo off,
// so a process killed there leaves the operator's shell without echo.
func TestSignalAtPrompt(t *testing.T) {
	for _, sig := range []syscall.Signal{syscall.SIGTERM, syscall.SIGINT} {
		t.Run(fmt.Sprintf("%v at the password prompt", sig), func(t *testing.T) {
			withCredentials(t)
			os.Unsetenv("TYTO_PASSWORD")
			control, term := openPTY(t)
			b := serve(t, nil)
			out := filepath.Join(t.TempDir(), "out")
			child := exec.Command(os.Args[0])
			args := cliArgs(t, "https://"+b.Addr(), "plat", "--out", out)
			child.Env = append(os.Environ(), childArgs+"="+strings.Join(args, "\n"))
			child.Stdin, child.Stderr = term, term
			shown(control)
			if err := child.Start(); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { child.Process.Kill() })
			done := make(chan error, 1)
			go func() { done <- child.Wait() }()
			echoOff(t, term, done)
			if err := child.Process.Signal(sig); err != nil {
				t.Fatal(err)
			}
			select {
			case <-done:
			case <-time.After(wallLimit(t)):
				t.Fatalf("the command did not end after %v", sig)
			}
			if !echoing(t, term) {
				t.Errorf("echo is off after %v at the prompt", sig)
			}
			if code := child.ProcessState.ExitCode(); code != 2 {
				t.Errorf("the command exited %d after %v at the prompt, want 2: nothing was sent", code, sig)
			}
			nothingReached(t, b, out)
		})
	}
}
