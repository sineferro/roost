// SPDX-License-Identifier: BSD-3-Clause

package pci

import (
	"regexp"
	"strconv"
	"strings"
)

var (
	// lspci leaves the domain out where every function is in 0000.
	lspciStart  = regexp.MustCompile(`^((?:[0-9a-f]{4,8}:)?[0-9a-f]{2}:[01][0-9a-f]\.[0-7]) (.+)$`)
	lspciClass  = regexp.MustCompile(`^.*? ?\[([0-9a-f]{4})\]: `)
	lspciDevice = regexp.MustCompile(`\[([0-9a-f]{4}:[0-9a-f]{4})\](?: \(rev ([0-9a-f]{2})\))?` +
		`(?: \(prog-if ([0-9a-f]{2})(?: \[.*\])?\))?$`)
	lspciBus  = regexp.MustCompile(`^primary=[0-9a-f]{2}, secondary=([0-9a-f]{2}), subordinate=[0-9a-f]{2}`)
	lspciID   = regexp.MustCompile(`\[([0-9a-f]{4}:[0-9a-f]{4})\]$`)
	lspciLink = regexp.MustCompile(`(?:^|, )Speed (unknown|[0-9.]+GT/s)(?: \([a-z]+\))?, Width x([0-9]{1,2})(?:,| |$)`)
	// A root port and an endpoint of the root complex are on a root's own bus by what they are.
	lspciOnRoot = regexp.MustCompile(`^\[[0-9a-f]+(?: v[0-9]+)?\] Express (?:\(v[0-9]+\) )?` +
		`(?:Root Port|Root Complex Integrated Endpoint)\b`)
)

// lspciReader reads FormLSPCI: a line for each function, and its details below it, indented by tabs. A detail that the
// model has no place for is passed over, as one that lspci will write tomorrow is.
type lspciReader struct {
	table
	f        *Function // the one whose details are being read
	detailed bool
}

func (r *lspciReader) line(line string) error {
	if detail, ok := strings.CutPrefix(line, "\t"); ok {
		if r.f == nil {
			return ErrMalformed
		}
		r.detailed = true
		return r.detail(detail)
	}
	if r.f != nil && !r.detailed {
		return ErrDetail
	}
	head := lspciStart.FindStringSubmatch(line)
	if head == nil {
		return ErrMalformed
	}
	where := head[1]
	if strings.Count(where, ":") == 1 {
		where = "0000:" + where
	}
	address := text[Address](where)
	if address == nil {
		return ErrMalformed
	}
	class, device := lspciClass.FindStringSubmatch(head[2]), lspciDevice.FindStringSubmatch(head[2])
	if class == nil || device == nil {
		return ErrNumbers
	}
	// With details, lspci writes a revision or a programming interface that is not zero, so one it leaves out is.
	f := Function{Address: *address, ID: text[ID](device[1])}
	if device[2] != allOnes {
		f.Revision = text[Byte](orZero(device[2]))
	}
	if class[1] != allOnes+allOnes && device[3] != allOnes {
		f.Class = text[Class](class[1] + orZero(device[3]))
	}
	if address.Bus == 0 {
		on := address.On()
		f.Root = &on // no bridge can have bus 00 on its far side: there the number says that none is configured
	}
	var err error
	r.f, err = r.add(f)
	r.detailed = false
	return err
}

func (r *lspciReader) end() ([]Function, error) {
	if !r.detailed {
		return nil, ErrDetail
	}
	return r.fs, nil
}

// allOnes is what is read of a function that has dropped off the bus: no fact, though its id and the start of its class may
// be there still, from what the kernel read before.
const allOnes = "ff"

// offBus is what lspci says of a header read so.
const offBus = "!!! Unknown header type 7f"

func orZero(digits string) string {
	if digits == "" {
		return "00"
	}
	return digits
}

// detail reads one line below a function's, whose first tab is cut; a second is before what a capability tells. A fact given
// twice has to be the same.
func (r *lspciReader) detail(line string) error {
	f, ok := r.f, true
	if line == offBus {
		f.Class, f.Revision = nil, nil
		return nil
	}
	key, value, _ := strings.Cut(line, ":")
	value = strings.TrimLeft(value, " \t")
	switch key {
	case "Subsystem":
		m := lspciID.FindStringSubmatch(value)
		if m == nil {
			return ErrNumbers
		}
		ok = same(&f.Subsystem, text[ID](m[1]))
	case "NUMA node":
		n := node(value)
		ok = n != nil && same(&f.NUMA, n)
	case "Bus":
		m := lspciBus.FindStringSubmatch(value)
		ok = m != nil && same(&f.Secondary, text[Byte](m[1]))
	case "Capabilities":
		if on := f.Address.On(); lspciOnRoot.MatchString(value) {
			ok = same(&f.Root, &on)
		}
	case "\tLnkCap":
		l := link(value)
		ok = l != nil && same(&f.MaxLink, l)
	case "\tLnkSta":
		l := link(value)
		ok = l != nil && same(&f.Link, l)
	}
	if !ok {
		return ErrMalformed
	}
	return nil
}

// link is a link as a line of lspci tells it, or nil.
func link(value string) *Link {
	m := lspciLink.FindStringSubmatch(value)
	if m == nil {
		return nil
	}
	l := &Link{}
	l.Width, _ = strconv.Atoi(m[2]) // two digits
	if m[1] == "unknown" || l.Width == 0 {
		return l // a link that is down has no speed, whatever its register holds
	}
	s := text[Speed](m[1])
	if s == nil || l.Width > maxWidth {
		return nil
	}
	l.Speed = *s
	return l
}
