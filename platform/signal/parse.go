// SPDX-License-Identifier: BSD-3-Clause

package signal

import (
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/sineferro/roost/internal/fault"
)

const (
	// Unit is one, as a value is held: in millionths.
	Unit = 1_000_000
	// Max is the largest a number can be written, in millionths.
	Max = 999_999_999_999_999
	// MaxExponent is the furthest from zero the exponent of a signal fixed in exponent form can be: past what a float64
	// holds, and short enough to write out as a plain decimal.
	MaxExponent = 400

	maxDefinition = 256
	maxDepth      = 8
	maxArgs       = 8
)

// The functions a definition calls.
const (
	Sum     = "sum"
	Noise   = "noise"
	On      = "on"
	Counter = "counter"
)

// noExponent refuses a number in exponent form where none can be.
const noExponent = "a number in exponent form is a whole definition, within its bounds, that no signal reads"

var (
	name = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_-]*(\.[A-Za-z0-9_-]+)*$`)
	// exponential is a number with an exponent, whatever its bounds.
	exponential = regexp.MustCompile(`^-?[0-9]+(?:\.[0-9]+)?[eE]`)
	exponent    = regexp.MustCompile(`^-?[1-9](?:\.[0-9]{1,16})?[eE]([+-]?[0-9]{1,3})$`)
)

// Expr is one term of a definition.
type Expr struct {
	Fn    string // the function called, "" for a number or a name
	Ref   string // the signal named, or the region of On
	At    int    // the place in the graph of the signal named
	Value int64  // a number, or the amplitude of Noise, in millionths
	Scale int    // the most decimals of what it is made from
	Args  []*Expr
}

// Fixed is the text a signal defined as def always reads, and whether def is one fixed in exponent form.
func Fixed(def string) (string, bool) {
	text := strings.Trim(def, " \t")
	m := exponent.FindStringSubmatch(text)
	if m == nil {
		return "", false
	}
	n, err := strconv.Atoi(m[1])
	if err != nil || n < -MaxExponent || n > MaxExponent || n == 0 && m[1][0] == '-' {
		return "", false
	}
	return text, true
}

// Number is the plain number that text is, in millionths, with its count of decimals, and whether it is one.
func Number(text string) (value int64, scale int, ok bool) {
	p := parser{src: text}
	n, err := p.number()
	if err != nil || p.pos != len(text) {
		return 0, 0, false
	}
	return n.Value, n.Scale, true
}

type parser struct {
	src     string
	pos     int
	names   []string // the signals named
	regions []string
	noises  int
}

func refuse(why string) error { return &fault.Error{Kind: ErrDefinition, Why: why} }

// parse is the signal that the definition def makes, its inputs still names.
func parse(def string) (*Signal, []string, error) {
	if len(def) > maxDefinition {
		return nil, nil, refuse("a definition too long")
	}
	if text, ok := Fixed(def); ok {
		return &Signal{Expr: &Expr{}, Fixed: text}, nil, nil
	}
	p := parser{src: def}
	n, err := p.expr(0)
	if err != nil {
		return nil, nil, err
	}
	if p.space(); p.pos != len(p.src) {
		return nil, nil, refuse("text after the expression")
	}
	return &Signal{Expr: n, Regions: set(p.regions)}, set(p.names), nil
}

// set is words sorted, each once.
func set(words []string) []string {
	slices.Sort(words)
	return slices.Compact(words)
}

func (p *parser) space() {
	for p.pos < len(p.src) && (p.src[p.pos] == ' ' || p.src[p.pos] == '\t') {
		p.pos++
	}
}

func (p *parser) expr(depth int) (*Expr, error) {
	p.space()
	if p.pos == len(p.src) {
		return nil, refuse("an expression missing")
	}
	if c := p.src[p.pos]; c == '-' || c >= '0' && c <= '9' {
		if exponential.MatchString(p.src[p.pos:]) {
			return nil, refuse(noExponent)
		}
		return p.number()
	}
	word, err := p.name()
	if err != nil {
		return nil, err
	}
	if p.space(); p.pos == len(p.src) || p.src[p.pos] != '(' {
		p.names = append(p.names, word)
		return &Expr{Ref: word}, nil
	}
	if word != Sum && word != Noise && word != On && word != Counter {
		return nil, refuse("an unknown function")
	}
	if word == Counter && depth > 0 {
		return nil, refuse("a counter within a definition")
	}
	if depth == maxDepth {
		return nil, refuse("calls nested too deep")
	}
	p.pos++
	n := &Expr{Fn: word}
	if word == On {
		if err := p.region(n); err != nil {
			return nil, err
		}
	}
	for {
		a, err := p.expr(depth + 1)
		if err != nil {
			return nil, err
		}
		if n.Args = append(n.Args, a); len(n.Args) > maxArgs {
			return nil, refuse("too many arguments")
		}
		p.space()
		if p.pos == len(p.src) {
			return nil, refuse("a call not closed")
		}
		if c := p.src[p.pos]; c == ')' {
			p.pos++
			break
		} else if c != ',' {
			return nil, refuse("a call not closed")
		}
		p.pos++
	}
	switch {
	case word == Noise:
		return n, p.noise(n)
	case word == On && len(n.Args) != 2:
		return nil, refuse("on takes a region and two values")
	case word == Counter && len(n.Args) != 1:
		return nil, refuse("counter takes one rate")
	}
	return n, nil
}

func (p *parser) name() (string, error) {
	p.space()
	start := p.pos
	for p.pos < len(p.src) && (strings.IndexByte(".-_", p.src[p.pos]) >= 0 || alnum(p.src[p.pos])) {
		p.pos++
	}
	if word := p.src[start:p.pos]; name.MatchString(word) {
		return word, nil
	}
	return "", refuse("a name that is not one")
}

func (p *parser) region(n *Expr) error {
	r, err := p.name()
	if err != nil {
		return err
	}
	if p.space(); p.pos == len(p.src) || p.src[p.pos] != ',' {
		return refuse("on takes a region and two values")
	}
	p.pos++
	n.Ref, p.regions = r, append(p.regions, r)
	return nil
}

func (p *parser) noise(n *Expr) error {
	if p.noises++; p.noises > 1 {
		return refuse("more than one draw")
	}
	if len(n.Args) != 2 {
		return refuse("noise takes two arguments")
	}
	a := n.Args[1]
	if a.Fn != "" || a.Ref != "" || a.Value < 0 {
		return refuse("a noise amplitude that is not a number of zero or more")
	}
	n.Value, n.Scale, n.Args = a.Value, a.Scale, n.Args[:1]
	return nil
}

func (p *parser) number() (*Expr, error) {
	neg := p.pos < len(p.src) && p.src[p.pos] == '-'
	if neg {
		p.pos++
	}
	v, ok := p.digits(9)
	if !ok {
		return nil, refuse("a number that is not one")
	}
	v *= Unit
	scale := 0
	if p.pos < len(p.src) && p.src[p.pos] == '.' {
		p.pos++
		start := p.pos
		frac, ok := p.digits(6)
		if !ok {
			return nil, refuse("a number that is not one")
		}
		scale = p.pos - start
		for range 6 - scale {
			frac *= 10
		}
		v += frac
	}
	if neg {
		v = -v
	}
	return &Expr{Value: v, Scale: scale}, nil
}

func (p *parser) digits(most int) (int64, bool) {
	var v int64
	start := p.pos
	for p.pos < len(p.src) && p.src[p.pos] >= '0' && p.src[p.pos] <= '9' {
		if p.pos-start == most {
			return 0, false
		}
		v = v*10 + int64(p.src[p.pos]-'0')
		p.pos++
	}
	return v, p.pos > start
}

func alnum(c byte) bool { return c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' }
