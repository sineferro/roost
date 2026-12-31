// SPDX-License-Identifier: BSD-3-Clause

package variables

import (
	"cmp"
	_ "embed"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/sineferro/libhootl/redact/replace"
	"github.com/sineferro/libhootl/redfish/dmtf"
	"github.com/sineferro/roost/yamlfile"
)

//go:embed names.yaml
var shipped []byte

type nameRules struct {
	APIVersion string `yaml:"apiVersion"`
	Kind       string `yaml:"kind"`
	Parts      []struct {
		Path string `yaml:"path"`
		Part string `yaml:"part"`
	} `yaml:"parts"`
	Members []struct {
		Member string `yaml:"member"`
		Name   string `yaml:"name"`
		Words  bool   `yaml:"words"`
	} `yaml:"members"`
	Domains                 []string   `yaml:"domains"`
	paths, members, domains [][]string // the steps of each, in lower case
}

func steps(p string) []string { return strings.Split(strings.ToLower(p), "/") }

var naming = sync.OnceValue(func() *nameRules {
	r := &nameRules{}
	limits := yamlfile.Limits{Bytes: 1 << 16, Files: 1, Total: 1 << 16, Nodes: 4096, Width: 256, Depth: 8, KeyWork: 1 << 20}
	if err := yamlfile.New(limits).Document(shipped, "VariableNames", r, nil); err != nil {
		panic(err) // a test reads the file that is shipped
	}
	for _, p := range r.Parts {
		r.paths = append(r.paths, steps(p.Path))
	}
	for _, m := range r.Members {
		r.members = append(r.members, steps(m.Member))
	}
	for _, d := range r.Domains {
		r.domains = append(r.domains, steps(d))
	}
	return r
})

// validName is what the name of a variable is, for who makes one and who reads one.
var validName = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]*(\.[a-z0-9][a-z0-9_-]*)*$`)

const (
	// maxWord is the most of a step that stands in a name, and maxName the most of a name before it is numbered.
	maxWord = 48
	maxName = 240
)

// Place is where a stand-in stands: the steps of a path below the service root, those of the resource and then the names and
// indexes in it, or the file of a listing and the words before the value. Array says which steps are an array's indexes.
type Place struct {
	Path  []string
	Array []bool
}

// Namer names variables by the parts that they belong to.
type Namer struct {
	rules *nameRules
	urls  []Place
	tops  map[string]bool // the first step of each resource
	best  map[int]candidate
	home  map[int]int // the first of the rules of domains that each fits
	// apart says that a step says nothing of the machine, so that it is counted: it is drawn, or refused.
	apart   func(step string) bool
	refused func(step string) bool
	lowest  map[string]int    // of the numbers of siblings, by the path up to them and what is not their number
	parts   map[string]string // by the rule and the path
	owners  map[string]string // the path of the part that has a name, by the rule and the name
	order   map[string]string // the number of a step that is counted, by its path
	used    map[string]bool   // the numbers of siblings
}

// A candidate is a place that may name a variable: the better one has a lower tier, then the earlier part and member of the
// rules, and then was seen first, which is the same whatever was drawn.
type candidate struct {
	tier, part, member, seen int
	at                       Place
}

// The tiers of places.
const (
	ofSite     = iota // a member that has a name whatever the part
	ofPart            // a member that a rule knows, of a part
	inPart            // any other of a part
	inResource        // of a resource that is no part
	inListing         // of a file whose labels do not say which part they are of
)

// NewNamer returns a Namer of an output that has resources at paths, the steps of each below the service root, in the order in
// which they were read. A step that refused says true of is put in no name.
func NewNamer(paths [][]string, refused func(step string) bool) *Namer {
	n := &Namer{refused: refused, rules: naming(), tops: map[string]bool{}, best: map[int]candidate{}, home: map[int]int{}}
	for _, p := range paths {
		p = rooted(p)
		n.tops[strings.ToLower(p[0])] = true
		n.urls = append(n.urls, Place{Path: p})
	}
	return n
}

// rooted is a path with a name for the service root, which has no step.
func rooted(p []string) []string {
	if p[0] == "" {
		return append([]string{"service-root"}, p[1:]...)
	}
	return p
}

var lastDigits = regexp.MustCompile(`([0-9]{1,6})[^0-9]*$`)

// number is the last number in a step.
func number(step string) (int, bool) {
	m := lastDigits.FindStringSubmatch(step)
	if m == nil {
		return 0, false
	}
	n, err := strconv.Atoi(m[1])
	return n, err == nil
}

// key is what stands for a path in the maps of a Namer.
func key(p []string) string { return strings.ToLower(strings.Join(p, "/")) }

// siblings is what the steps have in common that are numbered together with step i of a path.
func siblings(p []string, i int) string {
	return key(p[:i]) + "/" + lastDigits.ReplaceAllString(strings.ToLower(p[i]), "")
}

func fits(rule, at []string) bool {
	if len(rule) > len(at) {
		return false
	}
	for i, r := range rule {
		step := strings.ToLower(at[i])
		if strings.Contains(r, "*") && (strings.Contains(step, "@") || step == "members" || step == "oem") {
			return false // a member of a collection, and none of what it collects
		}
		if ok, err := path.Match(r, step); err != nil || !ok {
			return false
		}
	}
	return true
}

func fitsEnd(rule, at []string) bool {
	return len(rule) <= len(at) && fits(rule, at[len(at)-len(rule):])
}

// Saw tells of a place where the variable id stands.
func (n *Namer) Saw(id int, at Place) {
	at.Path = rooted(at.Path)
	r := n.rules
	c := candidate{tier: inListing, at: at, seen: len(n.best)}
	c.part = slices.IndexFunc(r.paths, func(p []string) bool { return fits(p, at.Path) })
	c.member = slices.IndexFunc(r.members, func(m []string) bool { return fitsEnd(m, at.Path) })
	switch {
	case c.member >= 0 && whole(r.Members[c.member].Name):
		c.tier = ofSite
	case c.part >= 0 && len(at.Path) == len(r.paths[c.part]),
		c.part >= 0 && c.member >= 0 && len(at.Path) == len(r.paths[c.part])+len(r.members[c.member]):
		c.tier = ofPart
	case c.part >= 0:
		c.tier = inPart
	case n.tops[strings.ToLower(at.Path[0])]:
		c.tier = inResource
	}
	if i := slices.IndexFunc(r.domains, func(d []string) bool { return len(d) == len(at.Path) && fits(d, at.Path) }); i >= 0 {
		if was, seen := n.home[id]; !seen || i < was {
			n.home[id] = i
		}
	}
	was, seen := n.best[id]
	if !seen {
		n.best[id] = c
	} else if c.seen = was.seen; c.compare(was) < 0 {
		n.best[id] = c
	}
}

func whole(name string) bool { return strings.HasPrefix(name, "site.") }

func (c candidate) compare(o candidate) int {
	return cmp.Or(cmp.Compare(c.tier, o.tier), cmp.Compare(c.part, o.part), cmp.Compare(c.member, o.member),
		cmp.Compare(c.seen, o.seen))
}

// owner is what has a name: a kind of value at the path of a part.
type owner struct {
	kind Kind
	part string
}

// Name names the variables of m, leaves out those that Saw was told of no place of but for the SHA-256 of a certificate, and
// returns the names of those that nothing tells apart but their kind, which are numbered.
func (n *Namer) Name(m *Map) (unplaced []string) {
	n.count(m.Variables)
	order := make([]int, 0, len(n.best))
	taken := map[string]owner{}
	for i, v := range m.Variables {
		// The SHA-256 of a certificate stays, by which it is known as one that was made for the output.
		if _, seen := n.best[i]; seen || v.Kind == Print && strings.HasSuffix(v.Name, ".sha256") {
			order = append(order, i)
			if v.Name != "" {
				taken[v.Name] = owner{kind: v.Kind}
			}
		}
	}
	slices.SortFunc(order, func(a, b int) int { return cmp.Or(n.best[a].compare(n.best[b]), cmp.Compare(a, b)) })
	site := -1
	for i, at := range n.home {
		if m.Variables[i].Kind == Domain && (site < 0 || cmp.Or(cmp.Compare(at, n.home[site]), cmp.Compare(i, site)) < 0) {
			site = i
		}
	}
	names := map[string]string{} // by the value
	to := map[int]int{-1: -1}
	vars := make([]Variable, 0, len(order))
	for _, i := range order {
		v := m.Variables[i]
		switch {
		case v.Name != "":
		case i == site:
			v.Name = "site.domain"
		default:
			c := n.best[i]
			if c.member >= 0 && v.Kind == Host && n.rules.Members[c.member].Words {
				v.Kind, v.Rule = Words, RuleOf(Words, v.Value)
			}
			if v.Name = n.of(c, &v, taken); v.Name == "" {
				v.Name = unique(kindName(&v), true, taken)
				unplaced = append(unplaced, v.Name)
			}
			taken[v.Name] = owner{v.Kind, n.partKey(c)}
		}
		to[i] = len(vars)
		names[v.Value] = v.Name
		vars = append(vars, v)
	}
	for i := range vars {
		vars[i].From = names[vars[i].From]
	}
	m.Variables = vars
	for _, f := range m.Files {
		for k := range f.Places {
			f.Places[k].Value = to[f.Places[k].Value]
		}
	}
	return unplaced
}

// unique is name, with the next number that is free where it is taken or numbered in any case.
func unique(name string, numbered bool, taken map[string]owner) string {
	if _, ok := taken[name]; !ok && !numbered {
		return name
	}
	i := 2
	if numbered {
		i = 1
	}
	if last := name[len(name)-1]; last >= '0' && last <= '9' {
		name += "-"
	}
	for ; ; i++ {
		out := name + strconv.Itoa(i)
		if _, ok := taken[out]; !ok {
			return out
		}
	}
}

func kindName(v *Variable) string {
	switch {
	case v.Kind == Number || v.Kind == Hex:
		return string(Serial)
	case v.Kind == IP && strings.Contains(v.Value, ":"):
		return "ipv6"
	}
	return string(v.Kind)
}

func (n *Namer) partKey(c candidate) string {
	if c.part < 0 {
		return ""
	}
	return key(c.at.Path[:len(n.rules.paths[c.part])])
}

// of is the name of v, whose place is c: the first of the ways to name it that is not taken, or "" if its place tells nothing.
func (n *Namer) of(c candidate, v *Variable, taken map[string]owner) string {
	own := n.partKey(c)
	ways := []string{n.name(c, false)}
	if ways[0] == "" {
		return ""
	}
	if was, ok := taken[ways[0]]; ok && c.tier == ofSite {
		c.tier = inPart
		ways = append(ways, n.name(c, true))
	} else if ok && was.part != own && c.part >= 0 {
		if c.part = n.parent(c.at, c.part); c.part >= 0 {
			ways = append(ways, n.name(c, false))
		}
	} else if ok {
		ways = append(ways, n.name(c, true))
	}
	for i, w := range ways {
		if len(w) > maxName {
			w = strings.TrimRight(w[:maxName], ".-")
		}
		if v.Kind == Domain {
			w += ".domain" // one of many hosts
		}
		if !validName.MatchString(w) {
			return ""
		}
		was, ok := taken[w]
		if !ok {
			return w
		}
		if ways[i] = w; i == len(ways)-1 && was.kind != v.Kind {
			ways[i] += "." + kindName(v)
		}
	}
	return unique(ways[len(ways)-1], false, taken)
}

// name is the name of the place c by the rules, or by all its steps below its part.
func (n *Namer) name(c candidate, long bool) string {
	at, from, name := c.at, 0, ""
	if c.part >= 0 {
		from, name = len(n.rules.paths[c.part]), n.part(at, c.part)
	} else if c.tier == inListing {
		return ""
	}
	to, last := len(at.Path), ""
	if c.member >= 0 && !long {
		rule := n.rules.members[c.member]
		to -= len(rule)
		last = n.fill(n.rules.Members[c.member].Name, at, to+lastStar(rule), "")
		if c.tier == ofSite {
			return last
		}
	}
	for i := from; i < to; i++ {
		name += "." + n.word(at, i, "")
	}
	if last != "" {
		name += "." + last
	}
	return strings.TrimPrefix(name, ".")
}

func lastStar(rule []string) int {
	for i := len(rule) - 1; i >= 0; i-- {
		if strings.Contains(rule[i], "*") {
			return i
		}
	}
	return 0
}

// parent is the rule of the part that the part of rule r at a place is in, or -1.
func (n *Namer) parent(at Place, r int) int {
	of := at.Path[:len(n.rules.paths[r])-1]
	return slices.IndexFunc(n.rules.paths, func(p []string) bool { return fits(p, of) })
}

// part is the name of the part of rule r at a place. The first of several that would have one name has it, and another is named
// by its Id beside that one, or by what it is in.
func (n *Namer) part(at Place, r int) string {
	rule := n.rules.paths[r]
	id := strconv.Itoa(r) + " "
	if name, ok := n.parts[id+key(at.Path[:len(rule)])]; ok {
		return name
	}
	in := ""
	if p := n.parent(at, r); p >= 0 {
		in = n.part(at, p)
	}
	form, below := strings.CutPrefix(n.rules.Parts[r].Part, "&")
	star := lastStar(rule)
	name := n.fill(form, at, star, id)
	if below {
		name = in + name
	}
	if was, ok := n.owners[id+name]; ok {
		if was == key(at.Path[:star]) || in == "" || below {
			base, _, _ := strings.Cut(form, "#")
			base, _, _ = strings.Cut(base, "@")
			if below {
				base = in + base
			}
			name = join(strings.TrimRight(base, "-"), n.word(at, star, id))
		} else {
			name = in + "." + name
		}
		for i, first := 2, name; n.owners[id+name] != ""; i++ {
			name = first + "-" + strconv.Itoa(i)
		}
	}
	n.owners[id+name] = cmp.Or(key(at.Path[:star]), "/")
	n.parts[id+key(at.Path[:len(rule)])] = name
	return name
}

// join puts a word behind a base, which it need not repeat.
func join(base, word string) string {
	if base == "" || strings.HasSuffix(base, ".") {
		return base + word
	}
	last := base[strings.LastIndexByte(base, '.')+1:]
	if rest, ok := strings.CutPrefix(word, last); ok && rest != "" {
		return base + "-" + strings.TrimLeft(rest, "-")
	}
	return base + "-" + word
}

// fill is a form of a name with the step i of a place in it: for # its number, for ~ its number unless that is 1, and for @ its
// own name.
func (n *Namer) fill(form string, at Place, i int, group string) string {
	at1 := strings.IndexAny(form, "#~@")
	if at1 < 0 {
		return form
	}
	base := form[:at1]
	if form[at1] == '@' {
		return join(strings.TrimSuffix(base, "-"), n.word(at, i, group))
	}
	d := n.numbered(at, i, group)
	switch {
	case d == "":
		return join(base, n.word(at, i, group))
	case d == "1" && form[at1] == '~':
		return base
	}
	return base + d
}

// numbered is the number of step i of a place, from 1, or "" if it has none.
func (n *Namer) numbered(at Place, i int, group string) string {
	step := at.Path[i]
	d, ok := number(step)
	switch {
	case i < len(at.Array) && at.Array[i]:
		return strconv.Itoa(d + 1)
	case n.apart(step):
		return n.word(at, i, group)
	case !ok:
		return ""
	}
	if low, seen := n.lowest[siblings(at.Path, i)]; seen && low == 0 {
		d++
	}
	return strconv.Itoa(d)
}

var (
	humps    = regexp.MustCompile(`([a-z0-9])([A-Z])|([A-Z])([A-Z][a-z]{2})`)
	spelt    = strings.NewReplacer("NVMeoF", "Nvmeof", "NVMe", "Nvme", "RoT", "Rot", "InfiniBand", "Infiniband")
	notNamed = regexp.MustCompile(`[^a-z0-9]+`)
)

// word is step i of a place as a name has it: an index of an array from 1, a step that says nothing of the machine by its turn
// among those of its group, and any other in lower case with dashes between its words.
func (n *Namer) word(at Place, i int, group string) string {
	step := at.Path[i]
	if i < len(at.Array) && at.Array[i] {
		d, _ := number(step)
		return strconv.Itoa(d + 1)
	}
	w := humps.ReplaceAllString(spelt.Replace(strings.TrimPrefix(step, "@odata.")), "$1$3-$2$4")
	w = strings.Trim(notNamed.ReplaceAllString(strings.ToLower(w), "-"), "-")
	// What was replaced may be a word of the schema's too, and a member's name tells nothing.
	if w != "" && (!n.apart(step) || group == "" && dmtf.Properties().Has(step)) {
		return strings.TrimRight(w[:min(len(w), maxWord)], "-")
	}
	k := group + key(at.Path[:i+1])
	if d, ok := n.order[k]; ok {
		return d
	}
	for d := 1; ; d++ {
		s := strconv.Itoa(d)
		if used := group + key(at.Path[:i]) + "/" + s; !n.used[used] {
			n.used[used], n.order[k] = true, s
			return s
		}
	}
}

// count counts the parts of the resources, those first whose Id has a number of its own. vars are the values that were drawn.
func (n *Namer) count(vars []Variable) {
	drawn := drawnIn(vars)
	memo := map[string]bool{}
	n.apart = func(step string) bool {
		is, ok := memo[step]
		if !ok {
			is = n.refused(step) || drawn(step)
			memo[step] = is
		}
		return is
	}
	n.lowest, n.parts, n.owners = map[string]int{}, map[string]string{}, map[string]string{}
	n.order, n.used = map[string]string{}, map[string]bool{}
	for _, u := range n.urls {
		for i, step := range u.Path {
			if d, ok := number(step); ok && !n.apart(step) {
				k := siblings(u.Path, i)
				if was, seen := n.lowest[k]; !seen || d < was {
					n.lowest[k] = d
				}
			}
		}
	}
	each := func(f func(u Place, r, star int)) {
		for _, u := range n.urls {
			for l := range u.Path {
				at := Place{Path: u.Path[:l+1]}
				r := slices.IndexFunc(n.rules.paths, func(p []string) bool { return fits(p, at.Path) })
				if r >= 0 && len(n.rules.paths[r]) == l+1 {
					f(at, r, lastStar(n.rules.paths[r]))
				}
			}
		}
	}
	each(func(u Place, r, star int) {
		if !n.apart(u.Path[star]) {
			group := strconv.Itoa(r) + " "
			n.used[group+key(u.Path[:star])+"/"+n.numbered(u, star, group)] = true
		}
	})
	each(func(u Place, r, _ int) { n.part(u, r) })
}

// drawnIn says whether a value of vars, or what is hidden, stands in a step.
func drawnIn(vars []Variable) func(step string) bool {
	values := make([]replace.Value, 0, len(vars))
	for _, v := range vars {
		if d := v.Digits(); d != "" {
			values = append(values, replace.Number(string(v.Kind), d, d))
		} else if v.Value != "" {
			text := replace.Text(string(v.Kind), v.Value, v.Value)
			text.Within = len(v.Value) >= 8
			values = append(values, text)
		}
	}
	r, err := replace.New(values, replace.Options{Logins: func(string) []replace.Match { return nil }})
	return func(step string) bool {
		return err != nil || strings.Contains(step, "redacted") ||
			slices.ContainsFunc(r.Text(step).Replaced, func(f replace.Found) bool { return f.Value >= 0 })
	}
}
