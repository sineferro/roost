// SPDX-License-Identifier: BSD-3-Clause

package sanitize

import (
	"bytes"
	"encoding/hex"
	"encoding/json/v2"
	"encoding/pem"
	"errors"
	"fmt"
	"net/netip"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/sineferro/libhootl/hwid"
	"github.com/sineferro/libhootl/redact/credential"
	"github.com/sineferro/libhootl/redact/replace"
	"github.com/sineferro/libhootl/redact/textset"
	"github.com/sineferro/roost/format/capdir"
	"github.com/sineferro/roost/format/marker"
	"github.com/sineferro/roost/identity"
	"github.com/sineferro/roost/internal/facts"
	"github.com/sineferro/roost/internal/rules"
	"github.com/sineferro/roost/internal/variables"
	"github.com/sineferro/roost/program/exit"
)

const (
	// mapSuffix is what a map's name adds to its output's.
	mapSuffix = ".sanitize-map.jsonl"
	// reportFile is what a map calls the report, which stands beside the output and not in it.
	reportFile = "../report"
)

var errUnmarked = errors.New("a place does not read back as it was written")

// unwritable is a variable that stands somewhere in a form that nothing writes again, such as digits in both cases.
type unwritable int

func (unwritable) Error() string { return errUnmarked.Error() }

// marking finds the places of the variables of an output, which stand there already: each is looked for as a value that becomes
// itself.
type marking struct {
	r    *replace.Replacer
	vars []variables.Variable
}

func newMarking(vars []variables.Variable) (*marking, error) {
	values := make([]replace.Value, len(vars))
	for i, v := range vars {
		if d := v.Digits(); d != "" {
			values[i] = replace.Number(string(v.Kind), d, d)
		} else if a, err := netip.ParseAddr(v.Value); v.Kind == variables.IP && err == nil {
			values[i] = replace.Address(string(v.Kind), a, a)
		} else {
			values[i] = replace.Text(string(v.Kind), v.Value, v.Value)
			values[i].Within = len(v.Value) >= weakBelow
		}
	}
	// What a URL hides is hidden by now, and what else looks like a login stays as it is.
	r, err := replace.New(values, replace.Options{Logins: func(string) []replace.Match { return nil }})
	return &marking{r, vars}, err
}

// weakBelow is how long a stand-in is that nothing else is by chance.
const weakBelow = 8

var pemText = regexp.MustCompile(`-----BEGIN CERTIFICATE-----((?:\\[nru0-9a-f]+|\s)+)` +
	`([A-Za-z0-9+/=\\\s]+?)-----END CERTIFICATE-----`)

// places are those of the variables and of what is hidden in a text, in order.
func (m *marking) places(plain string) ([]replace.Found, error) {
	res := m.r.Text(plain)
	if res.Text != plain {
		for _, f := range res.Replaced {
			if s, e := f.Place(); f.Value >= 0 && (e > len(plain) || res.Text[s:e] != plain[s:e]) {
				return nil, unwritable(f.Value)
			}
		}
		return nil, errUnmarked
	}
	out := slices.DeleteFunc(res.Replaced, func(f replace.Found) bool { return f.Value < 0 })
	for at := 0; ; {
		i := strings.IndexByte(plain[at:], '<')
		if i < 0 {
			break
		}
		at += i
		n := credential.MarkedAt(plain[at:])
		if n > 0 {
			out = append(out, replace.Found{Start: at, End: at + n, Value: -1})
		}
		at += max(n, 1)
	}
	slices.SortStableFunc(out, inOrder)
	return out, nil
}

// takeCerts are the certificates that a run wrote in a text, and the text with blanks in their place.
func takeCerts(text string) (string, []pemPlace) {
	if !strings.Contains(text, "-----BEGIN CERTIFICATE-----") {
		return text, nil
	}
	var out []pemPlace
	b := []byte(text)
	for _, at := range pemText.FindAllStringSubmatchIndex(text, -1) {
		c := pemPlace{start: at[0], end: at[1], breaks: text[at[2]:at[3]]}
		c.pem = strings.ReplaceAll(text[at[0]:at[1]], c.breaks, "\n") + "\n"
		again, err := identity.Reissued(c.pem, func(_, value string) string { return value })
		if err != nil || again != c.pem || c.write(c.pem) != text[at[0]:at[1]] {
			continue // none that a run wrote
		}
		out = append(out, c)
		for i := at[0]; i < at[1]; i++ {
			b[i] = ' '
		}
	}
	return string(b), out
}

// pemPlace is a certificate that stands in a text.
type pemPlace struct {
	start, end int
	breaks     string // what is between its lines
	pem        string
}

// write is the PEM text of a certificate as it stands in the text.
func (c pemPlace) write(text string) string {
	return strings.ReplaceAll(strings.TrimSuffix(text, "\n"), "\n", c.breaks)
}

// document is a file of an output as a map sees it: its text, decoded where it is coded.
type document struct {
	name string
	text string
	at   []string // of a body, the steps of its URL below the service root
	json bool
	from *opened // a body that is coded, and data its bytes
	data []byte
}

// documents are the files of the output at dir, and the steps of each URL that it holds.
func documents(dir string, frm form) ([]document, [][]string, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, nil, err
	}
	defer root.Close()
	var out []document
	if frm != formCapture {
		d, err := root.Open(".")
		if err != nil {
			return nil, nil, err
		}
		defer d.Close()
		names, err := d.Readdirnames(-1)
		if err != nil {
			return nil, nil, err
		}
		slices.Sort(names)
		for _, n := range names {
			if n == marker.Name {
				continue
			}
			data, err := root.ReadFile(n)
			if err != nil {
				return nil, nil, err
			}
			out = append(out, document{name: n, text: string(data), json: strings.HasSuffix(n, ".json")})
		}
		return out, nil, nil
	}
	c, err := capdir.ReadCapture(root)
	if err != nil {
		return nil, nil, err
	}
	view, err := captureView(c)
	if err != nil {
		return nil, nil, err
	}
	out = append(out, document{name: captureFile, text: view, json: true})
	for _, n := range []string{requestsFile, "links.jsonl", "probes.jsonl", "volatile.json"} {
		data, err := root.ReadFile(n)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, nil, err
		}
		out = append(out, document{name: n, text: string(data), json: n == "volatile.json"})
	}
	var urls [][]string
	b, seen := newBudget(), map[string]bool{}
	for i, line := range slices.Collect(strings.Lines(out[1].text)) {
		var r capdir.Request
		if err := json.Unmarshal([]byte(line), &r); err != nil {
			return nil, nil, err
		}
		at := belowRoot(r.URL)
		urls = append(urls, at)
		if r.Body == nil || seen[r.Body.File] {
			continue
		}
		seen[r.Body.File] = true
		data, err := root.ReadFile(filepath.FromSlash(r.Body.File))
		if err != nil {
			return nil, nil, err
		}
		d := document{name: r.Body.File, at: at}
		if c, ok := codingOf(r.RespHeaders); !ok || c != "" {
			o := b.first(i, r.RespHeaders, data)
			if o.opaque {
				continue
			}
			o.plain = slices.Clone(o.plain)
			d.from, d.data, data = &o, data, o.plain
		}
		d.text, d.json = string(data), validJSON(data)
		out = append(out, d)
	}
	return out, urls, nil
}

const (
	captureFile  = "capture.json"
	requestsFile = "requests.jsonl"
)

// belowRoot are the steps of a URL's path below the service root.
func belowRoot(url string) []string {
	p, _, _ := strings.Cut(url, "?")
	p, _, _ = strings.Cut(p, "#")
	return strings.Split(strings.Trim(strings.TrimPrefix(p, "/redfish/v1"), "/"), "/")
}

// captureView is capture.json without what is written into it after the map: a tag, and the stamp.
func captureView(c capdir.Capture) (string, error) {
	c.Family, c.States, c.Unit, c.Sanitized = "", nil, "", nil
	data, err := json.Marshal(c, json.Deterministic(true))
	return string(data), err
}

// eachDocument calls f with each of docs, several at a time.
func eachDocument(docs []document, f func(i int, d *document) error) error {
	var next atomic.Int64
	var wg sync.WaitGroup
	errs := make([]error, len(docs))
	for range min(len(docs), runtime.GOMAXPROCS(0)) {
		wg.Go(func() {
			for {
				i := int(next.Add(1)) - 1
				if i >= len(docs) {
					return
				}
				errs[i] = f(i, &docs[i])
			}
		})
	}
	wg.Wait()
	return errors.Join(errs...)
}

// standInPart is a part of a stand-in for a name, each of which may be set.
var standInPart = regexp.MustCompile(`(?i)\b(?:(host|user)-[0-9a-f]{8}|(dom)-[0-9a-f]{8}(?:\.invalid)?)`)

// variablesOf are the stand-ins that the plan drew for list, not yet named.
func (p *plan) variablesOf(list []identity.Original) []variables.Variable {
	var out []variables.Variable
	seen := map[string]int{}
	add := func(k variables.Kind, value string) int {
		v := variables.Variable{Kind: k, Value: value, Rule: variables.RuleOf(k, value)}
		key := v.Canon()
		if i, ok := seen[key]; ok {
			if k == variables.Number {
				out[i].Kind, out[i].Rule = k, v.Rule
			}
			return i
		}
		seen[key] = len(out)
		out = append(out, v)
		return len(out) - 1
	}
	macs, hosts := map[hwid.Digits]int{}, map[hwid.Digits]int{} // by the address, and by the half that IPv6 makes of it
	for i, o := range list {
		if o.Class == identity.MAC && p.drawn[i] != o.Value {
			mac := hwid.ReadAny(p.drawn[i])
			macs[mac] = add(variables.MAC, p.drawn[i])
			if guids := mac.GUIDs(); len(guids) > 1 {
				hosts[guids[1]] = macs[mac]
			}
		}
	}
	numbers := map[string]int{} // of the serial numbers, by the original
	for i, o := range list {
		now := p.drawn[i]
		if !facts.Carried(o.Class) || now == o.Value || now == "" {
			continue
		}
		digits := hwid.ReadAny(now)
		_, guid := digitsOf(o)
		if guid = guid && len(digits) == hwid.GUIDDigits; guid || o.Class == identity.UUID && digits != "" {
			now = string(digits.WriteAs(now)) // it is found by its digits, and written in one case
		}
		ip, address := netip.ParseAddr(now)
		switch {
		case o.Class == identity.MAC:
		case address == nil && digits == "":
			add(variables.IP, ip.Unmap().String())
		case standInPart.MatchString(now):
			for _, m := range standInPart.FindAllStringSubmatch(now, -1) {
				k := variables.Kind(map[string]string{"dom": "domain"}[strings.ToLower(m[2])] + strings.ToLower(m[1]))
				add(k, strings.ToLower(m[0]))
			}
		case digits != "" && strings.ToLower(now) != now && strings.ToUpper(now) != now:
			add(variables.Serial, now) // a number is written in one case
		case o.Class == identity.UUID && len(digits) == 32:
			add(variables.UUID, now)
		case len(digits) == hwid.GUIDDigits && digits.FromMAC() && has(macs, digits.MAC()):
		case guid, len(digits) >= hwid.MACDigits &&
			(strings.ContainsAny(now, ":-. ") || strings.HasPrefix(string(digits), "5a5a5a")):
			add(variables.Hex, now)
		case o.Number:
			numbers[strings.ToLower(o.Value)] = add(variables.Number, now)
		case takesSerial.MatchString(now):
			numbers[strings.ToLower(o.Value)] = add(variables.Serial, now)
		}
	}
	for i := range out {
		if a, err := netip.ParseAddr(out[i].Value); out[i].Kind == variables.IP && err == nil && a.Is6() {
			if m, ok := hosts[lastHalf(a)]; ok {
				out[i].From = out[m].Value // the name comes later
			}
		}
	}
	number := 0
	for _, v := range slices.Clone(out) {
		if v.Kind != variables.Domain || !strings.Contains(v.Value, ".") {
			continue
		}
		for _, sep := range dnSeparators {
			number++
			i := add(variables.DN, domainInDN(v.Value, sep))
			out[i].Name, out[i].From = "dn"+strconv.Itoa(number), v.Value
		}
	}
	for i, o := range list {
		if m := standInPart.FindString(p.drawn[i]); o.Class == identity.Name && strings.HasPrefix(m, "host-") {
			label, _, _ := strings.Cut(strings.ToLower(o.Value), ".")
			for _, word := range strings.FieldsFunc(label, func(r rune) bool { return r == '-' || r == '_' }) {
				if n, ok := numbers[word]; ok && len(word) >= weakBelow {
					out[seen[m]].From = out[n].Value
				}
			}
		}
	}
	return out
}

var takesSerial = regexp.MustCompile(`^[A-Za-z0-9_./+:() -]+$`)

func has[K comparable, V any](m map[K]V, k K) bool { _, ok := m[k]; return ok }

// lastHalf are the digits of an address of IPv6 that name a machine in its network.
func lastHalf(a netip.Addr) hwid.Digits { return hwid.Digits(hwid.Hex(a.StringExpanded()[20:])) }

// mapDraft is the map of an output before its variables have names.
type mapDraft struct {
	m     *variables.Map
	mark  *marking
	docs  []document
	certs [][]pemPlace
	urls  [][]string
}

// scanning scans the output at dir, and beside it, of the same files, makes the map.
func (j *job) scanning(dir string, scan func() (*scanResult, error)) error {
	vars := j.apart(j.strong(j.plan.variablesOf(j.c.list)))
	mapped := make(chan error, 1)
	go func() {
		err := errUnmarked
		defer func() { _ = recover(); mapped <- err }()
		j.draft, err = draftOf(dir, j.form, vars)
	}()
	var err error
	j.scanned, err = scan()
	if merr := <-mapped; err == nil && merr != nil {
		return refusal(exit.Internal, "the map of the output's variables could not be made")
	}
	return j.scanFailed(err)
}

// draftOf finds the places of vars, and of the certificates, in the output at dir.
func draftOf(dir string, frm form, vars []variables.Variable) (*mapDraft, error) {
	docs, urls, err := documents(dir, frm)
	if err != nil {
		return nil, err
	}
	d := &mapDraft{m: &variables.Map{Variables: vars, Files: make([]variables.File, len(docs))}, docs: docs, urls: urls,
		certs: make([][]pemPlace, len(docs))}
	var pems []string
	for i := range docs {
		docs[i].text, d.certs[i] = takeCerts(docs[i].text)
		for _, c := range d.certs[i] {
			n := slices.Index(pems, c.pem)
			if n < 0 {
				n, pems = len(pems), append(pems, c.pem)
				d.m.Variables = append(d.m.Variables, prints(c.pem, n+1)...)
			}
			d.m.Files[i].Certs = append(d.m.Files[i].Certs,
				variables.Cert{Start: c.start, End: c.end, Number: n + 1, Break: c.breaks})
		}
	}
	for {
		if d.mark, err = newMarking(d.m.Variables); err != nil {
			return nil, err
		}
		err = eachDocument(docs, func(i int, doc *document) (err error) {
			d.m.Files[i].Name = doc.name
			d.m.Files[i].Places, err = d.mark.places(doc.text)
			return err
		})
		var v unwritable
		if !errors.As(err, &v) {
			return d, err
		}
		d.m.Variables = slices.Delete(d.m.Variables, int(v), int(v)+1)
	}
}

// name names the variables of d, of which refused says what a name must not be made of, and returns the names of those that no
// rule places.
func (d *mapDraft) name(refused func(string) bool) ([]string, error) {
	n := variables.NewNamer(d.urls, refused)
	for i := range d.docs {
		tellPlaces(n, &d.docs[i], d.m.Files[i].Places)
		for _, c := range d.certs[i] {
			_, err := identity.Reissued(c.pem, func(member, value string) string {
				for _, f := range d.mark.r.Text(value).Replaced {
					if f.Value >= 0 {
						n.Saw(f.Value, variables.Place{Path: slices.Concat(d.docs[i].at, strings.Split(member, "/"))})
					}
				}
				return value
			})
			if err != nil {
				return nil, err
			}
		}
	}
	return n.Name(d.m), nil
}

// writeMap writes m, with the places in the report.
func (j *job) writeMap(m *variables.Map, at *made) error {
	failed := refusal(exit.Internal, "the map of the output's variables could not be written")
	report, err := os.ReadFile(at.report)
	if err != nil {
		return failed
	}
	mark, err := newMarking(m.Variables)
	if err != nil {
		return failed
	}
	places, err := mark.places(string(report))
	if err != nil {
		return failed
	}
	m.Files = append(m.Files, variables.File{Name: reportFile, Places: places})
	var b bytes.Buffer
	if m.Write(&b) != nil || os.WriteFile(at.vars, b.Bytes(), 0o600) != nil {
		return failed
	}
	return nil
}

// apart are the variables without those in whose stand-in a value of the input stands, though none is kept there on purpose.
func (j *job) apart(vars []variables.Variable) []variables.Variable {
	// A short one stands in a longer value by chance, and a stand-in may keep the end of the name that it is drawn for.
	var texts []string
	for i, o := range j.c.list {
		if len(o.Value) >= weakBelow && j.plan.drawn[i] != o.Value {
			texts = append(texts, o.Value)
		}
	}
	for low := range j.plan.sw.secrets {
		if len(low) >= weakBelow {
			texts = append(texts, low)
		}
	}
	originals := textset.New(texts, true)
	return slices.DeleteFunc(vars, func(v variables.Variable) bool {
		held, drawn := false, drawnFrom(v)
		originals.Each(v.Value, true, func(at, n, _ int) bool {
			held = held || at+n > drawn
			return !held
		})
		if held {
			j.leftOut = append(j.leftOut, v.Kind)
		}
		return held
	})
}

// markedHead is what the stand-in of a long number of hex digits begins with.
var markedHead = regexp.MustCompile(`(?i)^(?:naa\.|eui\.|wwn-0x|0x)?5a([:-]?5a){3}`)

// drawnFrom is where the part of a stand-in begins that was drawn. What stands before it is of the original on purpose, as the
// maker's digits of a MAC address are, or is the same in all.
func drawnFrom(v variables.Variable) int {
	fixed := 0
	switch digits := v.Digits(); {
	case v.Kind == variables.IP && strings.Contains(v.Value, ":"):
		return len("2001:db8:")
	case v.Kind == variables.IP:
		return strings.LastIndexByte(v.Value, '.') + 1
	case v.Kind == variables.MAC:
		fixed = 8
	case digits.FromMAC():
		fixed = 12
	default:
		return len(markedHead.FindString(v.Value))
	}
	at := 0
	if strings.HasPrefix(strings.ToLower(v.Value), "0x") {
		at = len("0x")
	}
	for ; fixed > 0; at++ {
		if strings.IndexByte(":-._", v.Value[at]) < 0 {
			fixed--
		}
	}
	return at
}

// prints are the hashes of a certificate as variables that follow from it.
func prints(text string, number int) []variables.Variable {
	block, _ := pem.Decode([]byte(text))
	var out []variables.Variable
	for i, sum := range sums(block.Bytes) {
		name := "certificate" + strconv.Itoa(number) + "." + sumNames[i]
		pairs := strings.ReplaceAll(fmt.Sprintf("% X", sum), " ", ":")
		out = append(out, variables.Variable{Name: name, Kind: variables.Print, Value: hex.EncodeToString(sum)},
			variables.Variable{Name: name + "-pairs", Kind: variables.Print, Value: pairs})
	}
	return out
}

var sumNames = []string{"sha1", "sha256", "sha384", "sha512"}

// strong are the variables without those whose stand-in is short and stands in the input too, where a place in the output may be
// one of the input's own.
func (j *job) strong(vars []variables.Variable) []variables.Variable {
	weak := map[string]bool{}
	for _, v := range vars {
		if len(v.Value) < weakBelow {
			weak[v.Canon()] = false
		}
	}
	look := func(text string) {
		for w := range weak {
			weak[w] = weak[w] || strings.Contains(text, w)
		}
	}
	if len(weak) > 0 {
		for _, f := range j.ipmi {
			look(strings.ToLower(f.text))
		}
		for _, f := range j.inband {
			look(strings.ToLower(string(f.data)))
		}
		if j.d != nil {
			for _, r := range j.d.Requests {
				if data, err := j.d.Body(r); err == nil {
					look(strings.ToLower(string(data)))
				}
			}
		}
	}
	return slices.DeleteFunc(vars, func(v variables.Variable) bool { return weak[v.Canon()] })
}

// tellPlaces tells n where the places of a document stand.
func tellPlaces(n *variables.Namer, d *document, places []replace.Found) {
	k := 0
	upTo := func(end int, at variables.Place) {
		for ; k < len(places); k++ {
			s, _ := places[k].Place()
			if s >= end {
				return
			}
			if places[k].Value >= 0 {
				n.Saw(places[k].Value, at)
			}
		}
	}
	base := d.at
	if len(base) == 0 {
		base = []string{d.name}
	}
	if d.json {
		var none *rules.Set
		_, _ = none.Scan([]byte(d.text), false, nil, func(l rules.Leaf) error {
			if k < len(places) {
				array := append(make([]bool, len(base)), l.Index...)
				upTo(l.End, variables.Place{Path: slices.Concat(base, l.Names), Array: array})
			}
			return nil
		})
		return
	}
	if strings.HasSuffix(d.name, ".jsonl") {
		upTo(len(d.text)+1, variables.Place{Path: base})
		return
	}
	at := 0
	for line := range strings.Lines(d.text) {
		at += len(line)
		if k == len(places) {
			return
		}
		label, _, _ := strings.Cut(line, ":")
		upTo(at, variables.Place{Path: slices.Concat(base, []string{strings.TrimSpace(label)})})
	}
}
