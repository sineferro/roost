// SPDX-License-Identifier: BSD-3-Clause

package e2e_test

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sineferro/roost/program/config"
	"github.com/sineferro/roost/program/exit"
)

// benchBody is a page of n log entries, each made by entry.
func benchBody(n int, entry func(i int) string) served {
	members := make([]string, n)
	for i := range members {
		members[i] = entry(i)
	}
	return jsonAt("/redfish/v1/Managers/1/LogServices/Log1/Entries", `{"Members": [`+strings.Join(members, ",")+`]}`)
}

// BenchmarkSanitize sanitizes captures whose logs hold plain messages, hex dumps, lists of bytes and serial numbers.
func BenchmarkSanitize(b *testing.B) {
	const n = 10000
	dump := func(i int) string { return strings.TrimSpace(strings.Repeat(fmt.Sprintf("%02x a7 3f 00 ", i%256), 16)) }
	units := func(n int) served {
		return benchBody(n, func(i int) string { return fmt.Sprintf(`{"Id": "%d", "SerialNumber": "RVB%07dX"}`, i, i*7919) })
	}
	for name, body := range map[string]served{
		"messages": benchBody(n, func(i int) string {
			return fmt.Sprintf(`{"Id": "%d", "Message": "Fan %d of the tray went from %d to %d RPM, key: value"}`, i, i%8, i, i+7)
		}),
		"dumps": benchBody(n, func(i int) string { return fmt.Sprintf(`{"Id": "%d", "Raw": "%s"}`, i, dump(i)) }),
		"bytes": benchBody(n, func(i int) string {
			return fmt.Sprintf(`{"Id": "%d", "Raw": [%d%s]}`, i, i%256, strings.Repeat(", 167, 63, 0", 16))
		}),
		"units": units(n),
	} {
		b.Run(name, func(b *testing.B) {
			// Of the log's page alone nothing would be known to look for.
			in := small(b, nil, jsonAt("/redfish/v1/AccountService/Accounts/1", `{"Password": "rv-Pass-4471"}`),
				jsonAt(sys, `{"SerialNumber": "RVB2K9Q7741"}`), body)
			key := filepath.Join(b.TempDir(), "key")
			if err := os.WriteFile(key, testKey, 0o600); err != nil {
				b.Fatal(err)
			}
			b.SetBytes(int64(len(body.body)))
			b.ReportAllocs()
			for b.Loop() {
				err := invoked(b.Context(), config.Env{Stdout: io.Discard, Stderr: io.Discard}, "--in", in, "--out",
					filepath.Join(b.TempDir(), "out"), "--key", key)
				if code := exit.Code(err); code > 1 {
					b.Fatal(err)
				}
			}
		})
	}
}
