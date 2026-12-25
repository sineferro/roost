// SPDX-License-Identifier: BSD-3-Clause

package machinefile

import (
	"errors"

	"go.yaml.in/yaml/v3"

	"github.com/sineferro/roost/identity"
	"github.com/sineferro/roost/yamlfile"
)

// The limits on a file: its bytes, its nodes, the entries of one mapping or sequence, and its nesting. The node bound
// allows a node for every 16 bytes, so that the bytes bind first on a file of realistic bodies. Then what a machine holds:
// its switches, the marks on a resource, and the bytes in one of its short fields, which a header and an error object are
// made of, and in a body an answer repeats; its resources and failures are lists, which the width bounds.
var (
	maxFile, maxNodes, maxWidth, maxDepth    = MaxBytes, 2 << 20, 16 << 10, 64
	maxSwitches, maxShort, maxMarks, maxBody = 16, 256, 8, 4 << 10
)

// MaxBytes is the most bytes a machine file may hold. A machine that holds a whole service's resource tree is far larger
// than one written by hand: thousands of resources, megabytes of text, single bodies of hundreds of KiB. The bound is
// sized so that such a tree fits several times over.
const MaxBytes = 32 << 20

// ErrInvalid is a file that reads as YAML and is no machine.
var ErrInvalid = errors.New("is not a valid machine")

// Divergences is the need of a platform tree whose register lists a divergence. roost derives it from the tree.
const Divergences = "divergences"

// FirmwareSteps is the need of a platform tree with a firmware step graph. roost derives it from the tree.
const FirmwareSteps = "firmware-steps"

// encodings are the answer encodings a controller may name; "" takes the first, compact.
var encodings = []string{"", "compact", "sorted", "indented"}

// NeedIPMI is the need of a platform tree that serves IPMI over LAN at a bundle. roost derives it from the tree.
const NeedIPMI = "ipmi"

// Features are what a machine's shape may give a case to need, beside the capabilities its platform tree names; Offers
// derives each of them.
var Features = []string{"relay", "relays", "ports", "sensors", "metric-report", "host-off", Divergences, FirmwareSteps,
	NeedIPMI}

// Machine is one machine file: the oracle a case builds its fixture from, and the capture a platform tree's set names. It is
// data as written: a resource, failure or edit with a condition is there only in the variants that meet it.
type Machine struct {
	APIVersion string `yaml:"apiVersion"`
	Kind       string `yaml:"kind"`
	// Family and Platform name the family and the platform tree a run of it uses; Platform is optional.
	Family   string `yaml:"family"`
	Platform string `yaml:"platform"`
	// PlatformID is the platform id a capture of it records.
	PlatformID string `yaml:"platformId"`
	// Switches name its variants: a condition holds a switch on, or with a ! before it, off.
	Switches []string `yaml:"switches"`
	// Identity are the identifying values its bodies hold, which a plant may replace.
	Identity   []Identity             `yaml:"identity"`
	Styles     map[string]AnswerStyle `yaml:"styles"`
	Errors     map[string]ErrorForm   `yaml:"errors"`
	ErrorCodes ErrorCodes             `yaml:"errorCodes"`
	Answers    Answers                `yaml:"answers"`
	HostOff    *HostOff               `yaml:"hostOff"`
	Resources  []Resource             `yaml:"resources"`
	Failures   []Failure              `yaml:"failures"`
}

// Identity is an identifying value of a class.
type Identity struct {
	Class identity.Class `yaml:"class"`
	Value string         `yaml:"value"`
}

// Skew is how far behind its true time a style's Date runs: Behind, and up to Spread more, each in whole seconds.
type Skew struct {
	Behind yamlfile.Duration `yaml:"behind"`
	Spread yamlfile.Duration `yaml:"spread"`
}

// AnswerStyle is how one style, a name the machine picks, writes its answers.
type AnswerStyle struct {
	// Encoding is compact (the default), sorted (every object by member name) or indented, by Indent spaces, 1 to 8
	// (two where not given).
	Encoding    string     `yaml:"encoding"`
	Indent      *int       `yaml:"indent"`
	ETag        *ETag      `yaml:"etag"`
	ContentType string     `yaml:"contentType"`
	Headers     [][]string `yaml:"headers"`
	Skew        *Skew      `yaml:"skew"`
}

// ETag is a controller's ETag: its hex digits from a hash of the body (of the path and the body when withPath), or
// drawn from the seed when seeded or the body is not JSON; quoted, and weak, as the controller writes it.
type ETag struct {
	Seeded   bool `yaml:"seeded"`
	WithPath bool `yaml:"withPath"`
	Digits   int  `yaml:"digits"`
	Upper    bool `yaml:"upper"`
	Quoted   bool `yaml:"quoted"`
	Weak     bool `yaml:"weak"`
	InBody   bool `yaml:"inBody"`
}

// ErrorForm is how an answer of one kind that is not a resource is written: its head and its body when none is given.
type ErrorForm struct {
	ContentType string     `yaml:"contentType"`
	Headers     [][]string `yaml:"headers"`
	Body        string     `yaml:"body"`
}

// ErrorCodes is the error object's codes: the prefixes of its code and of each message's id, and its message.
type ErrorCodes struct {
	Code      string `yaml:"code"`
	MessageID string `yaml:"messageId"`
	Message   string `yaml:"message"`
}

// ErrorObject is the error object an answer carries: the code and the Base registry message it names, and the
// message's arguments, in which ${path} is the path asked for.
type ErrorObject struct {
	Code      string   `yaml:"code"`
	MessageID string   `yaml:"messageId"`
	Args      []string `yaml:"args"`
}

// Answer is a status written in an error form, with a given body or an error object, and headers put first.
type Answer struct {
	Status int          `yaml:"status"`
	Form   string       `yaml:"form"`
	Body   string       `yaml:"body"`
	Error  *ErrorObject `yaml:"error"`
	First  [][]string   `yaml:"first"`
}

// Answers are the BMC's answers to what is not a resource as it stands.
type Answers struct {
	Unauthorized *Answer `yaml:"unauthorized"`
	// Missing is the answer to a path the BMC does not have, by the prefix it falls under, the first that does.
	Missing []struct {
		Under string `yaml:"under"`
		Form  string `yaml:"form"`
	} `yaml:"missing"`
	// Select names the members a $select answers with; Top answers a $top; Only and Expand say whether only and
	// $expand are answered; NotModified are the paths a matching If-None-Match answers 304, and its form.
	Select      []string `yaml:"select"`
	Top         *Answer  `yaml:"top"`
	Only        bool     `yaml:"only"`
	Expand      bool     `yaml:"expand"`
	NotModified *struct {
		Form  string   `yaml:"form"`
		Paths []string `yaml:"paths"`
	} `yaml:"notModified"`
}

// HostOff is the machine with its host off: the controllers that go dark, whose resources the others link answering
// in an error form, and the edits to what still answers.
type HostOff struct {
	Dark   []string `yaml:"dark"`
	Status int      `yaml:"status"`
	Form   string   `yaml:"form"`
	Edits  []struct {
		When    []string  `yaml:"when"`
		Path    string    `yaml:"path"`
		Pointer string    `yaml:"pointer"`
		Value   yaml.Node `yaml:"value"`
	} `yaml:"edits"`
}

// Resource is one resource: a body as given, one under the head its DMTF schema's builder writes, a collection, or
// a text.
type Resource struct {
	When        []string    `yaml:"when"`
	Path        string      `yaml:"path"`
	Style       string      `yaml:"style"`
	Allow       string      `yaml:"allow"`
	HeaderTags  []string    `yaml:"marks"`
	Build       string      `yaml:"build"`
	Version     string      `yaml:"version"`
	Body        yaml.Node   `yaml:"body"`
	Text        string      `yaml:"text"`
	ContentType string      `yaml:"contentType"`
	Collection  *Collection `yaml:"collection"`
}

// Collection is a resource collection, its members listed in order.
type Collection struct {
	Type        string   `yaml:"type"`
	Name        string   `yaml:"name"`
	Members     []string `yaml:"members"`
	Undescribed bool     `yaml:"undescribed"`
}

// Failure is a path the BMC answers with an error, in an error form.
type Failure struct {
	When   []string     `yaml:"when"`
	Path   string       `yaml:"path"`
	Status int          `yaml:"status"`
	Form   string       `yaml:"form"`
	Body   string       `yaml:"body"`
	Error  *ErrorObject `yaml:"error"`
}
