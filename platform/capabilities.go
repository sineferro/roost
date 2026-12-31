// SPDX-License-Identifier: BSD-3-Clause

package platform

import (
	"errors"
	"fmt"
	"reflect"
	"regexp"
	"slices"
	"strings"

	"github.com/sineferro/roost/internal/fault"
	"github.com/sineferro/roost/platform/profile"
)

// Capabilities are the generic behaviours a controller set switches on, each by its name with its parameters, {}
// for none; one not named does not run. A path is absolute, or starts {system} or {manager}: the system resource the
// controller powers, and the manager its capture links as managing it. Every field is a pointer to a type that checks
// its own parameters, and its YAML tag is the capability's name, which is how all else knows it.
type Capabilities struct {
	Reset             *Reset             `yaml:"reset"`
	BootOverride      *BootOverride      `yaml:"boot-override"`
	BootOrder         *BootOrder         `yaml:"boot-order"`
	MirroredBootOrder *MirroredBootOrder `yaml:"mirrored-boot-order"`
	StagedSettings    *StagedSettings    `yaml:"staged-settings"`
	StoredSettings    *StoredSettings    `yaml:"stored-settings"`
	PostCode          *PostCode          `yaml:"post-code"`
	VirtualMedia      *VirtualMedia      `yaml:"virtual-media"`
	NetworkLinks      *NetworkLinks      `yaml:"network-links"`
	// PasswordKeepsSessions leaves an account's sessions in place when its password changes, for a machine
	// characterised that way; without it a change ends them.
	PasswordKeepsSessions *PasswordKeepsSessions `yaml:"password-keeps-sessions"`
	// ResetKeepsSessions leaves the Redfish sessions in place across a reset of the exposing controller, for a machine
	// characterised that way, whose service saves them as it exits cleanly; without it a reset ends them. It holds for
	// the operator's reset, the manager's graceful restart and a Cold Reset over IPMI. A forced restart, a loss of AC, a
	// factory default, the boot of a controller whose own image was dark until its part was replaced, a restart of one
	// that its load had hung and a reset that finds the service stuck are no clean exit, and end them all the same, as do
	// a move to another level and the node's own restart after a panic. No reset keeps an IPMI session.
	ResetKeepsSessions *ResetKeepsSessions `yaml:"reset-keeps-sessions"`
	// Desync makes the controller report state out of step with the machine's, for the effects it names.
	Desync *Desync `yaml:"desync"`
	// SurfaceLife gives each surface of the exposing controller a life of its own.
	SurfaceLife *SurfaceLife `yaml:"surface-life"`
	// Ladder gives the controller a load ladder, which its load climbs and falls.
	Ladder *Ladder `yaml:"load"`
	// FirmwareUpdate takes a firmware image pushed to the update service.
	FirmwareUpdate *FirmwareUpdate `yaml:"firmware-update"`
	// Attestation measures the parts it names from the machine and shows the symptoms an operator arms on them. A part's
	// integrity resource shows its measurements as captured while its serial and the active versions of its firmware are
	// those the node started with, and drawn from them once either moves. An integrity resource it does not name is
	// served as captured.
	Attestation *Attestation `yaml:"attestation"`
	// EventLog grows the controller's logs, by a model of each. A log starts with the entries its capture holds, oldest
	// first, and appends what the alarms of the hardware file have it say and an entry at each event of the controller's
	// own that its triggers match, dated by the controller's clock, which is the node's until a client sets it over IPMI
	// or at its DateTime; an operator's act appends one by its name. The DateTime of its service shows that clock, where no
	// client writes it. A log the set does not name is served as captured and never grows. Every whole number under it, as
	// capacity, sensorNumber and eventType, is decimal digits with no leading zero, or 0x and lowercase hexadecimal digits:
	// 1_000, +8 and 010 are refused. Two logs whose service names one LogService are refused, by roost check, and by a
	// controller where {system} or {manager} makes them one path.
	EventLog *EventLog `yaml:"event-log"`
	// EventService sends what the event logs append as events, by push and on a stream: to each destination subscribed
	// in the subscriptions its captured event service links, and to each client of its captured server-sent event
	// stream. A push that fails is tried again as the captured service states it.
	EventService *EventService `yaml:"event-service"`
	// CertificateReplace replaces the certificate the controller's Redfish service presents, and keeps its private key,
	// in clear, in every snapshot until a factory default. It takes the certificate service's ReplaceCertificate action
	// at the target the captured service advertises, for the certificate at Certificate: a CertificateString holding a
	// PEM certificate and its matching private key, an RSA key of 2048 to 8192 bits, an ECDSA key on P-256, P-384 or
	// P-521, or an Ed25519 key. Each new connection is presented the replacement; one already open keeps its own. A
	// replacement survives a reset, and refuses a move to a level whose set does not replace that certificate until a
	// factory default restores the captured one. No refusal quotes a value.
	CertificateReplace *CertificateReplace `yaml:"certificate-replace"`
	// MachineActs has the writes it states do machine acts.
	MachineActs *MachineActs `yaml:"machine-acts"`
	Choices     *Choices     `yaml:"choices"`
	// Certificates holds the certificates that a client posts.
	Certificates *Certificates `yaml:"certificates"`
}

// param is what every capability's parameters do: hold themselves to their forms.
type param interface{ check() error }

var paramType = reflect.TypeFor[param]()

// walkCapabilities is the capability names of t, a struct whose every field is an exported pointer to a param, tagged
// with a name no other field has, in field order. It reads types alone, so a field no value reaches still fails.
func walkCapabilities(t reflect.Type) ([]string, error) {
	if t.Kind() != reflect.Struct {
		return nil, errors.New("not a struct")
	}
	var names []string
	for f := range t.Fields() {
		name, _, _ := strings.Cut(f.Tag.Get("yaml"), ",")
		switch {
		case !f.IsExported():
			return nil, fmt.Errorf("field %s is not exported", f.Name)
		case f.Type.Kind() != reflect.Pointer || !f.Type.Implements(paramType):
			return nil, fmt.Errorf("field %s is not a pointer to a param", f.Name)
		case name == "" || name == "-":
			return nil, fmt.Errorf("field %s has no name", f.Name)
		case slices.Contains(names, name):
			return nil, fmt.Errorf("field %s repeats the name %s", f.Name, name)
		}
		names = append(names, name)
	}
	return names, nil
}

var capabilityNames = func() []string {
	names, err := walkCapabilities(reflect.TypeFor[Capabilities]())
	if err != nil {
		panic("platform: " + err.Error())
	}
	return names
}()

// CapabilityNames are the names of every capability a set may switch on, in the order Capabilities declares them.
func CapabilityNames() []string { return slices.Clone(capabilityNames) }

// On is the names of the capabilities c switches on, in the order Capabilities declares them.
func (c Capabilities) On() []string {
	var on []string
	v := reflect.ValueOf(c)
	for i, name := range capabilityNames {
		if !v.Field(i).IsNil() {
			on = append(on, name)
		}
	}
	return on
}

// check holds each capability the set names to its parameters' forms.
func (c Capabilities) check() error {
	v := reflect.ValueOf(c)
	for i, name := range capabilityNames {
		if p := v.Field(i); !p.IsNil() {
			if err := p.Interface().(param).check(); err != nil {
				return fault.Under(err, "capabilities/"+name)
			}
		}
	}
	return nil
}

// refuse is the refusal of what is at at for why, where it is broken.
func refuse(broken bool, at, why string) error {
	if !broken {
		return nil
	}
	return &fault.Error{Kind: ErrMalformed, At: at, Why: why}
}

// The causes that several values are refused for.
const (
	noPath    = "no path under the service root, {system} or {manager}"
	noPointer = "no pointer of a member"
	noValue   = "empty, or over 512 bytes"
	noID      = "no plain name of letters, digits, _ and -"
	noMessage = "no id of a message"
	repeated  = "given twice"
)

// pathAt refuses a path at at that is none, or is left out where it is needed.
func pathAt(at, p string, needed bool) error {
	return refuse((needed || p != "") && !atPath(p), at, noPath)
}

// pointerAt refuses a pointer at at that is none, or is left out where it is needed.
func pointerAt(at, p string, needed bool) error {
	return refuse((needed || p != "") && !atPointer(p), at, noPointer)
}

// word refuses a text at at that is none of words, of which an empty one stands for the key left out.
func word[T ~string](at string, text T, words []T) error {
	if slices.Contains(words, text) {
		return nil
	}
	known := slices.DeleteFunc(slices.Clone(words), func(w T) bool { return w == "" })
	return refuse(true, at, "none of "+strings.Trim(strings.Join(strings.Fields(fmt.Sprint(known)), ", "), "[]"))
}

// list refuses a list at key that holds more than most items, or an item that why refuses by a word of its own.
func list(key string, items []string, most int, why func(string) string) error {
	if len(items) > most {
		return refuse(true, "/"+key, fmt.Sprintf("more than %d items", most))
	}
	return fault.Each(key, items, func(s string) error { w := why(s); return refuse(w != "", "", w) })
}

// texts refuses a list at key of too many values, or of one that is none.
func texts(key string, vs []string) error {
	return list(key, vs, maxCapEntries, func(v string) string { return unless(value(v), noValue) })
}

// unless is why where ok does not hold.
func unless(ok bool, why string) string {
	if ok {
		return ""
	}
	return why
}

// once refuses a list at key that holds an item twice.
func once(key string, items []string) error {
	for i, s := range items {
		if slices.Contains(items[:i], s) {
			return fault.Under(refuse(true, "", repeated), key, i)
		}
	}
	return nil
}

// NetworkLinks shows each interface of Collection, the system's EthernetInterfaces where not given, with the LinkStatus
// LinkDown while its cable is pulled, and as captured otherwise. An interface whose captured body holds no LinkStatus, or
// a null one, is shown as captured.
type NetworkLinks struct {
	Collection string `yaml:"collection"`
}

func (n *NetworkLinks) check() error { return pathAt("/collection", n.Collection, false) }

// PasswordKeepsSessions takes no parameters.
type PasswordKeepsSessions struct{}

func (*PasswordKeepsSessions) check() error { return nil }

// ResetKeepsSessions takes no parameters.
type ResetKeepsSessions struct{}

func (*ResetKeepsSessions) check() error { return nil }

var (
	taskType    = regexp.MustCompile(`^#[A-Za-z]+\.v[0-9]+_[0-9]+_[0-9]+\.[A-Za-z]+$`)
	taskVersion = regexp.MustCompile(`\.v([0-9]+)_([0-9]+)_`)
	messageName = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9._]{0,127}$`)
)

// The bounds on a set's capabilities: the entries of one list or map, and the bytes of one value.
const maxCapEntries, maxCapValue = 64, 512

var (
	// A capability's path and pointer are held to what any place of a roost is.
	atPath, atPointer = profile.IsPath, profile.IsPointer
)

func value(v string) bool { return v != "" && len(v) <= maxCapValue }

// CertificateReplace takes the certificate service's ReplaceCertificate action, at the target the captured service
// advertises, for the captured certificate at Certificate, the one the Redfish service presents, which its
// CertificateUri must name: a CertificateString holding a PEM certificate and its private key, which must match, an
// RSA key of 2048 to 8192 bits, or an ECDSA key on P-256, P-384 or P-521, or an Ed25519 key, in a leaf whose key
// usage, where stated, signs; every certificate after it must parse, with an RSA key of at most 8192 bits. No refusal
// of the action, or of a write to the certificate, quotes a value. The certificate is read back at Certificate and
// presented to each new connection; a connection already open keeps its own, and a session from before the change is
// not resumed. The replacement survives a reset
// and is kept in snapshots, key included; a factory default restores the captured certificate, and the node's own
// certificate is presented again. Like any stored value, a replacement refuses a move to a level whose set does not
// replace that certificate, until a factory default clears it.
type CertificateReplace struct {
	// Certificate is the path of the captured certificate the service presents; `{manager}` or `{system}` may start it.
	Certificate string `yaml:"certificate"`
}

func (c *CertificateReplace) check() error { return pathAt("/certificate", c.Certificate, true) }
