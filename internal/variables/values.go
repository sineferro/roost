// SPDX-License-Identifier: BSD-3-Clause

package variables

import (
	"bytes"
	"encoding/hex"
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"strconv"
	"strings"

	"github.com/sineferro/libhootl/hwid"
	"github.com/sineferro/roost/yamlfile"
)

// MaxValues is the most bytes of a file of values.
const MaxValues = 16 << 20

const valuesKind = "VariableValues"

type valuesDoc struct {
	APIVersion string            `yaml:"apiVersion"`
	Kind       string            `yaml:"kind"`
	Values     map[string]string `yaml:"values"`
}

// ParseValues reads a file of values, by the names of their variables.
func ParseValues(data []byte) (map[string]string, error) {
	var d valuesDoc
	const most = 200000
	limits := yamlfile.Limits{Bytes: MaxValues, Files: 1, Total: MaxValues, Nodes: 2 * most, Width: 2 * most, Depth: 4,
		KeyWork: 1 << 40}
	if err := yamlfile.New(limits).Document(data, valuesKind, &d, nil); err != nil {
		return nil, err
	}
	return d.Values, nil
}

// Values is a file of values with what each variable is now, for a person to change.
func (m *Map) Values() []byte {
	var b bytes.Buffer
	fmt.Fprintf(&b, "apiVersion: %s\nkind: %s\n# Leave out what is to stay as it is.\nvalues:\n", yamlfile.APIVersion, valuesKind)
	for _, v := range m.Variables {
		if !v.Kind.settable() {
			continue
		}
		note := ""
		if v.From != "" {
			note = " # follows from " + v.From + " if it is left out"
		}
		fmt.Fprintf(&b, "  %s: '%s'%s\n", v.Name, strings.ReplaceAll(v.Value, "'", "''"), note)
	}
	return b.Bytes()
}

// With is the variables of m with the values given, by name, and with what follows from them.
func (m *Map) With(given map[string]string) ([]Variable, error) {
	out := slices.Clone(m.Variables)
	at := map[string]int{}
	for i, v := range out {
		at[v.Name] = i
	}
	var errs []error
	for _, name := range sorted(given) {
		i, ok := at[name]
		switch {
		case !ok:
			errs = append(errs, fmt.Errorf("the map has no variable %q", name))
		case out[i].Kind == Print:
			errs = append(errs, fmt.Errorf("%s follows from its certificate and cannot be set", name))
		case out[i].Kind == DN:
			errs = append(errs, fmt.Errorf("%s follows from %s and cannot be set", name, out[i].From))
		default:
			if given[name] == out[i].Value {
				continue
			}
			if err := out[i].Takes(given[name]); err != nil {
				errs = append(errs, err)
			}
			out[i].Value = given[name]
		}
		if len(errs) == maxErrors {
			break
		}
	}
	if err := errors.Join(errs...); err != nil {
		return nil, err
	}
	out = m.Followed(out, given)
	return out, Distinct(out)
}

// Followed is vars, which are those of m with other values, with what follows from one that changed, unless it was given itself.
// Of several hosts' names that would become the same each but the first gets a number.
func (m *Map) Followed(vars []Variable, given map[string]string) []Variable {
	at := map[string]int{}
	for i, v := range vars {
		at[v.Name] = i
	}
	var follow []int
	taken := map[string]bool{}
	for i, v := range vars {
		_, own := given[v.Name]
		if from := at[v.From]; !own && v.From != "" && vars[from].Value != m.Variables[from].Value {
			follow = append(follow, i)
		} else {
			taken[v.Canon()] = true
		}
	}
	for _, i := range follow {
		v := &vars[i]
		from := vars[at[v.From]].Value
		if v.Kind != Host {
			v.Value = following(*v, from)
			continue
		}
		v.Value = hostOf(from, "")
		for n := 2; taken[v.Canon()]; n++ {
			v.Value = hostOf(from, "-"+strconv.Itoa(n))
		}
		taken[v.Canon()] = true
	}
	return vars
}

// hostOf is a host's name that ends in a serial number and then in end, cut to what a name may have.
func hostOf(serial, end string) string {
	name := "host-" + notNamed.ReplaceAllString(strings.ToLower(serial), "-")
	return strings.Trim(name[:min(len(name), rules[Host].Max-len(end))], "-") + end
}

// maxErrors is how many refusals are told at once.
const maxErrors = 20

func sorted(m map[string]string) []string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

// following is the value of v, which is no host's name, once the variable that it follows from has become from.
func following(v Variable, from string) string {
	if v.Kind == DN {
		sep := ","
		if strings.Contains(v.Value, ", ") {
			sep = ", "
		}
		return InDN(from, sep)
	}
	a, err := netip.ParseAddr(v.Value)
	guids := hwid.ReadAny(from).GUIDs()
	if err != nil || len(guids) < 2 {
		return v.Value
	}
	b := a.As16()
	host, err := hex.DecodeString(string(guids[1]))
	if err != nil {
		return v.Value
	}
	copy(b[8:], host)
	return netip.AddrFrom16(b).String()
}

// Distinct refuses variables of which two have one value, as nobody could tell them apart in the output.
func Distinct(vars []Variable) error {
	seen := map[string]string{}
	for _, v := range vars {
		k := v.Canon()
		if o, twice := seen[k]; twice {
			return fmt.Errorf("%s and %s would be the same", o, v.Name)
		}
		seen[k] = v.Name
	}
	return nil
}
