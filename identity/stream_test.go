// SPDX-License-Identifier: BSD-3-Clause

package identity

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/binary"
	"strings"
	"testing"
)

// A stream is the keyed hash of the message with the number of each block. To hash a long message again for each block would take
// minutes here.
func TestStreamOfLongMessage(t *testing.T) {
	key, long := []byte("rv key"), strings.Repeat("a7", 4<<20)
	s := newStream(key, 0, "serial", long)
	got := s.bytes(3 * sha256.Size)
	var want []byte
	for i := range uint32(3) {
		h := hmac.New(sha256.New, key)
		h.Write(binary.BigEndian.AppendUint32(Message("serial", long), i))
		want = h.Sum(want)
	}
	if !bytes.Equal(got, want) {
		t.Error("the stream's blocks are not the hashes of the message and their number")
	}
	s.fillHex(make([]byte, len(long)))
}
