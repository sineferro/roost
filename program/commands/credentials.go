// SPDX-License-Identifier: BSD-3-Clause

package commands

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"

	"golang.org/x/term"

	"github.com/sineferro/roost/program/config"
	"github.com/sineferro/roost/program/exit"
)

// credentials are the user and the password as the settings resolved them, from the environment alone, prompting on
// prompt for one unset when stdin and prompt are both terminals, the password without echo. One unset otherwise is a
// usage error, as is ctx ending at the prompt, which puts the terminal back as it found it.
func credentials(ctx context.Context, program config.Program, userSetting, passwordSetting config.Value,
	stdin, prompt *os.File) (user, password string, err error) {
	user, password = userSetting.Val, passwordSetting.Val
	haveUser, havePassword := userSetting.From != "", passwordSetting.From != ""
	if haveUser && havePassword {
		return user, password, nil
	}
	fd := int(stdin.Fd()) // a nil file's is -1, which is no terminal
	saved, err := term.GetState(fd)
	if err != nil || !term.IsTerminal(int(prompt.Fd())) {
		return "", "", exit.Usagef("%s", program.Words(noTerminal))
	}
	type typed struct {
		user, password string
		err            error
	}
	done := make(chan typed, 1)
	go func() {
		var t typed
		t.user, t.password, t.err = ask(stdin, prompt, user, password, haveUser, havePassword)
		done <- t
	}()
	select {
	case t := <-done:
		return t.user, t.password, t.err
	case <-ctx.Done():
		return "", "", errors.Join(exit.Usagef("stopped by a signal at the prompt"), term.Restore(fd, saved))
	}
}

const noTerminal = "{env}USER and {env}PASSWORD are not both set, and standard input and error are not both terminals"

// ask prompts for whichever of the user and the password is not had.
func ask(stdin *os.File, prompt io.Writer, user, password string, haveUser, havePassword bool) (string, string, error) {
	if !haveUser {
		fmt.Fprint(prompt, "User: ")
		var err error
		if user, err = readLine(stdin); err != nil {
			return "", "", exit.Usagef("reading the user: %v", err)
		}
	}
	if !havePassword {
		fmt.Fprint(prompt, "Password: ")
		b, err := term.ReadPassword(int(stdin.Fd()))
		fmt.Fprintln(prompt)
		if err != nil {
			return "", "", exit.Usagef("reading the password: %v", err)
		}
		password = string(b)
	}
	return user, password, nil
}

// readLine reads up to a newline a byte at a time, so that nothing typed after it is taken.
func readLine(r io.Reader) (string, error) {
	var line []byte
	var b [1]byte
	for {
		if _, err := io.ReadFull(r, b[:]); err != nil {
			return "", err
		}
		if b[0] == '\n' {
			return string(line), nil
		}
		line = append(line, b[0])
	}
}
