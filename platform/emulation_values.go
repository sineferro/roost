// SPDX-License-Identifier: BSD-3-Clause

package platform

import (
	"errors"
	"strconv"
	"strings"

	"github.com/sineferro/roost/yamlfile"
	"go.yaml.in/yaml/v3"
)

// EnvSet is the variables of an environment, in the order the file gives them.
type EnvSet []EnvVar

// EnvVar is one variable.
type EnvVar struct {
	Name  string
	Value EnvValue
}

// EnvValue is a variable's value: a text, or the address of a port of the recipe's network (MAC is then its name).
type EnvValue struct {
	Text string
	MAC  string
}

// Size is a number of bytes, written as a whole number (decimal or hex) or as a whole number of KiB, MiB or GiB.
type Size int64

var errSize = errors.New("a size that is no whole number of bytes, KiB, MiB or GiB")

// UnmarshalYAML reads a Size.
func (s *Size) UnmarshalYAML(n *yaml.Node) error {
	var v any
	if err := n.Decode(&v); err != nil {
		return err
	}
	switch v := v.(type) {
	case int:
		// As every number of a roost is: 010 would be 8.
		if _, ok := yamlfile.Whole(n); !ok {
			return errSize
		}
		*s = Size(v)
		return nil
	case string:
		for suffix, unit := range map[string]int64{"KiB": 1 << 10, "MiB": 1 << 20, "GiB": 1 << 30} {
			if num, ok := strings.CutSuffix(v, suffix); ok {
				k, err := strconv.ParseInt(num, 10, 64)
				// Bounded on both sides before the product, which would wrap a large negative round to a size.
				if err != nil || k < 1 || k > 1<<62/unit {
					return errSize
				}
				*s = Size(k * unit)
				return nil
			}
		}
	}
	return errSize
}

// Value is a value handed to the emulator by name: a bool is "on" or "off", a whole number its digits, a text itself.
type Value string

var errValue = errors.New("a value that is no bool, whole number or text")

// UnmarshalYAML reads a Value.
func (x *Value) UnmarshalYAML(n *yaml.Node) error {
	var v any
	if err := n.Decode(&v); err != nil {
		return err
	}
	switch v := v.(type) {
	case bool:
		*x = "off"
		if v {
			*x = "on"
		}
	case int:
		if _, ok := yamlfile.Whole(n); !ok {
			return errValue
		}
		*x = Value(strconv.Itoa(v))
	case string:
		*x = Value(v)
	default:
		return errValue
	}
	return nil
}

var errEnvValue = errors.New("a variable that is no text and no address of a port")

// UnmarshalYAML reads an EnvValue.
func (v *EnvValue) UnmarshalYAML(n *yaml.Node) error {
	if n.Kind == yaml.MappingNode {
		var m struct {
			MAC string `yaml:"mac"`
		}
		if err := n.Decode(&m); err != nil || m.MAC == "" {
			return errEnvValue
		}
		*v = EnvValue{MAC: m.MAC}
		return nil
	}
	var text string
	if n.Kind != yaml.ScalarNode || n.Decode(&text) != nil {
		return errEnvValue
	}
	*v = EnvValue{Text: text}
	return nil
}

// UnmarshalYAML reads an EnvSet, keeping the order of the file.
func (e *EnvSet) UnmarshalYAML(n *yaml.Node) error {
	if n.Kind != yaml.MappingNode {
		return errEnvValue
	}
	out := make(EnvSet, 0, len(n.Content)/2)
	for name, value := range yamlfile.Pairs(n) {
		var v EnvValue
		if err := value.Decode(&v); err != nil {
			return err
		}
		out = append(out, EnvVar{Name: name.Value, Value: v})
	}
	*e = out
	return nil
}

// MaxWritten is the most that building a recipe's drives may write in all. A check holds the recipe's flashes to it; what
// an eMMC's pieces write is known only as its drive is built.
const MaxWritten Size = 16 << 30

// ParseSize reads a size as an emulation file writes one.
func ParseSize(text string) (Size, error) {
	var s Size
	err := s.UnmarshalYAML(&yaml.Node{Kind: yaml.ScalarNode, Value: text})
	return s, err
}

// MarshalYAML writes a size in the largest unit that holds it whole.
func (s Size) MarshalYAML() (any, error) {
	for _, u := range []struct {
		suffix string
		n      Size
	}{{"GiB", 1 << 30}, {"MiB", 1 << 20}, {"KiB", 1 << 10}} {
		if s >= u.n && s%u.n == 0 {
			return strconv.FormatInt(int64(s/u.n), 10) + u.suffix, nil
		}
	}
	return int64(s), nil
}

// MarshalYAML writes the variables as a mapping in their order.
func (e EnvSet) MarshalYAML() (any, error) {
	n := &yaml.Node{Kind: yaml.MappingNode}
	for _, v := range e {
		var value yaml.Node
		var from any = v.Value.Text
		if v.Value.MAC != "" {
			from = map[string]string{"mac": v.Value.MAC}
		}
		if err := value.Encode(from); err != nil {
			return nil, err
		}
		n.Content = append(n.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: v.Name}, &value)
	}
	return n, nil
}
