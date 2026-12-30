// SPDX-License-Identifier: BSD-3-Clause

package yamlfile_test

import (
	"os"
	"testing"

	"github.com/sineferro/roost/yamlfile"
)

func BenchmarkMost(b *testing.B) {
	data, err := os.ReadFile("../testing/roost/machines/relay.yaml")
	if err != nil {
		b.Fatal(err)
	}
	b.SetBytes(int64(len(data)))
	for b.Loop() {
		yamlfile.Most(data)
	}
}
