// SPDX-License-Identifier: BSD-3-Clause

package capdir

import (
	"errors"
	"fmt"

	"github.com/sineferro/roost/internal/atrest"
)

const (
	// DefaultTotal is the most bytes a capture directory's files and bodies total for a reader that holds them,
	// unless its operator raises it.
	DefaultTotal = 4 << 30
	// DefaultBody is the most bytes such a reader holds of one body, the capture tool's default largest body,
	// whatever capture.json records past it, unless its operator raises it.
	DefaultBody = 64 << 20
)

// The bounds of a capture directory the capture tool does not set itself: its lines past any request limit, the
// headers of one list of one line and of every line, one header's bytes, volatile.json's bytes, the share of the
// total the decoded lines may hold, and the lines of links.jsonl.
const (
	maxCaptureLines = 1 << 20
	maxLineHeaders  = 4096
	maxListHeaders  = 1 << 21
	// A header is one wire line of at most 64 KiB, each byte of it written as at most four.
	maxHeader   = 4 * 64 << 10
	maxVolatile = 16 << 20
	heldShare   = 16
	// Four runs at the capture tool's default link limit.
	maxCaptureLinks = 1 << 21
)

// CaptureBounds bound a capture directory whose capture.json records c by what the capture tool writes under c's
// limits, its files and bodies to total bytes in all, and what its lines hold once decoded to a sixteenth of that.
// capture.json is the directory's own word, so each bound has a ceiling of its own.
func CaptureBounds(c Capture, total int64) Bounds {
	lines := maxCaptureLines
	if n := c.Limits.MaxRequests; n > 0 {
		// Past its request limit a run writes only session DELETEs: its logout, a relogin's, and one for each earlier
		// run's session.
		runs := max(1, len(c.Runs))
		lines = min(n+runs*(runs+2), maxCaptureLines)
	}
	return Bounds{Bytes: total, Lines: lines, Headers: maxLineHeaders, Header: maxHeader, AllHeaders: 2 * maxListHeaders,
		ListHeaders: maxListHeaders, Volatile: maxVolatile, Held: total / heldShare, Links: maxCaptureLinks}
}

// BodyLimit is the most bytes one body of a directory recording c holds: the limit c records, if any, but no more
// than ceiling.
func BodyLimit(c Capture, ceiling int64) int64 {
	if n := c.Limits.MaxBody; n > 0 {
		return min(n, ceiling)
	}
	return ceiling
}

// Bounds bound what OpenRoot reads beyond Open's own limits. Bytes is the most every file and body read may total;
// a zero count is no bound. A line's request and response headers are each held to Headers, every header of either to
// Header, and both count toward AllHeaders.
type Bounds struct {
	Bytes      int64
	Lines      int // of requests.jsonl
	Headers    int // the request headers, or the response headers, of one line
	Header     int // the bytes of one header's name and value
	AllHeaders int // the request and response headers of every line together
	// ListHeaders bounds the request headers of every line together, and their response headers apart.
	ListHeaders int
	Volatile    int64 // the bytes of volatile.json; what its entries decode to is bounded apart
	// Held bounds what the lines of requests.jsonl hold once decoded: each its bytes, lineCost, and headerCost a
	// header.
	Held  int64
	Links int // the lines of links.jsonl EachLink reads
}

// A decoded line is a Request of about 250 bytes and each header a pair of strings of 32, held twice over while the
// slice of them grows.
const (
	lineCost   = 512
	headerCost = 64
)

// MaxLinkFile is the most bytes Open reads of links.jsonl or volatile.json: a run bounds both by its link
// limits, which have no ceiling of their own, so this is a ceiling no run near its defaults reaches.
const MaxLinkFile = 1 << 30

// MaxBody is the most bytes of one body Open's directory reads, the ceiling of a run's --max-body.
const MaxBody = 1 << 30

// MaxLine is the most bytes of one line of requests.jsonl, its newline included.
const MaxLine = 1 << 20

// MaxLines is the most bytes of requests.jsonl Check reads, so the lines a resume holds stay bounded
// whatever their count.
const MaxLines = 256 << 20

// ErrLong is a line refused because it is over MaxLine bytes.
var ErrLong = fmt.Errorf("its line is over %d bytes", MaxLine)

// ErrHeader is a header the writer refuses because it is longer than a reader of a capture directory takes.
var ErrHeader = fmt.Errorf("a header is over %d bytes", maxHeader)

// ErrLimit is the refusal of a file, a line or a body past its bound, or of a read past its byte budget.
var ErrLimit = atrest.ErrLimit

// ErrFull is a line refused because requests.jsonl would pass MaxLines with it.
var ErrFull = errors.New("capdir: requests.jsonl would pass its bound")
