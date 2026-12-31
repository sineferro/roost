// SPDX-License-Identifier: BSD-3-Clause

package strictjson_test

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/sineferro/roost/internal/strictjson"
	"github.com/sineferro/roost/testing/testkit"
)

// TestDecodeNeverQuotesInput holds that a line the decoder refuses is refused in fixed words, as the checks refuse
// one: the JSON library's own words quote member names, numbers, times and bytes of what it read.
func TestDecodeNeverQuotesInput(t *testing.T) {
	for name, line := range map[string]string{
		"an unknown member":   `{"seq":1,"SECRET-VALUE":1}`,
		"a number too large":  `{"seq":98765432109876543210987}`,
		"a time":              `{"start":"SECRET-VALUE"}`,
		"a byte out of place": "{\"seq\":1\x01}",
		"a control character": "{\"phase\":\"SECRET\x01VALUE\"}",
	} {
		var into struct {
			Seq   int       `json:"seq"`
			Start time.Time `json:"start"`
			Phase string    `json:"phase"`
		}
		err := strictjson.Decode([]byte(line), &into)
		switch {
		case err == nil:
			t.Errorf("%s: accepted", name)
		case strings.Contains(err.Error(), "SECRET"), strings.Contains(err.Error(), "98765"),
			strings.Contains(err.Error(), "\x01"), strings.Contains(err.Error(), `\x01`):
			t.Errorf("%s: an error that quotes the input: %v", name, err)
		}
	}
}

// A null would be read as nothing there, so it is refused wherever it stands.
func TestDecodeRefusesNull(t *testing.T) {
	for _, line := range []string{`{"list":null}`, `{"list":[{"n":null}]}`, `null`} {
		var into struct {
			List []struct {
				N *int `json:"n,omitzero"`
			} `json:"list"`
		}
		if err := strictjson.Decode([]byte(line), &into); err == nil || err.Error() != "a null member" {
			t.Errorf("%s: %v, want it refused for its null", line, err)
		}
	}
}

// A file that cannot take the name leaves what has it as it was, and nothing of its own beside it.
func TestReplaceFails(t *testing.T) {
	root, err := os.OpenRoot(t.TempDir())
	testkit.Must(t, err)
	defer root.Close()
	testkit.Must(t, root.Mkdir("journal", 0o700))
	if err := strictjson.Replace(root, "journal", []byte("{}\n")); err == nil {
		t.Error("a directory was replaced by a file")
	}
	if left, err := os.ReadDir(root.Name()); err != nil || len(left) != 1 || !left[0].IsDir() {
		t.Errorf("%v is left (%v), want the directory alone", left, err)
	}
}
