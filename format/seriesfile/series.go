// SPDX-License-Identifier: BSD-3-Clause

// Package seriesfile is the series.yaml that lies beside the captures of a series: one BMC captured again and again, while
// somebody makes one trouble after another in its machine. It says what was done before each capture.
package seriesfile

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"

	"go.yaml.in/yaml/v3"

	"github.com/sineferro/libhootl/files/wholefile"
	"github.com/sineferro/roost/internal/fault"
	"github.com/sineferro/roost/yamlfile"
)

// Name is the file's, in the directory that holds the captures.
const Name = "series.yaml"

// ErrInvalid is a file that reads as YAML and is no series.
var ErrInvalid = errors.New("is not a valid series")

// Series is a series file: its captures, in the order they were taken.
type Series struct {
	APIVersion string    `yaml:"apiVersion"`
	Kind       string    `yaml:"kind"`
	Captures   []Capture `yaml:"captures"`
}

// Capture is one capture, and what was done last before it was taken. One at rest has Dir alone.
type Capture struct {
	// Dir is the capture's directory, beside the file.
	Dir string `yaml:"dir"`
	// Trouble names what is tried, the same in each of its rounds, and Fault and Of say what it is: a kind of fault, and the
	// part that has it.
	Trouble string `yaml:"trouble,omitempty"`
	Fault   string `yaml:"fault,omitempty"`
	Of      string `yaml:"of,omitempty"`
	// Round and Step count from 1. The last step of a round is the one that ends the trouble. Every round has the steps of the
	// first, but for the last round of a file, which may have been broken off.
	Round int `yaml:"round,omitempty"`
	Step  int `yaml:"step,omitempty"`
	// Act is what was done, and Signal and Value the reading that it set, where it set one.
	Act    string `yaml:"act,omitempty"`
	Signal string `yaml:"signal,omitempty"`
	Value  string `yaml:"value,omitempty"`
}

// Rest says whether c was taken with nothing done.
func (c Capture) Rest() bool { return c.Trouble == "" }

// The bounds on a file.
const (
	MaxBytes    = 1 << 20
	MaxCaptures = 1 << 10
	maxText     = 256
	maxNodes    = 32 << 10
	maxDepth    = 8
)

var word = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,63}$`)

// Read reads a series file within its limits, refusing one that is not a valid series.
func Read(data []byte) (*Series, error) {
	y := yamlfile.New(yamlfile.Limits{Bytes: MaxBytes, Nodes: maxNodes, Width: MaxCaptures, Depth: maxDepth,
		KeyWork: MaxCaptures * MaxCaptures})
	var s Series
	err := y.Document(data, "Series", &s, nil)
	if err == nil {
		err = s.valid()
	}
	if err != nil {
		return nil, yamlfile.Refused(ErrInvalid, err, data)
	}
	return &s, nil
}

func invalid(at, why string) error { return &fault.Error{Kind: ErrInvalid, At: at, Why: why} }

// New is a series with no capture yet.
func New() *Series { return &Series{APIVersion: "roost/v1", Kind: "Series", Captures: []Capture{}} }

// Write puts the file into dir, whole or not at all. It does not hold the series to the rules of Read, as one that has only begun
// breaks some.
func (s *Series) Write(dir string) error {
	return wholefile.Replace(filepath.Join(dir, Name), func(f *os.File) error {
		e := yaml.NewEncoder(f)
		e.SetIndent(2)
		if err := e.Encode(s); err != nil {
			return err
		}
		return e.Close()
	})
}
