// SPDX-License-Identifier: BSD-3-Clause

package toolfile

import (
	"errors"
	"time"

	"github.com/sineferro/roost/yamlfile"
)

// ErrInvalid is a file that reads as YAML and is no tool.
var ErrInvalid = errors.New("is not a valid tool")

// Tool is one tool file: a program the roost brings to be tested, how it is built or found, how one run of it is made,
// and the form of what it writes. Exactly one of Build and Prebuilt is given.
type Tool struct {
	APIVersion string    `yaml:"apiVersion"`
	Kind       string    `yaml:"kind"`
	Build      *Build    `yaml:"build"`
	Prebuilt   *Prebuilt `yaml:"prebuilt"`
	Run        Run       `yaml:"run"`
	// Output is "json": standard output is one JSON document; or "text": bytes.
	Output string `yaml:"output"`
}

// Build is how a tool is built from the sources under tools/ into tyto's cache.
type Build struct {
	// Src is the directory under tools/ copied for each build; the tool's own name where it has a directory, else none.
	Src string `yaml:"src"`
	// Steps are argvs run in order, the first element of each looked up on the build's PATH.
	Steps [][]string `yaml:"steps"`
	// Exe is the executable, a clean relative path under the installed directory.
	Exe string `yaml:"exe"`
	// Timeout bounds the whole build; absent, it is 15 minutes.
	Timeout *yamlfile.Duration `yaml:"timeout"`
}

// Prebuilt is a tool already installed on the machine that runs the roost.
type Prebuilt struct {
	Path   string `yaml:"path"`
	SHA256 string `yaml:"sha256"`
}

// Run is how one run is made.
type Run struct {
	// Argv are the arguments after the executable, with placeholders.
	Argv []string `yaml:"argv"`
	// Auth gives, by a step's authentication (basic, session or token), the arguments {auth} stands for.
	Auth map[string][]string `yaml:"auth"`
	// Env are variables set beside the fixed ones.
	Env map[string]string `yaml:"env"`
	// Timeout bounds one run; absent, it is 2 minutes.
	Timeout *yamlfile.Duration `yaml:"timeout"`
}

// The limits on a file: its nodes, the entries of one mapping or sequence, and its nesting. Then what a tool holds: build
// steps, the arguments of one, of a run and of an authentication, the entries of an env and the bytes of one text.
var (
	maxNodes, maxWidth, maxDepth        = 8 << 10, 256, 8
	maxBuildSteps, maxArgv, maxFragment = 16, 64, 16
	maxEnv, maxText                     = 32, 1 << 10
)

// MaxBytes is the most bytes a tool file may hold.
const MaxBytes = 64 << 10

// The bounds of a tool's runs: the longest a build and a run may be given, and what each is without a timeout.
const (
	maxBuildTime, defaultBuildTime = time.Hour, 15 * time.Minute
	maxRunTime, defaultRunTime     = 15 * time.Minute, 2 * time.Minute
)

// Limit is the bound of the whole build.
func (b *Build) Limit() time.Duration {
	if b.Timeout == nil {
		return defaultBuildTime
	}
	return time.Duration(*b.Timeout)
}

// Limit is the bound of one run.
func (r *Run) Limit() time.Duration {
	if r.Timeout == nil {
		return defaultRunTime
	}
	return time.Duration(*r.Timeout)
}

// Read reads one tool file within its limits, refusing one that is not a valid tool.
func Read(data []byte) (*Tool, error) {
	return ReadWithin(data, nil)
}

// ReadWithin is Read charging the file's nodes to shared, when given.
func ReadWithin(data []byte, shared *yamlfile.Reader) (*Tool, error) {
	y := yamlfile.New(yamlfile.Limits{Bytes: MaxBytes, Nodes: maxNodes, Width: maxWidth, Depth: maxDepth,
		KeyWork: 2 * maxWidth * maxWidth})
	var t Tool
	err := y.Document(data, "Tool", &t, nil)
	if err == nil && shared != nil {
		err = shared.Charge(maxNodes - y.NodesLeft())
	}
	if err == nil {
		err = t.valid()
	}
	if err != nil {
		return nil, yamlfile.Refused(ErrInvalid, err, data)
	}
	return &t, nil
}
