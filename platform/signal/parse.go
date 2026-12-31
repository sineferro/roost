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
	leastPoints   = 2
	mostPoints    = 20
)

// The functions a definition calls.
const (
	Sum     = "sum"
	Noise   = "noise"
	On      = "on"
	Past    = "past"
	Most    = "max"
	Least   = "min"
	Table   = "table"
	Counter = "counter"
	// Hysteresis is a whole definition too: Value is how far below its last reading what it reads has to be.
	Hysteresis = "hysteresis"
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
	Ref   string // the signal named, the region of On, or the limit of Past
	At    int    // the place in the graph of the signal named
	Value int64  // a number, or the second of Noise or of Hysteresis, in millionths
	Scale int    // the most decimals of what it is made from
	Args  []*Expr
	// Points are those of a Table, whose one argument is what it goes by. At rises from each to the next, and Is never falls.
	Points []Point
}

// Point is a point of a table, in millionths.
type Point struct{ At, Is int64 }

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
	if value, scale, ok = p.number(); !ok || p.pos != len(text) {
		return 0, 0, false
	}
	return value, scale, true
}

type parser struct {
	src     string
	pos     int
	names   []string // the signals named
	regions []string
	limits  []string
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
	return &Signal{Expr: n, Regions: set(p.regions), Limits: set(p.limits)}, set(p.names), nil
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
		return p.plain()
	}
	word, err := p.name()
	if err != nil {
		return nil, err
	}
	if p.space(); p.pos == len(p.src) || p.src[p.pos] != '(' {
		p.names = append(p.names, word)
		return &Expr{Ref: word}, nil
	}
	if word != Sum && word != Noise && word != On && word != Past && word != Counter &&
		word != Most && word != Least && word != Table && word != Hysteresis {
		return nil, refuse("an unknown function")
	}
	if word == Counter && depth > 0 {
		return nil, refuse("a counter within a definition")
	}
	if word == Hysteresis && depth > 0 {
		return nil, refuse("a hysteresis within a definition")
	}
	if depth == maxDepth {
		return nil, refuse("calls nested too deep")
	}
	p.pos++
	n := &Expr{Fn: word}
	if word == On || word == Past {
		if err := p.condition(n); err != nil {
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
		more, err := p.more()
		if err != nil {
			return nil, err
		}
		if more && word == Table {
			if more, err = false, p.points(n); err != nil {
				return nil, err
			}
		}
		if !more {
			break
		}
	}
	switch {
	case word == Table && n.Points == nil:
		return nil, refuse(tableTakes)
	case word == Noise:
		if p.noises++; p.noises > 1 {
			return nil, refuse("more than one draw")
		}
		return n, second(n, "noise takes two arguments", "a noise amplitude that is not a number of zero or more")
	case word == Hysteresis:
		return n, second(n, "hysteresis takes two arguments", "a hysteresis that is not a number of zero or more")
	case takes[word] != "" && len(n.Args) != 2:
		return nil, refuse(takes[word])
	case word == Counter && len(n.Args) != 1:
		return nil, refuse("counter takes one rate")
	}
	return n, nil
}

// more reads what follows an argument, and says whether another does.
func (p *parser) more() (bool, error) {
	p.space()
	if p.pos == len(p.src) || p.src[p.pos] != ',' && p.src[p.pos] != ')' {
		return false, refuse("a call not closed")
	}
	p.pos++
	return p.src[p.pos-1] == ',', nil
}

const tableTakes = "table takes what it goes by and from 2 to 20 points, each a number, a colon and a value"

// points reads those of a table, to its end.
func (p *parser) points(n *Expr) error {
	for more := true; more; {
		at, err := p.plain()
		if err != nil {
			return err
		}
		if p.space(); p.pos == len(p.src) || p.src[p.pos] != ':' {
			return refuse(tableTakes)
		}
		p.pos++
		is, err := p.plain()
		if err != nil {
			return err
		}
		if len(n.Points) > 0 {
			switch last := n.Points[len(n.Points)-1]; {
			case at.Value <= last.At:
				return refuse("a table whose points do not rise")
			case is.Value < last.Is:
				return refuse("a table whose values fall, so that none is safe for a reading that is missing")
			}
		}
		n.Points, n.Scale = append(n.Points, Point{at.Value, is.Value}), max(n.Scale, is.Scale)
		if more, err = p.more(); err != nil {
			return err
		}
	}
	if len(n.Points) < leastPoints || len(n.Points) > mostPoints {
		return refuse(tableTakes)
	}
	return nil
}

// plain reads a number that is not in exponent form.
func (p *parser) plain() (*Expr, error) {
	p.space()
	if exponential.MatchString(p.src[p.pos:]) {
		return nil, refuse(noExponent)
	}
	v, scale, ok := p.number()
	if !ok {
		return nil, refuse("a number that is not one")
	}
	return &Expr{Value: v, Scale: scale}, nil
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

// takes is what each function that asks for a condition takes.
var takes = map[string]string{On: "on takes a region and two values", Past: "past takes a limit and two values"}

// condition reads the region of on, or the limit of past, and the comma after it.
func (p *parser) condition(n *Expr) error {
	r, err := p.name()
	if err != nil {
		return err
	}
	if p.space(); p.pos == len(p.src) || p.src[p.pos] != ',' {
		return refuse(takes[n.Fn])
	}
	p.pos++
	if n.Ref = r; n.Fn == On {
		p.regions = append(p.regions, r)
	} else {
		p.limits = append(p.limits, r)
	}
	return nil
}

// second takes the last of the two arguments of n for its Value, a number.
func second(n *Expr, two, number string) error {
	if len(n.Args) != 2 {
		return refuse(two)
	}
	a := n.Args[1]
	if a.Fn != "" || a.Ref != "" || a.Value < 0 {
		return refuse(number)
	}
	if n.Value, n.Args = a.Value, n.Args[:1]; n.Fn == Noise {
		n.Scale = a.Scale // a draw is in steps of it, and a hysteresis is in no reading
	}
	return nil
}

// number makes nothing but the number, as each signal that a tick goes by is read by it.
func (p *parser) number() (v int64, scale int, ok bool) {
	neg := p.pos < len(p.src) && p.src[p.pos] == '-'
	if neg {
		p.pos++
	}
	if v, ok = p.digits(9); !ok {
		return 0, 0, false
	}
	v *= Unit
	if p.pos < len(p.src) && p.src[p.pos] == '.' {
		p.pos++
		start := p.pos
		frac, ok := p.digits(6)
		if !ok {
			return 0, 0, false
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
	return v, scale, true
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
