// SPDX-License-Identifier: BSD-3-Clause

package trace_test

import (
	"errors"
	"github.com/sineferro/roost/format/marker"
	"regexp"
	"strings"
	"testing"

	"github.com/sineferro/roost/internal/trace"
)

// stamped is the valid trace's header with member added last.
func stamped(member string) string {
	head, first := validTrace()
	return strings.TrimSuffix(head, "}") + `,"sanitized":` + member + "}\n" + first + "\n"
}

// A header may carry the sanitizer's stamp: its version, its rule files, and the hashes of the output and the
// report. Anything else under the name is refused.
func TestStamp(t *testing.T) {
	h := strings.Repeat("0123456789abcdef", 4)
	good := `{"sanitizer":"tyto sanitize 0.5.0","rules":[{"name":"default","version":3,"sha256":"` + h + `"}],` +
		`"output":"` + h + `","report":"` + h + `"}`
	t.Run("a stamp as the sanitizer writes it is taken, and read back as written", func(t *testing.T) {
		tr, err := readBytes([]byte(stamped(good)), trace.DefaultLimits)
		if err != nil || len(tr.Lines) != 1 {
			t.Fatalf("read: %v", err)
		}
	})
	drawn := strings.Replace(good, `"output"`, `"pseudonyms":{"scheme":1},"output"`, 1)
	t.Run("a stamp that says how the pseudonyms were drawn is taken", func(t *testing.T) {
		tr, err := readBytes([]byte(stamped(drawn)), trace.DefaultLimits)
		if err != nil || tr.Header.Sanitized.Pseudonyms == nil || tr.Header.Sanitized.Pseudonyms.Scheme != 1 {
			t.Fatalf("read: %v", err)
		}
	})
	for name, member := range map[string]string{
		"a draw of no scheme": strings.Replace(drawn, `"scheme":1`, `"scheme":0`, 1),
		"a key's id":          strings.Replace(drawn, `"scheme":1`, `"scheme":1,"keyId":"`+h+`"`, 1),
		"an empty object":     `{}`,
		"null":                `null`,
		"an upper-case hash":  strings.Replace(good, `"output":"`+h, `"output":"`+strings.ToUpper(h), 1),
		"no output hash":      strings.Replace(good, `"output":"`+h+`",`, "", 1),
		"a bad rule hash":     strings.Replace(good, `"sha256":"`+h, `"sha256":"`+h[:63]+"g", 1),
		"an empty sanitizer":  strings.Replace(good, `"tyto sanitize 0.5.0"`, `""`, 1),
		"an unknown member":   strings.Replace(good, `"report"`, `"other":1,"report"`, 1),
		"members out of order": `{"sanitizer":"tyto sanitize 0.5.0","rules":[{"name":"default","version":3,"sha256":"` + h +
			`"}],"report":"` + h + `","output":"` + h + `"}`,
		"a rule with no name":     strings.Replace(good, `"name":"default",`, "", 1),
		"rules that are a string": strings.Replace(good, `[{"name":"default","version":3,"sha256":"`+h+`"}]`, `"default"`, 1),

		// Names are text without a control character.
		"a rule name with a control character": strings.Replace(good, `"default"`, `"de\u0001fault"`, 1),
	} {
		t.Run("refused: "+name, func(t *testing.T) {
			if _, err := readBytes([]byte(stamped(member)), trace.DefaultLimits); !errors.Is(err, trace.ErrMalformed) {
				t.Errorf("read: %v, want a malformed refusal", err)
			}
		})
	}
}

// A header of another format, or with a member not known here, is told as of a file a later release may read, by the recorder it
// names; one that is broken is not.
func TestLaterHeader(t *testing.T) {
	head, first := validTrace()
	by := regexp.MustCompile(`"proxy":"[^"]*"`).ReplaceAllString(head, `"proxy":"roost record v9.1.0"`)
	const words = ": roost record v9.1.0 wrote it, and a later release may read it"
	for name, c := range map[string]struct{ head, want string }{
		"another format":     {strings.Replace(by, `"format":1`, `"format":2`, 1), words},
		"an added member":    {strings.TrimSuffix(by, "}") + `,"added":1}`, words},
		"a mode of no kind":  {regexp.MustCompile(`"mode":"[^"]*"`).ReplaceAllString(by, `"mode":"other"`), ""},
		"a header cut short": {by[:len(by)-1], ""},
	} {
		_, err := readBytes([]byte(c.head+"\n"+first+"\n"), trace.DefaultLimits)
		if !errors.Is(err, trace.ErrMalformed) || marker.LaterWords(err) != c.want {
			t.Errorf("%s: %v, %q; want a malformed refusal and %q", name, err, marker.LaterWords(err), c.want)
		}
	}
}
