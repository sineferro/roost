// SPDX-License-Identifier: BSD-3-Clause

package scenariofile

import (
	"cmp"
	"encoding/hex"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/sineferro/libhootl/ipmi"
	"github.com/sineferro/libhootl/net/rmcp"
	"github.com/sineferro/roost/format/machinefile"
	"github.com/sineferro/roost/internal/fault"
	"github.com/sineferro/roost/yamlfile"
)

// MaxIPMIData is the most data bytes that a command of an IPMI step or its answer has: a bound of the format's, far past the
// longest message that the commands of the specification have.
const MaxIPMIData = 512

// The most bytes of a user's name and password over IPMI.
const (
	MaxIPMIUser     = 16
	MaxIPMIPassword = 20
)

// defaultSuite is the id of the cipher suite that a session is opened with where the step names none.
const defaultSuite = 17

// privileges are the privilege levels a session may be at, in the order of their numbers, which start at 1.
var privileges = []string{"callback", "user", "operator", "administrator"}

// IPMI is one command over IPMI over LAN, in a session of Login at Level under the cipher Suite. An Expect that its
// login is refused goes with no command.
type IPMI struct {
	Login   IPMILogin `yaml:"login"`
	Level   string    `yaml:"level"`
	Suite   *Num      `yaml:"suite"`
	NetFn   *Num      `yaml:"netFn"`
	Command *Num      `yaml:"command"`
	Data    Doc       `yaml:"data"`
	Expect  *Expect   `yaml:"expect"`
	Save    []Save    `yaml:"save"`
}

// Num is a whole number from zero up, written as yamlfile.Whole has it: any other number is refused at its place before
// the scenario is decoded.
type Num int

// UnmarshalYAML reads a number, and takes no other kind of value.
func (v *Num) UnmarshalYAML(n *yaml.Node) error {
	if tag := n.ShortTag(); tag != "!!int" && tag != "!!float" {
		return errNum
	}
	i, _ := yamlfile.Whole(n)
	*v = Num(i)
	return nil
}

// IPMILogin is a Login, empty where what was written is none, which the check of the scenario refuses by the step.
type IPMILogin struct{ Login }

// UnmarshalYAML reads what a Login is, and takes what is none.
func (l *IPMILogin) UnmarshalYAML(n *yaml.Node) error {
	_ = l.Login.UnmarshalYAML(n) // which leaves it empty then
	return nil
}

// EachIPMI gives f each command over IPMI of the steps, a wait's included, with its step's index and its own place in the
// file. It stops at the first error f returns.
func (s *Scenario) EachIPMI(f func(step int, at string, c *IPMI) error) error {
	for i, st := range s.Steps {
		c, at := st.IPMI, "ipmi"
		if st.Wait != nil {
			c, at = st.Wait.IPMI, "wait/ipmi"
		}
		if c == nil {
			continue
		}
		if err := f(i, fmt.Sprintf("/steps/%d/%s", i, at), c); err != nil {
			return err
		}
	}
	return nil
}

// Privilege is the level of the step's session, an administrator's where it names none.
func (s *IPMI) Privilege() ipmi.Privilege {
	if s.Level == "" {
		return ipmi.PrivilegeAdministrator
	}
	return ipmi.Privilege(slices.Index(privileges, s.Level) + 1) //nolint:gosec // one of four
}

// Cipher is the cipher suite of the step's session, and whether IPMI defines it. That a client computes its algorithms it
// does not say.
func (s *IPMI) Cipher() (rmcp.Suite, bool) {
	id := Num(defaultSuite)
	if s.Suite != nil {
		id = *s.Suite
	}
	if !isByte(id) {
		return rmcp.Suite{}, false
	}
	return rmcp.LookupSuite(uint8(id)) //nolint:gosec // a byte
}

// Refused says whether the step expects that its login is refused.
func (s *IPMI) Refused() bool { return s.Expect != nil && s.Expect.Login != "" }

// Offset is the place in an answer's data that s writes, as decimal does.
func Offset(s string) (int, bool) {
	n, err := strconv.Atoi(s)
	return n, err == nil && n >= 0 && n < MaxIPMIData && strconv.Itoa(n) == s
}

// FillBytes is the bytes that s writes in hexadecimal with each placeholder put the text of its value in. A value is whole
// bytes written so too: a number is none, whose digits would be read as hexadecimal ones.
func FillBytes(s string, lookup func(name string) ([]byte, bool)) ([]byte, bool) {
	text, ok := FillText(s, func(name string) ([]byte, bool) {
		raw, ok := lookup(name)
		return raw, ok && len(raw) > 0 && raw[0] == '"' && isHex(asText(raw))
	})
	if !ok {
		return nil, false
	}
	b, err := hex.DecodeString(text)
	return b, err == nil
}

func isHex(s string) bool {
	_, err := hex.DecodeString(s)
	return err == nil
}

func isByte(n Num) bool { return n >= 0 && n <= 0xff }

// ipmi checks a step that sends a command over IPMI.
func (c *checker) ipmi(s *IPMI) error {
	if err := c.ipmiLogin(s); err != nil {
		return err
	}
	e := s.Expect
	if s.Refused() {
		return cmp.Or(refuse(s.NetFn != nil || s.Command != nil || s.Data.Set || len(s.Save) > 0, "",
			"a login refused beside a command"),
			c.within(e, cmp.Or(refuse(e.Login != "refused", "/login", "a login expected to be other than refused"),
				refuse(e.checks() > 1, "", "a login refused beside another check"))))
	}
	if err := cmp.Or(c.ipmiCommand(s), c.expect(e, ofIPMI, false), c.saves(s.Save, ofIPMI)); err != nil {
		return err
	}
	most := Num(MaxIPMIData)
	if e != nil && e.Length != nil {
		most = *e.Length
	}
	if err := fault.Each("save", s.Save, func(sv Save) error {
		at, _ := Offset(sv.At)
		least := Num(1)
		if sv.Length != nil {
			least = *sv.Length
		}
		return refuse(least > most || Num(at) > most-least, "", "a save of bytes past the end of the answer")
	}); err != nil {
		return err
	}
	c.keep(s.Save)
	return nil
}

func (c *checker) ipmiLogin(s *IPMI) error {
	_, defined := s.Cipher()
	l := s.Login
	over := func(s string, most int) bool { return !strings.Contains(s, "{") && len(s) > most }
	return cmp.Or(refuse(!slices.Contains(c.s.Needs, machinefile.NeedIPMI), "",
		"an ipmi command in a scenario that does not need ipmi"), fault.Under(l.whole(), "login"),
		refuse(over(l.User, MaxIPMIUser), "/login/user", "a user over 16 bytes"),
		refuse(over(l.Password, MaxIPMIPassword), "/login/password", "a password over 20 bytes"),
		refuse(s.Level != "" && !slices.Contains(privileges, s.Level), "/level",
			"a level that is none of callback, user, operator and administrator"),
		refuse(!defined, "/suite", "a cipher suite that IPMI does not define"), fault.Under(c.login(l.Login), "login"))
}

func (c *checker) ipmiCommand(s *IPMI) error {
	switch {
	case s.NetFn == nil || !isByte(*s.NetFn) || !ipmi.IsRequest(uint8(*s.NetFn)): //nolint:gosec // a byte
		return bad("/netFn", "a netFn that no request has: it is even, and 0x00 to 0x3e")
	case s.Command == nil || !isByte(*s.Command):
		return bad("/command", "a command outside 0x00 to 0xff")
	case !s.Data.Set:
		return nil
	}
	n, err := c.bytes(s.Data.V)
	return fault.Under(cmp.Or(err, refuse(n > MaxIPMIData, "", "data over 512 bytes")), "data")
}

// bytes checks a value that is bytes in hexadecimal, and gives how many it has beside those of its placeholders.
func (c *checker) bytes(v any) (int, error) {
	s, ok := v.(string)
	b, err := hex.DecodeString(braced.ReplaceAllString(s, ""))
	if !ok || err != nil || s == "" {
		return 0, bad("", "bytes that are not a text of hexadecimal digits, two for each")
	}
	if err := c.tmpl(s, false, false); err != nil {
		return 0, err
	}
	for _, m := range braced.FindAllStringSubmatch(s, -1) {
		if !strings.HasPrefix(m[1], "$") && !c.fillsBytes(m[1]) {
			return 0, bad("", "a placeholder in bytes whose value is not a text of hexadecimal digits, two for each")
		}
	}
	return len(b), nil
}

// fillsBytes says whether name is a parameter that is whole bytes on every machine. A role and the root are paths.
func (c *checker) fillsBytes(name string) bool {
	of := func(p Param) bool {
		s, text := p.Scalar.(string)
		return text && isHex(s)
	}
	for _, o := range c.s.Machines {
		if p, ok := o.With[name]; ok && !of(p) {
			return false
		}
	}
	return of(c.s.With[name])
}

// bytesExpect checks what the answer of a command over IPMI must be.
func (c *checker) bytesExpect(e *Expect) error {
	most := Num(MaxIPMIData)
	switch {
	case e.Code != nil && !isByte(*e.Code):
		return bad("/code", "a completion code outside 0x00 to 0xff")
	case e.Length != nil && *e.Length > most:
		return bad("/length", "a length outside 0 to 512")
	case e.Length != nil:
		most = *e.Length
	}
	return fault.Values("at", e.At, func(at string, t Test) error {
		offset, ok := Offset(at)
		if !ok {
			return bad("", noOffset)
		}
		n, err := c.byteTest(t)
		return cmp.Or(err, refuse(Num(offset+max(n, 1)) > most, "", "a test of bytes past the end of the answer"))
	})
}

const noOffset = "an offset that is no whole number from 0 to 511"

// byteTest checks a test of bytes, and gives how many it is sure to take.
func (c *checker) byteTest(t Test) (int, error) {
	mask, err := hex.DecodeString(t.Mask)
	if err != nil {
		return 0, bad("/mask", "bytes that are not a text of hexadecimal digits, two for each")
	}
	most := len(mask)
	value := func(o Operand) error {
		n, err := c.bytes(o.V)
		s, _ := o.V.(string)
		most = max(most, n)
		return cmp.Or(err, refuse(len(mask) > 0 && n != len(mask) && (n > len(mask) || !strings.Contains(s, "{")), "",
			"bytes of another length than their mask"))
	}
	switch t.Op {
	case "same":
		err = c.same(t.Name)
	case "equal":
		err = value(t.Value)
	case "not":
		err = fault.Under(value(t.Value), "not")
	case "oneOf":
		err = cmp.Or(oneOf(t.Values), fault.Each("oneOf", t.Values, value))
	default:
		err = bad("", "a test that bytes do not have")
	}
	return most, err
}

// ofBytes refuses a save that is not of bytes an answer can hold.
func (sv Save) ofBytes() error {
	_, ok := Offset(sv.At)
	return cmp.Or(refuse(sv.Header != "", "/header", "a key that a save of bytes does not take"),
		refuse(sv.Answer, "/answer", "a key that a save of bytes does not take"), refuse(!ok, "/at", noOffset),
		refuse(sv.Length != nil && *sv.Length == 0, "/length", "a save of no bytes"))
}
