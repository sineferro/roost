// SPDX-License-Identifier: BSD-3-Clause

package profile

import (
	"crypto/sha256"
	"math"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/sineferro/libhootl/encoding/jsondoc"
	"github.com/sineferro/libhootl/net/wire"
	"github.com/sineferro/roost/format/naming"
	"github.com/sineferro/roost/internal/fault"
)

// maxBody is the most bytes of a page or body a profile holds.
const maxBody = 64 << 10

// maxInvalid bounds the value a report entry whose quantity cannot be read is written with.
const maxInvalid = 64

// The most controllers a profile relays, and member forms one controller gives.
const maxRelays, maxMembers = 16, 256

// typeName is a resource type's name, as a body's @odata.type gives it without its namespace's version.
var typeName = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9]{0,127}$`)

// statusWord is a word a Status's State or Health is written as.
var statusWord = regexp.MustCompile(`^[A-Za-z]{1,64}$`)

// invalid is the refusal of a family for says, which opens with the place where it has one.
func invalid(says string) error { return fault.New(ErrInvalid, says) }

// check refuses a profile the node could not serve, holding it to what the controller takes of its sessions and to what
// each kind of value may hold.
func (p Profile) check() error {
	if len(p.Relays) > maxRelays {
		return invalid("/relays: more relayed controllers or member forms than allowed")
	}
	if len(p.Errors.Members) > maxMembers {
		return invalid("/errors/members: more relayed controllers or member forms than allowed")
	}
	if err := memberTypes(p.Errors); err != nil {
		return err
	}
	if err := fault.Values("relays", p.Relays, func(id string, r Relay) error {
		if !naming.Valid(id) || len(r.Errors.Members) > maxMembers {
			return invalid("a relayed controller not named by an id, or more member forms than allowed")
		}
		return memberTypes(r.Errors)
	}); err != nil {
		return err
	}
	if err := eachValue(reflect.ValueOf(p), "", func(at string, from From, held any) error {
		return fault.Below(checkValue(from, held), at)
	}); err != nil {
		return err
	}
	l, s := p.Listener, p.Sessions
	switch {
	case l.Conns.From != "" && l.Conns.V == 0:
		return invalid("/listener/conns/value: a connection cap written as zero")
	case s.Unauthorized.V.Status/100 != 4:
		return invalid("/sessions/unauthorized/value/status: an unauthorised answer that is not a client error")
	case s.Logout.V.Status/100 != 2:
		return invalid("/sessions/logout/value/status: a logout that is not a success")
	case s.Cap.V <= 0:
		return invalid("/sessions/cap/value: a session cap or timeout that is not over zero")
	case s.Timeout.V <= 0:
		return invalid("/sessions/timeout/value: a session cap or timeout that is not over zero")
	case s.Session.V.Type == "" || s.Session.V.Name == "":
		return invalid("/sessions/session/value: a session resource without its type and name")
	}
	// Only the session not-found answer may be none, which answers it as any path not found.
	for _, a := range []struct {
		key    string
		status int
	}{{"loginRefused", s.LoginRefused.V.Status}, {"full", s.Full.V.Status}, {"malformed", s.Malformed.V.Status},
		{"forbidden", s.Forbidden.V.Status}} {
		if a.status == 0 {
			return invalid("/sessions/" + a.key + "/value/status: " + badStatus)
		}
	}
	if _, err := jsondoc.Members([]byte(s.Collection.V)); err != nil {
		return invalid("/sessions/collection/value: a session collection that is not one JSON object")
	}
	return fault.Below(s.Token.V.check(), "/sessions/token/value")
}

func memberTypes(e Errors) error {
	return fault.Values("errors/members", e.Members, func(name string, _ Value[Form]) error {
		if !typeName.MatchString(name) {
			return invalid("a member form not keyed by a collection type")
		}
		return nil
	})
}

// Messages gives f each message id that p answers with, with its place in p.
func (p Profile) Messages(f func(at, id string)) {
	_ = eachValue(reflect.ValueOf(p), "", func(at string, _ From, held any) error {
		var r Refusal
		switch v := held.(type) {
		case Refusal:
			r = v
		case Rule:
			at, r = at+"/refusal", v.Refusal
		case Expansion:
			at, r = at+"/refusal", v.Refusal
		}
		if r.Message != "" {
			f(at+"/messageId", r.Message)
		}
		return nil
	})
	if id := p.Errors.NotAllowed.V; id != "" {
		f("/errors/notAllowedMessageId/value", id)
	}
}

// eachValue gives do each value that v holds, a part of a profile at at, in order of its keys: all but those of IPMI, which
// checks its own. It stops at the first error.
func eachValue(v reflect.Value, at string, do func(at string, from From, held any) error) error {
	if value, ok := v.Interface().(sourcedValue); ok {
		from, held := value.origin()
		return do(at+"/value", from, held)
	}
	switch v.Kind() {
	case reflect.Map:
		keys := v.MapKeys()
		slices.SortFunc(keys, func(a, b reflect.Value) int { return strings.Compare(keyText(a), keyText(b)) })
		for _, k := range keys {
			at := at + "/" + fault.Key(keyText(k))
			if s, ok := k.Interface().(Surface); ok && s == Report && v.Type().Elem() == reflect.TypeFor[Value[Invalid]]() {
				return invalid(at + ": an invalid form for the reports, or a status word that is not one")
			}
			if err := eachValue(v.MapIndex(k), at, do); err != nil {
				return err
			}
		}
	case reflect.Struct:
		for i := range v.NumField() {
			key, _, _ := strings.Cut(v.Type().Field(i).Tag.Get("yaml"), ",")
			if v.Type().Field(i).Type == ipmiType {
				continue
			}
			if err := eachValue(v.Field(i), at+"/"+key, do); err != nil {
				return err
			}
		}
	}
	return nil
}

// badStatus and badHeader are how a status that is not final and a header that would break the head are refused.
const (
	badStatus = "a status outside 200 to 599"
	badHeader = "a header that is not a name and a value on one line"
)

func checkValue(from From, held any) error {
	switch v := held.(type) {
	case time.Duration:
		if outOfBounds(Value[time.Duration]{v, from}) {
			return invalid(badDuration)
		}
	case string:
		if len(v) > maxBody {
			return invalid("a page or body over 64 KiB")
		}
	case Refusal:
		return v.check()
	case Rule:
		return fault.Below(v.Refusal.check(), "/refusal")
	case Expansion:
		return fault.Below(v.Refusal.check(), "/refusal")
	case Answer:
		return v.check()
	case [][]string:
		return checkHead(v)
	case ETag:
		return v.check()
	case Invalid:
		for _, w := range [][2]string{{"/state", v.State}, {"/health", v.Health}} {
			if w[1] != "" && !statusWord.MatchString(w[1]) {
				return invalid(w[0] + ": an invalid form for the reports, or a status word that is not one")
			}
		}
	case EntryForms:
		return v.check()
	}
	return nil
}

func (r Refusal) check() error {
	switch {
	case r.Status != 0 && !final(r.Status):
		return invalid("/status: " + badStatus)
	case !wire.Writable("Location", r.Location):
		return invalid("/location: " + badHeader)
	}
	return nil
}

func (a Answer) check() error {
	if a.Status == 0 && len(a.Headers) == 0 && a.Body == "" {
		return nil
	}
	if !final(a.Status) {
		return invalid("/status: " + badStatus)
	}
	for i, h := range a.Headers {
		if !headerOK(h) {
			return invalid("/headers/" + strconv.Itoa(i) + ": " + badHeader)
		}
	}
	if len(a.Body) > maxBody {
		return invalid("/body: a page or body over 64 KiB")
	}
	return nil
}

// check refuses a tag's digits past those of its digest, and a seeded tag that is kept or has none; one not seeded has none
// where the controller drops the tag.
func (e ETag) check() error {
	switch {
	case e.Seeded && e.Kept:
		return invalid("/kept: a tag that is both seeded and kept")
	case e.Digits < 0 || e.Digits > 2*sha256.Size:
		return invalid("/digits: a tag of over 64 digits, or of fewer than none")
	case e.Seeded && e.Digits == 0:
		return invalid("/digits: a seeded tag of no digits")
	}
	return nil
}

func (f EntryForms) check() error {
	switch {
	case len(f.Invalid) > maxInvalid || strings.ContainsFunc(f.Invalid, func(r rune) bool { return r < ' ' || r > '~' }):
		return invalid("/invalid: a report entry's invalid value that is not printable text of at most 64 bytes")
	case f.Stale != "" && !pointer(f.Stale):
		return invalid("/stale: a report entry's stale mark that is no pointer")
	case f.Stale == "/MetricValue":
		return invalid("/stale: a report entry's stale mark at its value")
	}
	return nil
}

// badDuration is how a duration that is outOfBounds is refused.
const badDuration = "a duration not over zero and at most a day"

// outOfBounds says whether a duration is given and is none a node can wait.
func outOfBounds(d Value[time.Duration]) bool {
	return (d.From != "" || d.V != 0) && (d.V <= 0 || d.V > 24*time.Hour)
}

// maxHead is the most headers an error head holds.
const maxHead = 64

// FramedHeaders are the headers an error head may not state: the node frames the answer itself, and an error answer
// names no one resource.
var FramedHeaders = map[string]bool{"transfer-encoding": true, "etag": true, "allow": true, "link": true}

// checkHead refuses an error head of more than maxHead headers, one that is not a name and a value on one line, and
// one FramedHeaders names.
func checkHead(head [][]string) error {
	if len(head) > maxHead {
		return invalid("an error head of over 64 headers, or with one the node frames or that names one resource")
	}
	for i, h := range head {
		if !headerOK(h) {
			return invalid("/" + strconv.Itoa(i) + ": " + badHeader)
		}
		if FramedHeaders[strings.ToLower(h[0])] {
			return invalid("/" + strconv.Itoa(i) +
				": an error head of over 64 headers, or with one the node frames or that names one resource")
		}
	}
	return nil
}

// headerOK says whether h is the name and the value of a header, on one line.
func headerOK(h []string) bool {
	return len(h) == 2 && wire.Writable(h[0], h[1])
}

// final reports whether n is a final HTTP status.
func final(n int) bool { return n >= 200 && n <= 599 }

// check refuses a token alphabet that is not distinct printable ASCII, and a token of under 96 bits, which a client
// could guess, or over 256.
func (t Token) check() error {
	seen := map[rune]bool{}
	for _, c := range t.Alphabet {
		if c < '!' || c > '~' || seen[c] {
			return invalid("/alphabet: a token alphabet that is not distinct printable characters")
		}
		seen[c] = true
	}
	if bits := float64(t.Length) * math.Log2(float64(len(seen))); len(seen) < 2 || bits < 96 || bits > 256 {
		return invalid("a token of under 96 or over 256 bits")
	}
	return nil
}
