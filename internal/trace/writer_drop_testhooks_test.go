// SPDX-License-Identifier: BSD-3-Clause

//go:build testhooks

package trace_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/sineferro/libhootl/testing/await"
	"github.com/sineferro/roost/internal/trace"
)

// TestDropWhileStoring pins that a sidecar dropped while the disk takes a chunk of it gives that chunk's share of the bytes
// not yet written back, so that no number of such drops leaves a later body without room.
func TestDropWhileStoring(t *testing.T) {
	const chunk, drops = 8 << 20, 16 // all the bytes a trace may have unwritten
	w := create(t, newDir(t))
	held, gate := make(chan struct{}), make(chan struct{})
	trace.OnWrite(func(file string, n int) (int, error) {
		if strings.HasSuffix(file, ".req") {
			held <- struct{}{}
			<-gate
		}
		return n, nil
	})
	t.Cleanup(func() { trace.OnWrite(nil) })
	data := make([]byte, chunk)
	for i := 1; i <= drops; i++ {
		s, err := w.Sidecar(fmt.Sprintf("bodies/%d.req", i), chunk)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = s.Write(data)
		await.Within(t, held, "the write of a chunk")
		// One Drop waits for the write; the other returns at once, as the sidecar is dropped by then.
		dropped := make(chan struct{}, 2)
		for range 2 {
			go func() { s.Drop(); dropped <- struct{}{} }()
		}
		await.Within(t, dropped, "a sidecar marked dropped")
		gate <- struct{}{}
		await.Within(t, dropped, "the sidecar dropped")
	}
	s, err := w.Sidecar("bodies/99.resp", chunk)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = s.Write(data)
	if b, err := s.Close(); err != nil || b.Stored != chunk {
		t.Errorf("after %d drops a body of %d bytes stored %d (%v), want all of it", drops, chunk, b.Stored, err)
	}
	if err := w.Close(); err != nil {
		t.Error(err)
	}
}
