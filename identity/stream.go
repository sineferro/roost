// SPDX-License-Identifier: BSD-3-Clause

package identity

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/binary"
	"hash"
	"strconv"
)

const hexDigit = "0123456789abcdef"

type stream struct {
	head  hash.Cloner // the keyed hash with the message written, so that a long one is hashed once and not for each block
	block uint32
	buf   []byte
	pos   int
}

// newStream is the draw stream of fields, the n-th redraw. Each field is written as its length in decimal, a
// colon and its bytes, so no two lists of fields share a message.
func newStream(key []byte, n int, fields ...string) *stream {
	if n > 0 {
		fields = append(fields, strconv.Itoa(n))
	}
	h := hmac.New(sha256.New, key).(hash.Cloner) // as all hashes of the standard library are
	h.Write(Message(fields...))
	return &stream{head: h}
}

// Message is fields length-prefixed, the form every keyed hash here takes.
func Message(fields ...string) []byte {
	var m []byte
	for _, f := range fields {
		m = strconv.AppendInt(m, int64(len(f)), 10)
		m = append(append(m, ':'), f...)
	}
	return m
}

func (s *stream) next() byte {
	if s.pos == len(s.buf) {
		h, err := s.head.Clone()
		if err != nil {
			panic("identity: " + err.Error())
		}
		var i [4]byte
		binary.BigEndian.PutUint32(i[:], s.block)
		h.Write(i[:])
		s.block++
		s.buf, s.pos = h.Sum(s.buf[:0]), 0
	}
	b := s.buf[s.pos]
	s.pos++
	return b
}

// intn is a draw from 0 to k-1 by rejection sampling, so every value is as likely as another.
func (s *stream) intn(k byte) byte {
	limit := 256 - 256%int(k)
	for {
		if b := s.next(); int(b) < limit {
			return b % k
		}
	}
}

func hexVal(c byte) byte {
	if c >= 'a' {
		return c - 'a' + 10
	}
	return c - '0'
}

func (s *stream) bytes(n int) []byte {
	b := make([]byte, n)
	for i := range b {
		b[i] = s.next()
	}
	return b
}

// fillHex draws each byte of b as a hex digit.
func (s *stream) fillHex(b []byte) {
	for i := range b {
		b[i] = hexDigit[s.intn(16)]
	}
}
