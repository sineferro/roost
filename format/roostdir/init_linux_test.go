// SPDX-License-Identifier: BSD-3-Clause

package roostdir_test

import (
	"slices"
	"strings"
	"testing"
	"unsafe"

	"golang.org/x/sys/unix"

	"github.com/sineferro/roost/format/roostdir"
	"github.com/sineferro/roost/testing/testkit"
)

// A run cut short leaves no directory that git would add a capture from, and none that reads as a roost.
func TestInitOrder(t *testing.T) {
	dir := t.TempDir()
	fd, err := unix.InotifyInit1(unix.IN_NONBLOCK | unix.IN_CLOEXEC)
	testkit.Must(t, err)
	defer unix.Close(fd)
	_, err = unix.InotifyAddWatch(fd, dir, unix.IN_CREATE)
	testkit.Must(t, err)
	testkit.Must(t, roostdir.Init(dir))
	buf := make([]byte, 4<<10)
	n, err := unix.Read(fd, buf)
	testkit.Must(t, err)
	var made []string
	for buf = buf[:n]; len(buf) > 0; {
		e := (*unix.InotifyEvent)(unsafe.Pointer(&buf[0]))
		name := buf[unix.SizeofInotifyEvent : unix.SizeofInotifyEvent+int(e.Len)]
		made = append(made, strings.TrimRight(string(name), "\x00"))
		buf = buf[unix.SizeofInotifyEvent+int(e.Len):]
	}
	if want := []string{".gitignore", "families", "platforms", "roost.yaml"}; !slices.Equal(made, want) {
		t.Errorf("init made %q, want %q: the ignore file first and the marker last", made, want)
	}
}
