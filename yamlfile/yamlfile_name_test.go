// SPDX-License-Identifier: BSD-3-Clause

package yamlfile_test

import (
	"errors"
	"testing"

	"github.com/sineferro/roost/yamlfile"
)

// A file from when tyto alone wrote the format is one of the same format. No later version of either name is.
func TestOldName(t *testing.T) {
	for name, want := range map[string]error{"roost/v1": nil, "tyto/v1": nil, "tyto/v2": yamlfile.ErrVersion,
		"roost/v2": yamlfile.ErrVersion} {
		if err := headed(t, "apiVersion: "+name+"\nkind: Thing\n"); !errors.Is(err, want) {
			t.Errorf("%s: %v, want %v", name, err, want)
		}
	}
	if err := headed(t, "apiVersion: roost/v1\nkind: tyto/v1\n"); !errors.Is(err, yamlfile.ErrKind) {
		t.Errorf("a kind of that name: %v, want %v", err, yamlfile.ErrKind)
	}
}

// headed is what Header says of text as a Thing.
func headed(t *testing.T, text string) error {
	t.Helper()
	doc, err := yamlfile.New(roomy).Parse([]byte(text))
	if err != nil {
		t.Fatal(err)
	}
	return yamlfile.Header(doc, "Thing")
}
