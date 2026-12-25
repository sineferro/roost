// SPDX-License-Identifier: BSD-3-Clause

package platform_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/sineferro/roost/platform"
)

func TestCertificateCollections(t *testing.T) {
	const update = "firmware-update: {}, "
	many := func(n int) string {
		var out []string
		for i := range n {
			out = append(out, fmt.Sprintf("{collection: '{system}/C%d', most: 1}", i))
		}
		return strings.Join(out, ", ")
	}
	const choices = "{key: {values: ['false', 'true'], realisedBy: host-reset}, live: {values: ['false', 'true'], " +
		"realisedBy: none}, turned: {values: ['true', 'false'], realisedBy: host-reset}, " +
		"three: {values: ['false', 'true', auto], realisedBy: host-reset}}"
	for _, c := range []struct {
		name, others, collections string
		want                      error
		at                        string
	}{
		{"one that a choice and a Task follow", update,
			"{collection: '{system}/PK', most: 1, choice: bios.key, answer: task}", nil, ""},
		{"one whose choice no reset realises", "", "{collection: '{system}/PK', most: 16, choice: bios.live}", nil, ""},
		{"as many as the bound", "", many(16), nil, ""},
		{"more than the bound", "", many(17), platform.ErrMalformed, "/collections: "},
		{"none", "", "", platform.ErrMalformed, "/collections: "},
		{"no path", "", "{most: 1}", platform.ErrMalformed, "/collections/0/collection: "},
		{"one twice", "", many(1) + ", " + many(1), platform.ErrMalformed, "/collections/1/collection: "},
		{"room for none", "", "{collection: '{system}/PK'}", platform.ErrMalformed, "/collections/0/most: "},
		{"room for too many", "", "{collection: '{system}/PK', most: 17}", platform.ErrMalformed, "/collections/0/most: "},
		{"an answer that is none", "", "{collection: '{system}/PK', most: 1, answer: ok}", platform.ErrMalformed,
			"/collections/0/answer: "},
		{"a Task of no choice", update, "{collection: '{system}/PK', most: 1, answer: task}", platform.ErrMalformed,
			"/collections/0/answer: "},
		{"a Task with no service of them", "", "{collection: '{system}/PK', most: 1, choice: bios.key, answer: task}",
			platform.ErrMalformed, "/collections/0/answer: "},
		{"a choice that the part lacks", "", "{collection: '{system}/PK', most: 1, choice: bios.other}", platform.ErrReference,
			"/collections/0/choice: "},
		{"a choice of a part that the controller does not flash", "", "{collection: '{system}/PK', most: 1, choice: gpu1.key}",
			platform.ErrReference, "/collections/0/choice: "},
		{"a choice that starts true", "", "{collection: '{system}/PK', most: 1, choice: bios.turned}", platform.ErrReference,
			"/collections/0/choice: "},
		{"a choice of a third value", "", "{collection: '{system}/PK', most: 1, choice: bios.three}", platform.ErrReference,
			"/collections/0/choice: "},
	} {
		t.Run(c.name, func(t *testing.T) {
			hw := strings.Replace(choosing(choices, ""),
				"board: baseboard, firmware: [fw]", "board: baseboard, firmware: [fw], choices: "+choices, 1)
			p, err := platform.Load(tree(map[string]string{"hardware.yaml": hw,
				bmcSet: bmcWith("{" + c.others + "certificates: {collections: [" + c.collections + "]}}")}), b1)
			if !errors.Is(err, c.want) || err != nil && !strings.Contains(err.Error(), "/capabilities/certificates"+c.at) {
				t.Fatalf("Load = %v, want %v at %s", err, c.want, c.at)
			}
			if err == nil {
				got := p.Sets["bmc"].Capabilities.Certificates.Collections
				if len(got) != strings.Count(c.collections, "collection:") || got[0].Most == 0 {
					t.Errorf("read %+v, want every collection", got)
				}
			}
		})
	}
}
