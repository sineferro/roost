// SPDX-License-Identifier: BSD-3-Clause

package platform

import (
	"bytes"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/sineferro/libhootl/testing/update"
)

const capabilityPage = "../docs/reference/capabilities.md"

// goDoc is the doc comments of a package's types, by name: each type's own, and each field's.
type goDoc struct {
	types  map[string]string
	fields map[string]map[string]string
}

// readGoDoc is the doc comments of the types the Go file at path declares.
func readGoDoc(path string) (goDoc, error) {
	f, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ParseComments)
	if err != nil {
		return goDoc{}, err
	}
	d := goDoc{types: map[string]string{}, fields: map[string]map[string]string{}}
	for _, decl := range f.Decls {
		g, ok := decl.(*ast.GenDecl)
		if !ok || g.Tok != token.TYPE {
			continue
		}
		for _, s := range g.Specs {
			ts := s.(*ast.TypeSpec)
			doc := ts.Doc
			if doc == nil && len(g.Specs) == 1 {
				doc = g.Doc
			}
			d.types[ts.Name.Name] = doc.Text()
			st, ok := ts.Type.(*ast.StructType)
			if !ok {
				continue
			}
			d.fields[ts.Name.Name] = map[string]string{}
			for _, fld := range st.Fields.List {
				text := fld.Doc.Text()
				if text == "" {
					text = fld.Comment.Text()
				}
				for _, n := range fld.Names {
					d.fields[ts.Name.Name][n.Name] = text
				}
			}
		}
	}
	return d, nil
}

// readCapabilityDocs is readGoDoc of every file that declares capabilities.
func readCapabilityDocs() (goDoc, error) {
	d := goDoc{types: map[string]string{}, fields: map[string]map[string]string{}}
	paths, err := filepath.Glob("capabilit*.go")
	if err != nil {
		return goDoc{}, err
	}
	for _, p := range paths {
		if strings.HasSuffix(p, "_test.go") {
			continue
		}
		one, err := readGoDoc(p)
		if err != nil {
			return goDoc{}, err
		}
		maps.Copy(d.types, one.types)
		maps.Copy(d.fields, one.fields)
	}
	return d, nil
}

// capabilityWords are the closed words a capability's parameter takes, by "<type>.<field>", and the word taken where
// none is given, if any.
func capabilityWords() map[string][]string {
	return map[string][]string{
		"Reset.Acts":                   stringsOf(ResetActs),
		"BootOverride.TargetAfterOnce": onceTargets,
		"BootOverride.LivePatch":       bootPatches,
		"BootOrder.LivePatch":          bootPatches,
		"UpdateTask.Completes":         taskCompletes,
		"UpdateTask.Payload":           taskPayloads,
		"ActivatePhase.Resets":         activateResets,
		"ActivatePhase.State":          activateStates,
		"LogModel.Members":             logMembers,
		"StagedSettings.LivePatch":     livePatches,
		"StagedSettings.Copy":          copies,
		"StagedSettings.ApplyOn":       applyOns,
		"StoredPointer.Kind":           storedKinds,
		"VirtualMedia.Protocols":       slices.Sorted(maps.Keys(TransferProtocols)),
		"DesyncEffect.Effect":          DesyncEffects,
		"DesyncEffect.Outcome":         {DesyncDropped, DesyncDeferred},
		"DesyncEffect.Until":           desyncUntil,
		"DesyncEffect.Reports":         {ReportsTruth, ReportsAsked},
		"SurfaceTrigger.State":         surfaceStates,
		"Ladder.Scope":                 loadScopes,
		"Ladder.Clears":                LoadClears,
		"SymptomForm.Symptom":          Symptoms,
		"CertificateCollection.Answer": append([]string{""}, certificateAnswers...),
	}
}

// capabilityNotes are what a capability's own checks refuse beyond its parameters' forms, by its type.
func capabilityNotes() map[string]string {
	quote := func(ws []string) string { return "`" + strings.Join(ws, "`, `") + "`" }
	return map[string]string{
		"Reset": "Each key of `acts` names a `ResetType`, and its value the act that type does. A key the system does not " +
			"advertise is never reached, and a `ResetType` it does not name does what its DMTF definition says. A system " +
			"advertises the values its reset action lists inline and those the `ActionInfo` it links to lists, a value " +
			"either lists counting, as no capture yet shows a controller that holds one list over the other. " +
			"A `dc-cycle` that [a guard](roost.md#hardwareyaml) of the hardware does not let by is refused, with the " +
			"family's form of the machine's refusal. A `dc-cycle-forced` asks no guard. A `dc-cycle-or-skip` asks it at the " +
			"request, as a `dc-cycle` does, and where the guard keeps it the controller answers as for one that it carried " +
			"out: the cycle is skipped, not put off, and changes nothing. What else refuses a `dc-cycle`, such as a power " +
			"constraint, refuses it too. It needs a guard on the `dc-cycle` of the computer that the controller powers. An " +
			"[event log](#event-log) can have an entry for each of the two.",
		"Desync": "A set holds one rule for an effect. A deferred rule names `until` and a dropped one does not; a rule " +
			"that waits for `host-reset`, `dc-cycle` or `power-on` needs a controller that powers a computer, and a " +
			"power-on never waits for a power-on. An effect of power or a reset reports the truth, since a believed power " +
			"state needs a second machine. A `pattern` gives `every` or `probability`, never both, and `offset` goes only " +
			"with `every`, below it. A deferred effect lands as its event happens, in order with every other write, and a " +
			"later write of the controller's to one of its keys supersedes it.",
		"SurfaceLife": "A surface is up, stuck, crashed, restarting or stale. A stuck surface takes no connection and answers " +
			"nothing, a crashed or restarting one refuses connections on Linux and elsewhere takes them and resets them " +
			"(over IPMI it refuses on Linux where the kernel lets it, and else drops what comes), and a stale one answers " +
			"from a copy of its controller's state taken as it went stale. A crashed surface restarts after `restart`, " +
			"and a state with a `for` ends when it is over; with none it holds until the operator ends it or the " +
			"controller resets. A crash ends every Redfish session, and so does a restart of a stuck surface, which is " +
			"killed; a clean restart, `restarting` by itself, keeps them. A trigger is tried only while the " +
			"surface is up and counts afresh when its state ends. The first trigger that fires wins. A `connections` " +
			"count must be below the connection cap of the controller's family, and a `sessions` count below its session cap. " +
			"Only the exposing controller has a surface. The set names `redfish`, `ipmi` or both: `ipmi` only where it " +
			"serves IPMI over LAN. `connections` is of `redfish` alone and `sessions` of `ipmi` alone.",
		"Ladder": "Thresholds are the platform's data; each step's `when` holds as a surface trigger's does, counting the " +
			"connections of the process up now. A step holds what its time and load leave it, and steps down by itself on " +
			"the node clock, with no request needed. The exposing controller's slow and refusing steps answer in its " +
			"listener's place, and its silent and stuck states hold connections as a stuck surface does; where its set " +
			"states no `surface-life`, its surface restarts as long as it boots. A last state that recovers restarts the " +
			"surface at once, its connections reset, until the controller's reboot ends it. An act that sets the surface, " +
			"or a trigger that fires, replaces the state its load reached. A relayed controller's ladder states no " +
			"`connections`, an exposing controller's step above a silent one counts only `connections`, and a " +
			"`connections` count must be below the connection cap of the controller's family. Only on Linux does a " +
			"silent state notice a client it holds that leaves, so that the connection stops counting; on other unix " +
			"systems a silent step reached by `connections` should state `for`, or it holds until an act ends it.",
		"FirmwareUpdate": "A controller with it takes an image pushed to the update service's `HttpPushUri` as the request " +
			"body, or to its `MultipartHttpPushUri` as the `UpdateFile` part of a form, and answers 202 with a `Location` " +
			"for the task it made. The image is hashed as it streams and kept nowhere. What its SHA-256 digest names is the " +
			"operator's expectation of it, else the tree's `images.yaml`, which may name one by the digest of its first " +
			"bytes and let anything follow them: the versions it sets in the pending slots of the parts the " +
			"controller flashes, or the refusal it is refused with. Where any digest is stated, an image none names " +
			"is refused as `mismatch`; where none is, it is taken and sets no version. A `SimpleUpdate` action is " +
			"unsupported unless `fetch` is given. With it the controller fetches the image the action names over HTTP or " +
			"HTTPS, with no check of the certificate, no proxy and none of the client's credentials, and following at most " +
			"three redirects, each to a protocol it takes and an address with no login, and answers when the fetch is done, " +
			"or before it begins where it is in the `background`: the image is judged as a pushed one " +
			"is. A fetch that fails for any reason, a body over the bound, one cut off and one framed only by the " +
			"connection's close included, is refused as `fetchFailed`, which says nothing of the cause. A protocol the " +
			"action names that `fetch` does not take, or one the action does not advertise, inline or in its " +
			"`ActionInfo`, where it advertises any, is refused as the family refuses a value outside its list, and an " +
			"address that is not one the controller can read, as one of the wrong form, before anything is fetched. " +
			"An address with no scheme has that of the protocol the action names, and is refused where it names none; one " +
			"with a scheme keeps it, whatever protocol taken is named beside it, and is refused where `fetch` takes no " +
			"protocol of that scheme. A refusal that repeats the address leaves out any login it holds. " +
			"A form's parameters and a `SimpleUpdate` may name `Targets`, the inventory resources " +
			"an update is for. Where `targets` is given, a target whose resource the controller's binding shows the " +
			"version of no slot of, and that `targetFirmware` does not list, is refused in that form, before a " +
			"`SimpleUpdate` fetches anything, and an update writes only the slots its targets name, refused as `mismatch` " +
			"where its image sets none of them; an empty " +
			"target names nothing, and a path without its leading slash is the one with it.",
		"Choices": "The hardware file states each choice, its values and the resets that realise it. A value written is " +
			"staged, and is the active one after the last of those resets; one that no reset need realise is active at once, " +
			"and the active one written again drops what is staged. A value that the choice does not have is refused as the " +
			"family refuses one outside its list. A resource shows the active value at the property that a PATCH sets, " +
			"unless `pending` names that property too. A `stated` row shows a choice at any other place, of any controller. " +
			"A choice of `true` and `false` is written and shown as a JSON boolean at a property that the capture has one " +
			"at, or null, and at an action's parameter; as a string at one that it has a string at.\n\n" +
			"A PATCH of a resource may set several choices, and a POST of an action give several: all of them are staged as " +
			"one change of the machine, or none where any is refused. One that gives a choice two values is refused as " +
			"malformed. A PATCH that also sets the boot override, the boot order or staged settings is one change with them " +
			"too, taken whole or refused whole. A set is " +
			"refused, once its paths are known, whose place is one that `machine-acts` or `stored-settings` takes, that a " +
			"`stated` row or a reading of the capture shows too, or that is an action which the controller answers by " +
			"itself: a reset of a system or a manager, one that takes an image for the update service, or the clearing of a " +
			"log in `event-log`.",
		"Certificates": "A POST gives `CertificateString`, the PEM of one certificate, and `CertificateType`, which is `PEM`; " +
			"any other property is not kept. A private key, a second certificate, one that does not parse and one whose PEM " +
			"is over 4 KiB are refused as the family refuses a value of the wrong form, and one past `most` as it refuses " +
			"a subscription past the most; no refusal quotes a value. The certificate is the member after the highest id " +
			"that the collection has had, and is listed and read at once, with its issuer, its subject and the dates it " +
			"is valid between. A DELETE takes it away, as it does a captured one unless the `Allow` captured with that " +
			"leaves DELETE out. What the capture holds one level below a collection and is no member of it is served as " +
			"captured. The actions of a database and of a certificate, as `ResetKeys` and `Rekey`, are not taken.\n\n" +
			"Nothing is checked by a certificate held here: no signature, no date and no chain. Only `choice` follows " +
			"from whether the collection holds any, after the resets that realise it, and what follows from that is what " +
			"the hardware file and the `stated` rows say. An operator who sets the choice, and the replacement of its " +
			"part, leave the collection as it is; the next certificate that is added sets the choice again. The Task of " +
			"`task` completes once the choice is `true`, at once where a deleted certificate still has it so, and ends in " +
			"an exception where it no longer waits to be, as when the certificate is deleted first or an operator sets " +
			"the choice back. Certificates that wait for one choice at once are answered with one Task; a reset of the " +
			"controller loses it, as it does an update's.\n\n" +
			"The certificates are kept across resets, a loss of power and a factory default, and in snapshots. As with a " +
			"stored value, a move to a level whose set does not hold them is refused while there are any that a client " +
			"added, or captured ones that it deleted. The certificate of `certificate-replace` cannot be of one of the " +
			"collections.",
		"MachineActs": "A form whose `path` is an action takes a POST whose body holds `value` at `pointer` and nothing " +
			"else; one whose `path` is a resource takes a PATCH setting `value` there, through every gate a write passes, " +
			"and refuses another value as the family refuses one outside its list. Any other request is answered as where " +
			"no form is stated. A PATCH that also sets another property the machine acts on is refused whole, as a " +
			"conflict of the two. A form that gives `method` is taken by that method alone, an action by a PATCH whose body " +
			"holds `value` at `pointer` and nothing else, and a resource likewise by a POST, each through the gates an " +
			"action passes, and an action its owner does not list is not found by either method. A `method` the " +
			"captured `Allow` of the resource excludes is refused. An `ac-cycle`, here or of a `reset` type, is done as " +
			"the operator's AC cycle is, once the write is answered: the controllers lose their power and answer nothing " +
			"until their boot ends. Only the BMC hands an AC cycle on: on a relayed controller's set it is refused. " +
			"A `path` outside every system, such as a chassis' reset on a shelf that shows no system, or a tray's reset " +
			"of its auxiliary power, names its `computer`; one inside a system may, and then names that system's own.",
		"BootOverride": "Where a list is not given it takes the values the DMTF schema defines for the property.\n\n" +
			"Where the set serves IPMI the override is its\n" +
			"[boot flags](https://github.com/sineferro/tyto/blob/main/docs/guides/ipmi.md#the-boot-flags) too, unless the\n" +
			"set's `ipmi` [splits them](roost.md#ipmi-1). " +
			"A boot takes a `Once` override as it completes. `BootSourceOverrideEnabled` is then `Disabled`, " +
			"`BootSourceOverrideTarget` `None` and `BootNext` null; the mode stays. Where `targetAfterOnce` is `keep`, or the " +
			"capture lists allowable targets and `None` is not one of them, the target stays the one the boot took, so " +
			"that a client's write of what it reads is one the system lists; a write of `Once` alone then arms that target " +
			"again. A factory default leaves the target of an override as such a boot does. " +
			"A `Continuous` override stays as it is, and one that a client disabled keeps its target. " +
			"An override that the capture shows armed stands from the start, and the first boot takes it. " +
			"The captured `BootNext` is null as soon as a client writes any of the override, unless that gives another.\n\n" +
			"The resource at `settings` shows each property of the override that its capture shows, as it stands, before a " +
			"boot takes it and after. One that its capture does not show is there only while an override is armed. A write " +
			"there may give the override and the boot order together, where `boot-order` names the resource too: the next " +
			"boot takes the override, and the order waits for the POST.",
		"BootOrder": "The resource at `settings` shows the order that waits. Where its capture shows an order it goes on " +
			"showing one once that is applied, the one in force, as the capture shows it to when none waits; where the " +
			"capture shows none there, or an empty one, it shows none again.",
		"StoredSettings": "It never keeps an annotation or the properties " + quote(unstored) + ", and no resource " +
			"at or under " + quote(notSettings) + ". It names at least one resource or pointer. " +
			"The kind `strings` is a list of texts, as `/NTP/NTPServers` of a `ManagerNetworkProtocol`, whose captured " +
			"elements are each a text or null. A write gives the whole list: a shorter one drops the rest, an empty one " +
			"empties it, and a null in it is an element taken away. A text of no characters is kept as one. An element of " +
			"another type is refused as a value of the wrong type.",
	}
}

const capabilityHead = `# Capabilities

<!-- Generated from the capability registry by TestCapabilityReference in package platform. Do not edit it; rewrite it
with: go test ./platform -run '^TestCapabilityReference$' -update -->

A capability is a generic behaviour that a controller set switches on in its ` + "`capabilities`" + `, by its name
with its parameters, or ` + "`{}`" + ` for none. A capability the set does not name does not run, and one named with no
value at all (` + "`reset:`" + `) is refused. A platform tree offers each capability any of its sets switches on, so a
scenario that ` + "`needs`" + ` one runs only on machines whose tree has it. The roost reference,
[roost.md](roost.md), documents the files around these.

A resource that a client is to PATCH needs PATCH in the ` + "`Allow`" + ` that its capture shows. tyto answers a PATCH of any
other 405, whatever a capability states of it, and ` + "`tyto roost check`" + ` prints a notice of each.

Parameters take these forms:

- A path is absolute under ` + "`/redfish/v1`" + `, or starts ` + "`{system}`" + ` or ` + "`{manager}`" + `: the system
  resource the controller powers, or the manager its capture links as managing it. It has no ` + "`.`" + ` or ` +
	"`..`" + ` segment.
- A pointer is a JSON Pointer to one property below the body's root.
`

// renderCapabilities is the capability reference: each capability of t, a struct whose fields are pointers to the
// parameters' structs, with the doc comments of d. It fails on a capability with no doc comment, a parameter of a kind
// it cannot name, and a word or note for a type or field the capabilities do not have.
func renderCapabilities(t reflect.Type, d goDoc, words map[string][]string, notes map[string]string) ([]byte, error) {
	var b bytes.Buffer
	b.WriteString(capabilityHead)
	fmt.Fprintf(&b, "- A list or map holds at most %d entries, and a value at most %d bytes, unless "+
		"its own entry says otherwise.\n", maxCapEntries, maxCapValue)
	b.WriteString("\n<!-- keys platform.Capabilities -->\n\n")
	used, seen := map[string]bool{}, map[string]string{}
	var body bytes.Buffer
	for f := range t.Fields() {
		name := yamlKey(f)
		pt := f.Type.Elem()
		text := cmpText(d.fields[t.Name()][f.Name], d.types[pt.Name()])
		if text == "" {
			return nil, fmt.Errorf("the capability %s has no doc comment", name)
		}
		desc := prose(text, pt, name)
		first, _, _ := strings.Cut(strings.TrimPrefix(desc, "`"+name+"` "), ". ")
		b.WriteString(wrap("`"+name+"`: "+strings.TrimSuffix(first, ".")+".", "- ") + "\n")
		fmt.Fprintf(&body, "\n## `%s`\n\n%s\n", name, wrap(desc, ""))
		if n, ok := notes[pt.Name()]; ok {
			used[pt.Name()] = true
			fmt.Fprintf(&body, "\n%s\n", wrap(n, ""))
		}
		if err := params(&body, pt, d, words, used, seen, name, "platform."+pt.Name(), ""); err != nil {
			return nil, err
		}
	}
	for _, k := range slices.Sorted(maps.Keys(words)) {
		if !used[k] {
			return nil, fmt.Errorf("the words for %s name no parameter", k)
		}
	}
	for _, k := range slices.Sorted(maps.Keys(notes)) {
		if !used[k] {
			return nil, fmt.Errorf("the note for %s names no capability", k)
		}
	}
	b.Write(body.Bytes())
	return b.Bytes(), nil
}

// params writes the parameters of the struct pt, of the capability capName, under the block's marker, then those of
// each struct it lists. A block seen already is named where it was seen and not written again: a block has one marker.
func params(b *bytes.Buffer, pt reflect.Type, d goDoc, words map[string][]string, used map[string]bool,
	seen map[string]string, capName, block, of string) error {
	if pt.NumField() == 0 {
		b.WriteString("\nIt takes no parameters: write it `{}`.\n")
		return nil
	}
	if first, ok := seen[block]; ok {
		fmt.Fprintf(b, "\nThe members of `%s` are those of %s above.\n", strings.TrimPrefix(of, "."), first)
		return nil
	}
	seen[block] = "`" + strings.TrimPrefix(of, ".") + "` of `" + capName + "`"
	switch {
	case strings.HasPrefix(of, "."):
		fmt.Fprintf(b, "\nThe members of `%s`:\n", of[1:])
	case of != "":
		fmt.Fprintf(b, "\nEach entry of `%s`:\n", of)
	}
	fmt.Fprintf(b, "\n<!-- keys %s -->\n\n", block)
	var nested []reflect.StructField
	for f := range pt.Fields() {
		if !f.IsExported() {
			continue
		}
		kind, err := kindOf(f.Type)
		if err != nil {
			return fmt.Errorf("%s.%s: %w", pt.Name(), f.Name, err)
		}
		line := fmt.Sprintf("`%s` (%s)", yamlKey(f), kind)
		if doc := d.fields[pt.Name()][f.Name]; doc != "" {
			line += ": " + strings.TrimSuffix(prose(doc, pt, ""), ".")
		}
		if ws, ok := words[pt.Name()+"."+f.Name]; ok {
			used[pt.Name()+"."+f.Name] = true
			line += oneOf(ws, f.Type.Kind())
		}
		b.WriteString(wrap(line+".", "- ") + "\n")
		in := f.Type
		if k := in.Kind(); k == reflect.Pointer || k == reflect.Slice || k == reflect.Map {
			in = in.Elem()
		}
		if in.Kind() == reflect.Struct && in.PkgPath() == pt.PkgPath() {
			nested = append(nested, f)
		}
	}
	for _, f := range nested {
		of, in := yamlKey(f), f.Type
		if in.Kind() != reflect.Struct {
			in = in.Elem()
		}
		if f.Type.Kind() == reflect.Pointer || f.Type.Kind() == reflect.Struct {
			of = "." + of
		}
		if err := params(b, in, d, words, used, seen, capName, "platform."+in.Name(), of); err != nil {
			return err
		}
	}
	return nil
}

// oneOf is a closed list's words as the page gives them for a parameter of kind k, naming the word an empty value
// takes.
func oneOf(ws []string, k reflect.Kind) string {
	var named []string
	for _, w := range ws {
		if w != "" {
			named = append(named, "`"+w+"`")
		}
	}
	lead := "; one of "
	switch k {
	case reflect.Map:
		lead = "; each value one of "
	case reflect.Slice:
		lead = "; each one of "
	}
	out := lead + strings.Join(named, ", ")
	if slices.Contains(ws, "") {
		out += "; " + named[0] + " where not given"
	}
	return out
}

// kindOf is a parameter's Go type as the page names it.
func kindOf(t reflect.Type) (string, error) {
	if t == reflect.TypeFor[FirmwareNames]() {
		return "text or list of text", nil
	}
	switch t.Kind() {
	case reflect.String:
		if t.PkgPath() != "" {
			return "word", nil
		}
		return "text", nil
	case reflect.Bool:
		return "true or false", nil
	case reflect.Int:
		if t.PkgPath() != "" {
			return "word", nil
		}
		return "integer", nil
	case reflect.Int64:
		if t == reflect.TypeFor[time.Duration]() {
			return "duration", nil
		}
		return "integer", nil
	case reflect.Float64:
		return "number", nil
	case reflect.Pointer:
		return kindOf(t.Elem())
	case reflect.Struct:
		return "object", nil
	case reflect.Slice:
		in, err := kindOf(t.Elem())
		return "list of " + in, err
	case reflect.Map:
		if t.Key().Kind() != reflect.String {
			break
		}
		in, err := kindOf(t.Elem())
		return "map of text to " + in, err
	}
	return "", errors.New("a parameter of a kind the page does not name")
}

func yamlKey(f reflect.StructField) string {
	name, _, _ := strings.Cut(f.Tag.Get("yaml"), ",")
	return name
}

func cmpText(texts ...string) string {
	for _, t := range texts {
		if t = strings.TrimSpace(t); t != "" {
			return t
		}
	}
	return ""
}

var identifier = regexp.MustCompile(`\b[A-Z][A-Za-z]*\b`)

// prose is a doc comment as the page reads it: on one line, the type's name as the capability's, and each field's name
// as its key.
func prose(text string, t reflect.Type, capability string) string {
	text = strings.Join(strings.Fields(text), " ")
	return identifier.ReplaceAllStringFunc(text, func(w string) string {
		if w == t.Name() && capability != "" {
			return "`" + capability + "`"
		}
		if f, ok := t.FieldByName(w); ok && t.Kind() == reflect.Struct {
			return "`" + yamlKey(f) + "`"
		}
		return w
	})
}

// wrap breaks text into lines of at most 120 columns, the first led by lead and the rest indented under it.
func wrap(text, lead string) string {
	const width = 120
	indent := strings.Repeat(" ", len(lead))
	var lines []string
	line, empty := lead, true
	for _, w := range strings.Fields(text) {
		if !empty && len(line)+1+len(w) > width {
			lines = append(lines, line)
			line, empty = indent, true
		}
		if !empty {
			line += " "
		}
		line, empty = line+w, false
	}
	return strings.Join(append(lines, line), "\n")
}

func TestCapabilityReference(t *testing.T) {
	d, err := readCapabilityDocs()
	if err != nil {
		t.Fatal(err)
	}
	got, err := renderCapabilities(reflect.TypeFor[Capabilities](), d, capabilityWords(), capabilityNotes())
	if err != nil {
		t.Fatal(err)
	}
	if update.Asked() {
		if err := os.WriteFile(capabilityPage, got, 0o600); err != nil {
			t.Fatal(err)
		}
		return
	}
	if want, err := os.ReadFile(capabilityPage); err != nil || !bytes.Equal(want, got) {
		t.Errorf("the capability reference differs from %s: if the change is meant, rerun with -update and commit it",
			capabilityPage)
	}
}

func TestCapabilityReferenceRefuses(t *testing.T) {
	d, err := readCapabilityDocs()
	if err != nil {
		t.Fatal(err)
	}
	ct := reflect.TypeFor[Capabilities]()
	if _, err := renderCapabilities(ct, d, capabilityWords(), capabilityNotes()); err != nil {
		t.Fatalf("the registry as it stands is refused: %v", err)
	}
	undocumented := goDoc{types: maps.Clone(d.types), fields: maps.Clone(d.fields)}
	delete(undocumented.types, "BootOrder")
	cases := []struct {
		name  string
		d     goDoc
		words map[string][]string
		notes map[string]string
	}{
		{"a capability with no doc comment", undocumented, capabilityWords(), capabilityNotes()},
		{"words for no parameter", d, map[string][]string{"Reset.Gone": {"x"}}, capabilityNotes()},
		{"a note for no capability", d, capabilityWords(), map[string]string{"Gone": "x"}},
	}
	for _, c := range cases {
		t.Run(c.name+" is refused", func(t *testing.T) {
			if _, err := renderCapabilities(ct, c.d, c.words, c.notes); err == nil {
				t.Error("renderCapabilities = nil error, want a refusal")
			}
		})
	}
	type bad struct {
		M map[int]string `yaml:"m"`
	}
	type withBad struct {
		B *bad `yaml:"b"`
	}
	bd := goDoc{types: map[string]string{"bad": "bad is a capability."}, fields: map[string]map[string]string{}}
	if _, err := renderCapabilities(reflect.TypeFor[withBad](), bd, nil, nil); err == nil {
		t.Error("a parameter keyed by an integer is rendered, want a refusal")
	}
}
