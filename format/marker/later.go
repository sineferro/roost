// SPDX-License-Identifier: BSD-3-Clause

package marker

import (
	"encoding/json/v2"
	"errors"
)

// Later is the refusal Err of a file for its format, or for a member that this build does not know: what a file of a later
// release is refused for. Text is the tool text the file gives, which is told only where a tool of ours writes it.
type Later struct {
	Text string
	Err  error
}

func (l *Later) Error() string { return l.Err.Error() }

func (l *Later) Unwrap() error { return l.Err }

// TextIn is the tool text that the JSON object data gives, whatever else it holds, "" where none can be read.
func TextIn(data []byte) string {
	var o struct {
		Tool string `json:"tool"`
	}
	if json.Unmarshal(data, &o) != nil {
		return ""
	}
	return o.Tool
}

// LaterWords is what to add to the words of a refusal that err stands for: that a later release may read the file, and which
// build wrote it where the file says so. It is empty where err is no Later.
func LaterWords(err error) string {
	l, ok := errors.AsType[*Later](err)
	switch {
	case !ok:
		return ""
	case Ours(l.Text):
		return ": " + l.Text + " wrote it, and a later release may read it"
	}
	return ": a later release may read it"
}
