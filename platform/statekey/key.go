// SPDX-License-Identifier: BSD-3-Clause

package statekey

import (
	"errors"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

// Key names one piece of machine state, and is the key of a platform's initial state. Parse is the one reader
// of a key's text, and the constructors below are the only writers. The text is the key's spelling on disk:
//
//	q:<id>                                a signal quantity, or a part's identity
//	i:<id>                                the value a signal was given from outside the machine, held once it was
//	f:<target>.<fault>                    a fault on a target, held while it is set
//	l:<signal>.<limit>                    a limit that a signal's reading passed, held while it is past it
//	m:<signal>.<limit>                    the metal's own number of a limit whose threshold is another now, held while it is
//	a:<alarm>                             an alarm that an operator set or changed, and what it is
//	a:<alarm>:<key>                       an alarm that stands by a key of the machine, held while it does
//	<owner>.<region or item>              a region of the node, a computer or a component, or an item of a computer's mailbox
//	<computer>.staged.<name>              a setting staged for the next POST
//	<computer>.setting.<name>             a setting applied
//	<computer>.media.<slot>               an image attached to a virtual media slot
//	<computer>.cable.<port>               a network cable pulled out of a port, held while it is out
//	<computer>.link-down.<port>           a network port whose link its other end keeps down, held while it does
//	<component>.<firmware>.<slot>         a firmware slot, active, pending or applying
//	<component>.<choice>.<slot>           a choice's value, active or pending, or how many of its resets have passed
type Key string

// String is the key's text.
func (k Key) String() string { return string(k) }

// ErrKey is a text that is no machine key.
var ErrKey = errors.New("statekey: not a machine key")

// KeyClass is the kind of state a key names.
type KeyClass uint8

// The classes a key has.
const (
	QuantityKey KeyClass = iota + 1
	FaultKey
	RegionKey
	SlotKey
	StagedKey
	SettingKey
	MediaKey
	CableKey
	LinkDownKey
	InputKey
	LimitKey
	AlarmSetKey
	AlarmKey
	MetalLimitKey
)

// Words of the key grammar: Unit, the owner of the whole unit's own state, which keys spell "node"; the regions and
// mailbox items an owner holds; and the slots of a firmware kind.
const (
	Unit         = "node"
	PowerRegion  = "power"
	BootProgress = "boot-progress"
	// BootProgressSince is the region holding when a computer's boot progress last changed, in RFC 3339 UTC, with
	// the fraction of its second, and what each RTC was ahead of the node's clock then, which StampOf reads.
	BootProgressSince = "boot-progress-since"
	// Resets is the region holding a count that moves with every reset of a computer and every time its power goes, and
	// with nothing else. There is none before the first.
	Resets = "resets"
	// Supplies is the region holding a count that moves each time a component the machine was told to count gets its own power
	// back: AC restored or cycled, a reseat, or being put back. There is none before the first.
	Supplies = "supplies"
	// Renewed is the region that marks a component as another than the machine started with, held once it was replaced.
	Renewed = "renewed"
	// OSResponse is the region holding how a computer's OS answers a graceful request, where the operator set it.
	OSResponse = "os-response"
	Active     = "active"
	Pending    = "pending"
	// Activation is the region a statechart holds a part's firmware activation in.
	Activation = "firmware-activation"
	// ClockOffset is the region holding how far ahead of the node's clock a computer's RTC is.
	ClockOffset = "clock-offset"

	// LinkSet is the region holding the width, in lanes, a component's link is set to train at, and LinkWidth the width
	// it shows: the set width, capped by the faults standing on the part. HealthRegion is the health a component shows,
	// and KeptHealth the health a resource that keeps one after its condition ends shows of it.
	LinkSet      = "link-set"
	LinkWidth    = "link-width"
	HealthRegion = "health"
	KeptHealth   = "health-kept"
	// Condition is the health that the operator gave a part or a computer whose health an alarm may worsen, and HealthRollup the
	// worst health of an owner and of all that it carries.
	Condition    = "condition"
	HealthRollup = "health-rollup"

	// Applying is the slot an image is held in while a flash writes it, which no roost states and no one but the
	// machine writes: its apply ends it, or an interruption does.
	Applying = "applying"

	// Passed is the slot that holds how many of the resets a pending choice waits for have passed, while any has. No roost
	// states it and no one but the machine writes it.
	Passed = "passed"

	// Halted is the region holding why a computer that has power runs nothing: the key that keeps it from running, or
	// Installing. Other words may come, for other causes.
	Halted = "halted"
	// Installing is the word of Halted while an image is being installed on the computer.
	Installing = "install"

	// UnitPower is the key of the whole unit's power region, the one a machine's AC state is held in.
	UnitPower Key = Unit + "." + PowerRegion
)

// A computer's mailbox holds its boot request under Region(computer, item): the target, the mode, the boot
// entry a one-time next-boot target names, and whether the request is Once, Continuous or Disabled.
const (
	BootTarget  = "boot-target"
	BootMode    = "boot-mode"
	BootNext    = "boot-next"
	BootEnabled = "boot-enabled"
)

// The mailbox also holds the boot entry order the computer's firmware reads, as a JSON array of the entries, the
// target the last boot complete consumed, with the boot entry a next-boot target named, the target that boot
// ignored, booting the default device, where it ignored it, the part whose image change last emptied the settings
// staged for the computer, and the message the last apply of them failed with, until one succeeds.
const (
	BootEntries      = "boot-order"
	BootConsumed     = "boot-consumed"
	BootConsumedNext = "boot-consumed-next"
	BootIgnored      = "boot-ignored"
	SettingsEmptied  = "settings-emptied"
	ApplyFailed      = "apply-failed"
)

// The words of the machine's own vocabulary. The node's power region has its own states, a computer's four, and
// a computer's boot request is Once, Continuous or Disabled; a boot progress that has not started is BootNone.
// Every surface maps these to its own words, and none is spelled as one.
const (
	ACOff   = "ac-off"
	Standby = "standby"
	Main    = "main"

	PowerOff    = "off"
	PoweringOn  = "powering-on"
	PowerOn     = "on"
	PoweringOff = "powering-off"

	Once       = "once"
	Continuous = "continuous"
	Disabled   = "disabled"

	// BootNone is the boot progress of a computer that power loss or a reset has sent back to the start.
	BootNone = "none"
)

// The closed word lists of the machine, which the golden holds it to.
var (
	// UnitStates are the states of the unit's power region.
	UnitStates = []string{ACOff, Standby, Main}
	// PowerStates are the states of a computer's or a component's power region.
	PowerStates = []string{PowerOff, PoweringOn, PowerOn, PoweringOff}
	// Enablements are the states of a boot request's enablement.
	Enablements = []string{Once, Continuous, Disabled}
	// Healths are the healths a part shows and keeps, best first.
	Healths = []string{HealthOK, HealthWarning, HealthCritical}
	// RegionWords are the words a region of a chart or of a computer's own state may be.
	RegionWords = []string{PowerRegion, BootProgress, BootProgressSince, OSResponse, Activation, LinkSet, LinkWidth,
		HealthRegion, KeptHealth, Condition, HealthRollup, Resets, Supplies, Renewed, ClockOffset, Halted}
	// ItemWords are the words of a computer's mailbox.
	ItemWords = []string{BootTarget, BootMode, BootNext, BootEnabled, BootEntries, BootConsumed, BootConsumedNext,
		BootIgnored, SettingsEmptied, ApplyFailed}
	// FaultWords are the faults a target may have.
	FaultWords = []string{FaultAbsent, FaultPostHang, FaultHold, FaultOffset, FaultDark, FaultFallback, FaultMisseat,
		FaultUnconsumed, FaultIgnoreOverride, FaultNoBoot, FaultApplyFails}
	// Slots are the slots of a firmware kind.
	Slots = []string{Active, Pending}
	// ClassWords are the words that start a setting, staged or applied, a media slot, a cable or a port's
	// link, after a computer.
	ClassWords = []string{stagedWord, settingWord, mediaWord, cableWord, linkDownWord}
)

// The words of a part's health.
const (
	HealthOK       = "ok"
	HealthWarning  = "warning"
	HealthCritical = "critical"
)

// The faults a target may have, by the word a fault key ends in; FaultHold and FaultOffset are a signal's.
const (
	FaultAbsent   = "absent"
	FaultPostHang = "post-hang"
	FaultMisseat  = "misseat"
	FaultHold     = "hold"
	FaultOffset   = "offset"
	// FaultDark is a part a flash left dead until it is replaced, and FaultFallback a part whose last flash was
	// interrupted and left it on its other image until a flash completes or it is replaced. Neither is set by a Fault.
	FaultDark     = "dark"
	FaultFallback = "fallback"
	// The faults a host takes besides a hung POST, each until it is cleared: its POST leaves the settings staged for it
	// unapplied, the next boot that consumes a boot request boots the default device instead (a fault spent by that boot),
	// its POST finds nothing to boot and ends at the host's no-boot state, or its next POST that has settings staged fails
	// to apply them, a fault spent by that POST.
	FaultUnconsumed     = "settings-unconsumed"
	FaultIgnoreOverride = "override-ignored-once"
	FaultNoBoot         = "no-bootable-device"
	FaultApplyFails     = "settings-apply-fails"
)

// The limits that a signal may have, by the word that a limit's key ends in.
const (
	LowerFatal    = "lower-fatal"
	LowerCritical = "lower-critical"
	LowerCaution  = "lower-caution"
	UpperCaution  = "upper-caution"
	UpperCritical = "upper-critical"
	UpperFatal    = "upper-fatal"
)

// Limits are the limits that a signal may have, from the lowest to the highest.
var Limits = []string{LowerFatal, LowerCritical, LowerCaution, UpperCaution, UpperCritical, UpperFatal}

// The words of the hysteresis of a signal's upper limits and of its lower ones, by which keys tell one that was given another.
const (
	UpperHysteresis = "upper-hysteresis"
	LowerHysteresis = "lower-hysteresis"
)

// HysteresisOf is the word of the hysteresis that a limit has.
func HysteresisOf(limit string) string {
	if strings.HasPrefix(limit, "upper-") {
		return UpperHysteresis
	}
	return LowerHysteresis
}

// LimitHealth is the health that a passed limit means for the sensor alone: a caution is a warning, any other is critical.
func LimitHealth(limit string) string {
	if limit == LowerCaution || limit == UpperCaution {
		return HealthWarning
	}
	return HealthCritical
}

// MaxText is the most bytes a key has.
const MaxText = 4 << 10

// The words that name a part's identity after the part: mac with a port after it, and guid with one or without.
const (
	serialWord     = "serial"
	partNumberWord = "part-number"
	uuidWord       = "uuid"
	macWord        = "mac"
	guidWord       = "guid"
)

const (
	stagedWord   = "staged"
	settingWord  = "setting"
	mediaWord    = "media"
	cableWord    = "cable"
	linkDownWord = "link-down"
)

// name is a computer, component, kind, class, firmware kind, region or constraint: keys are built from these with dots, so
// none may hold one.
var name = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]*$`)

// IsName says whether s is a plain name, as a key's owner and words are.
func IsName(s string) bool { return name.MatchString(s) }

// IsHoleText says whether a hole of a stated row may write s into a key: the characters of names and of the dots between them.
func IsHoleText(s string) bool {
	return strings.Trim(s, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789_.-") == ""
}

// Parts are what a key names: its class, and the owner, the name and the slot Owner, Name and Slot give.
type Parts struct {
	Class       KeyClass
	Owner, Name string
	Slot        string
}

// decode reads the text of a key, and says whether it is one.
func decode(s string) (p Parts, ok bool) {
	if len(s) > MaxText || !utf8.ValidString(s) {
		return p, false
	}
	if id, is := strings.CutPrefix(s, "q:"); is {
		return Parts{Class: QuantityKey, Name: id}, id != ""
	}
	if id, is := strings.CutPrefix(s, "i:"); is {
		return Parts{Class: InputKey, Name: id}, id != ""
	}
	if rest, is := strings.CutPrefix(s, "f:"); is {
		i := strings.LastIndexByte(rest, '.')
		if i < 0 {
			return p, false
		}
		target, fault := rest[:i], rest[i+1:]
		return Parts{Class: FaultKey, Owner: target, Name: fault},
			slices.Contains(FaultWords, fault) && (onSignal(fault) && target != "" || IsName(target))
	}
	if rest, is := strings.CutPrefix(s, "l:"); is {
		signal, limit, ok := CutLimit(rest)
		return Parts{Class: LimitKey, Owner: signal, Name: limit}, ok
	}
	if rest, is := strings.CutPrefix(s, "m:"); is {
		signal, limit, ok := CutLimit(rest)
		return Parts{Class: MetalLimitKey, Owner: signal, Name: limit}, ok
	}
	if rest, is := strings.CutPrefix(s, "a:"); is {
		alarm, by, stands := strings.Cut(rest, ":")
		if !stands {
			return Parts{Class: AlarmSetKey, Owner: alarm}, IsName(alarm)
		}
		_, ok := decode(by)
		return Parts{Class: AlarmKey, Owner: alarm, Name: by}, ok && IsName(alarm) && !strings.HasPrefix(by, "a:")
	}
	owner, rest, cut := strings.Cut(s, ".")
	if !cut || !IsName(owner) {
		return p, false
	}
	word, tail, more := strings.Cut(rest, ".")
	if !more {
		known := slices.Contains(RegionWords, word) || slices.Contains(ItemWords, word)
		return Parts{Class: RegionKey, Owner: owner, Name: word}, known
	}
	switch word {
	case stagedWord:
		return Parts{Class: StagedKey, Owner: owner, Name: tail}, tail != ""
	case settingWord:
		return Parts{Class: SettingKey, Owner: owner, Name: tail}, tail != ""
	case mediaWord:
		return Parts{Class: MediaKey, Owner: owner, Name: tail}, tail != ""
	case cableWord:
		return Parts{Class: CableKey, Owner: owner, Name: tail}, tail != ""
	case linkDownWord:
		return Parts{Class: LinkDownKey, Owner: owner, Name: tail}, tail != ""
	}
	return Parts{Class: SlotKey, Owner: owner, Name: word, Slot: tail},
		IsName(word) && (slices.Contains(Slots, tail) || tail == Applying || tail == Passed)
}

// Parse reads a key's text: the one parser of it. It refuses text outside the grammar, naming nothing of it.
func Parse(s string) (Key, error) {
	if _, ok := decode(s); !ok {
		return "", ErrKey
	}
	return Key(s), nil
}

// Parts is all the key names at once, zero for text that is no key.
func (k Key) Parts() Parts {
	if p, ok := decode(string(k)); ok {
		return p
	}
	return Parts{}
}

// Class is what the key names, zero for text that is no key.
func (k Key) Class() KeyClass { return k.Parts().Class }

// Owner is the node, computer or component a key belongs to, the target of a fault, the signal of a limit and of its metal's
// number, and the name of an alarm; a quantity and an input have none.
func (k Key) Owner() string { return k.Parts().Owner }

// Name is the region or item of a region key, the firmware kind or the choice of a slot, the name of a setting, the slot of a
// media attachment, the port of a cable or a link, the fault of a fault key, the limit of a limit's key and of its metal's
// number, the key that an alarm stands by and the id of a quantity or an input.
func (k Key) Name() string { return k.Parts().Name }

// Slot is the slot, such as Active or Pending, of a slot key.
func (k Key) Slot() string { return k.Parts().Slot }

// Region is the key of one region or mailbox item of owner.
func Region(owner, region string) Key { return Key(owner + "." + region) }

// Slot is the key of one slot of a component's firmware or choice.
func Slot(component, name, slot string) Key { return Key(component + "." + name + "." + slot) }

// Quantity is the key of one signal quantity.
func Quantity(id string) Key { return Key("q:" + id) }

// Limit is the key of one limit of a signal, held while the signal's reading is past it. Its text is
// SinceText's.
func Limit(signal, limit string) Key { return Key("l:" + signal + "." + limit) }

// LimitNumber is the key of the number of one limit of a signal, a quantity in the signal's unit: the threshold that a
// controller tells by, with no text while the threshold is taken out.
func LimitNumber(signal, limit string) Key { return Quantity(signal + "." + limit) }

// LimitHysteresis is the key of the hysteresis of a signal's limits of one side, UpperHysteresis or LowerHysteresis, held once
// it was given another than the hardware has.
func LimitHysteresis(signal, side string) Key { return Quantity(signal + "." + side) }

// MetalLimit is the key of the number that the metal has for a limit, held while the threshold at LimitNumber, or its
// hysteresis, is another. Its text is MetalText's.
func MetalLimit(signal, limit string) Key { return Key("m:" + signal + "." + limit) }

// MetalText is the metal's number of a limit, and whether the reading is past that.
func MetalText(number string, past bool) string {
	if past {
		return number + " past"
	}
	return number
}

// Metal reads MetalText.
func Metal(text string) (number string, past bool) { return strings.CutSuffix(text, " past") }

// CutLimit cuts text, as what follows the class in the keys of a limit and of its numbers, into a signal and a limit, and says
// whether it is that.
func CutLimit(text string) (signal, limit string, ok bool) {
	i := strings.LastIndexByte(text, '.')
	if i <= 0 || !slices.Contains(Limits, text[i+1:]) {
		return "", "", false
	}
	return text[:i], text[i+1:], true
}

// AlarmSet is the key of an alarm that an operator set or changed.
func AlarmSet(alarm string) Key { return Key("a:" + alarm) }

// Alarm is the key of an alarm that stands by the key by, of which an alarm with holes has several. Its text is SinceText's.
func Alarm(alarm string, by Key) Key { return Key("a:" + alarm + ":" + by.String()) }

// SinceText is the text of a limit that is passed or an alarm that stands since a time, and then at value: the reading, or the
// text of the key that the alarm stands by.
func SinceText(since time.Time, value string) string {
	return strings.TrimSuffix(since.UTC().Format(time.RFC3339Nano)+" "+value, " ")
}

// Since reads SinceText.
func Since(text string) (since time.Time, value string, ok bool) {
	at, value, _ := strings.Cut(text, " ")
	since, err := time.Parse(time.RFC3339Nano, at)
	return since, value, err == nil
}

// Input is the key of the value a signal was given from outside the machine.
func Input(id string) Key { return Key("i:" + id) }

// Attached is the key of the image attached to one virtual media slot of a computer.
func Attached(computer, slot string) Key { return Key(computer + "." + mediaWord + "." + slot) }

// Unplugged is the key of the network cable of one port of a computer, held while the cable is out.
func Unplugged(computer, port string) Key { return Key(computer + "." + cableWord + "." + port) }

// LinkDown is the key of the link of one network port of a computer, held while the port's other end keeps it down.
func LinkDown(computer, port string) Key { return Key(computer + "." + linkDownWord + "." + port) }

// Staged is the key of a setting a computer applies at its next POST.
func Staged(computer, name string) Key { return Key(computer + "." + stagedWord + "." + name) }

// Setting is the key of a setting a computer's firmware holds applied.
func Setting(computer, name string) Key { return Key(computer + "." + settingWord + "." + name) }

// Serial is the key of a component's serial number, a quantity a replace gives anew.
func Serial(component string) Key { return Quantity(component + "." + serialWord) }

// PartNumber is the key of a component's part number, which is its model's: a replace leaves it as it is.
func PartNumber(component string) Key { return Quantity(component + "." + partNumberWord) }

// UUID is the key of a component's UUID.
func UUID(component string) Key { return Quantity(component + "." + uuidWord) }

// NodeGUID is the key of the GUID of a component itself: a network card's node GUID, or the one by which a fabric knows a GPU.
func NodeGUID(component string) Key { return Quantity(component + "." + guidWord) }

// MAC is the key of the MAC address of one network port of a component. The port is the Id of the EthernetInterface that
// shows it, as in the key of a cable, or where none does, of the card's function or port that shows its GUID.
func MAC(component, port string) Key { return Quantity(component + "." + macWord + "." + port) }

// GUID is the key of the GUID of one network port of a component, the port named as for its MAC address.
func GUID(component, port string) Key { return Quantity(component + "." + guidWord + "." + port) }

// NumberKind is which of a part's numbers a key holds.
type NumberKind uint8

// The kinds, NoNumber for a key of none.
const (
	NoNumber NumberKind = iota
	SerialKind
	PartNumberKind
	UUIDKind
	NodeGUIDKind
	PortGUIDKind
	MACKind
)

// Identity is the component that k holds a number of, which, and of what port: a key that Serial, PartNumber, UUID, NodeGUID,
// GUID or MAC gives. Component is empty where the kind is NoNumber, and port but for a port's number. A port's name holds only
// what a hole may write.
func (k Key) Identity() (component string, kind NumberKind, port string) {
	if k.Class() != QuantityKey {
		return "", NoNumber, ""
	}
	component, rest, _ := strings.Cut(k.Name(), ".")
	word, port, ported := strings.Cut(rest, ".")
	switch {
	case !IsName(component) || ported && !IsHoleText(port):
	case ported && port != "":
		kind = map[string]NumberKind{macWord: MACKind, guidWord: PortGUIDKind}[word]
	case !ported:
		kind = map[string]NumberKind{serialWord: SerialKind, partNumberWord: PartNumberKind, uuidWord: UUIDKind,
			guidWord: NodeGUIDKind}[word]
	}
	if kind == NoNumber {
		return "", NoNumber, ""
	}
	return component, kind, port
}

// Faulted is the key of one fault on a target, held while the fault is set.
func Faulted(target, fault string) Key { return Key("f:" + target + "." + fault) }

// onSignal says whether a fault is one on a signal, whose target is a quantity's id.
func onSignal(fault string) bool { return fault == FaultHold || fault == FaultOffset }

// Held is the key of the hold on a signal's quantity.
func Held(quantity string) Key { return Faulted(quantity, FaultHold) }

// Biased is the key of the offset on a signal's quantity, whose text is the offset.
func Biased(quantity string) Key { return Faulted(quantity, FaultOffset) }
