// SPDX-License-Identifier: BSD-3-Clause

package platform

import (
	"maps"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/sineferro/libhootl/encoding/jsondoc"
	"github.com/sineferro/libhootl/pcie/pci"
	"github.com/sineferro/libhootl/testing/update"
	"github.com/sineferro/roost/format/layoutfile"
	"github.com/sineferro/roost/platform/physics"
	"github.com/sineferro/roost/platform/profile"
	"github.com/sineferro/roost/platform/statekey"
	"github.com/sineferro/roost/testing/tagdump"
	"github.com/sineferro/roost/yamlfile"
)

const schemaGolden = "testdata/roost-schema.txt"

func schemaRoots() []tagdump.Root {
	root := func(file, kind, reader string, v any) tagdump.Root {
		return tagdump.Root{File: file, Kind: kind, Reader: reader, Type: reflect.TypeOf(v)}
	}
	return []tagdump.Root{
		root("topology.yaml", "Topology", "yaml", Topology{}),
		root("bundles/*.yaml", "Bundle", "yaml", Bundle{}),
		root("firmware-steps.yaml", "FirmwareSteps", "yaml", Steps{}),
		root("hardware.yaml", "Hardware", "yaml", Hardware{}),
		root("divergences.yaml", "Divergences", "yaml", Divergences{}),
		root("states.yaml", "States", "yaml", States{}),
		root("images.yaml", "Images", "yaml", Images{}),
		root("placement.yaml", "Placement", "yaml", Placement{}),
		root("controllers/<controller>/<level>.yaml", "ControllerSet", "yaml", ControllerSet{}),
		root("emulation/<controller>.yaml", "Emulation", "yaml", Emulation{}),
		root("pci/<computer>/<name>.yaml", "PCILayout", "yaml", PCILayout{}),
	}
}

func schemaLayout() tagdump.Layout {
	return tagdump.Layout{
		Roots: schemaRoots(),
		Custom: map[reflect.Type]string{reflect.TypeFor[profile.Form](): "empty page redfish",
			reflect.TypeFor[profile.Level]():    "administrator callback none oem operator user",
			reflect.TypeFor[ResetSteps]():       "a reset class, or a list of 2 to 4",
			reflect.TypeFor[FirmwareNames]():    "a firmware of a part, or a list of several",
			reflect.TypeFor[LitValue]():         "a boolean, or a text of 1 to 64 bytes",
			reflect.TypeFor[time.Time]():        "a date, or a date and a time",
			reflect.TypeFor[LimitNumber]():      "a plain number of up to 9 digits and 6 decimals, or captured",
			reflect.TypeFor[layoutfile.Stage](): "a text, or a list of texts",
			reflect.TypeFor[AlarmValue]():       "a text, a number, a boolean or null",
			reflect.TypeFor[Span]():             "a time as 30s",
			reflect.TypeFor[LANValue]():         "a text or a whole number",
			reflect.TypeFor[Size]():             "a whole number of bytes, or a whole number of KiB, MiB or GiB",
			reflect.TypeFor[Value]():            "a boolean, a whole number, or a text",
			reflect.TypeFor[EnvSet]():           "a mapping of variable names to a text or a mapping of mac to a port",
			reflect.TypeFor[pci.Address]():      "a text as 0000:00:00.0, in lower-case hexadecimal, the domain of 4 to 8 digits",
			reflect.TypeFor[pci.Bus]():          "a text as 0000:00, in lower-case hexadecimal, the domain of 4 to 8 digits",
			reflect.TypeFor[pci.ID]():           "a text as 1234:abcd, in lower-case hexadecimal",
			reflect.TypeFor[pci.Class]():        "a text of 6 lower-case hexadecimal digits",
			reflect.TypeFor[pci.Byte]():         "a text of 2 lower-case hexadecimal digits",
			reflect.TypeFor[pci.Node]():         "a whole number, or none",
			reflect.TypeFor[pci.Speed]():        "a text as 2.5GT/s or 32GT/s"},
		Words: map[string][]string{
			"Hardware physics from":                     layoutfile.FromWords,
			"Hardware physics.tells keys":               physics.DeviceWords,
			"Hardware physics.air.streams.*.tells keys": physics.AirWords,
			"Hardware physics.coolant.*.tells keys":     physics.CoolantWords,
			"Hardware physics.parts.*.tells keys":       physics.PartWords,
			"Hardware physics.movers.*.tells keys":      physics.MoverWords,
			"Hardware physics.supplies.*.tells keys":    physics.SupplyWords,
			"Hardware physics.feeds.*.tells keys":       physics.FeedWords,

			"every file apiVersion":                      {yamlfile.APIVersion},
			"Topology controllers.*.exposed":             exposedWords,
			"StatedRow form":                             statedForms,
			"StatedRow transform":                        statedTransforms,
			"StatedRow source shapes":                    {"<owner>.<name>", "c:<part>", "l:<signal>", "q:<signal>"},
			"PCIFunction unsaid[]":                       PCIFacts,
			"PCIListing form":                            stringsOf(pci.Forms),
			"Defect breaks":                              {string(jsondoc.DuplicateName), string(jsondoc.InvalidText)},
			"Divergence from":                            fromWords,
			"Hardware hosts.*.consolePort":               consolePorts,
			"Hardware statechart.*.regions":              chartRegions,
			"Hardware statechart.*.parentEvents.*":       append([]string{Propagate}, Events...),
			"Hardware power.constraints.*.for":           Requests,
			"Hardware firmwareRules.*.realisedBy":        ResetClasses,
			"Hardware components.*.choices.*.realisedBy": ResetClasses,
			"Hardware limits.*.from":                     numberFrom,
			"Hardware limits.*.turnsOff keys":            statekey.Limits,
			"Hardware alarms.*.health.is":                {statekey.HealthWarning, statekey.HealthCritical},
			"Hardware signals.*.kind":                    stringsOf(signalKinds),
			"Hardware hosts.*.resetWhenOff":              {ResetStarts},
			"Place type":                                 stringsOf(placeTypes),
			"Topology joins[].mode":                      stringsOf(joinModes),
			"Topology joins[].readiness":                 stringsOf(readinesses),

			"ControllerSet capabilities.stored-settings unstored properties":      unstored,
			"ControllerSet capabilities.reset.acts.* values":                      stringsOf(ResetActs),
			"ControllerSet capabilities.stored-settings.pointers[].kind":          storedKinds,
			"ControllerSet ipmi.boot.store":                                       bootStores,
			"ControllerSet ipmi.boot.consumes":                                    bootConsumers,
			"ControllerSet ipmi.control.* values":                                 stringsOf(ResetActs),
			"ControllerSet capabilities.staged-settings.livePatch":                livePatches,
			"ControllerSet capabilities.boot-override.targetAfterOnce":            onceTargets,
			"ControllerSet capabilities.boot-override.livePatch":                  bootPatches,
			"ControllerSet capabilities.boot-order.livePatch":                     bootPatches,
			"ControllerSet capabilities.staged-settings.copy":                     copies,
			"ControllerSet capabilities.staged-settings.applyOn":                  applyOns,
			"ControllerSet capabilities.virtual-media.protocols[]":                slices.Collect(maps.Keys(TransferProtocols)),
			"ControllerSet capabilities.desync.effects[].effect":                  DesyncEffects,
			"ControllerSet capabilities.desync.effects[].outcome":                 {DesyncDropped, DesyncDeferred},
			"ControllerSet capabilities.desync.effects[].until":                   desyncUntil,
			"ControllerSet capabilities.desync.effects[].reports":                 {ReportsTruth, ReportsAsked},
			"ControllerSet capabilities.surface-life.redfish.triggers[].state":    surfaceStates,
			"ControllerSet capabilities.certificates.collections[].answer":        certificateAnswers,
			"ControllerSet capabilities.load.scope":                               loadScopes,
			"ControllerSet capabilities.load.clears[]":                            LoadClears,
			"ControllerSet capabilities.firmware-update.refusals.*.task.phase":    updatePhases,
			"ControllerSet capabilities.firmware-update.task.completes":           taskCompletes,
			"ControllerSet capabilities.firmware-update.phases.activate.resets[]": activateResets,
			"ControllerSet capabilities.firmware-update.phases.activate.state":    activateStates,
		},
	}
}

func TestRoostSchema(t *testing.T) {
	out, err := tagdump.Dump(schemaLayout())
	if err != nil {
		t.Fatal(err)
	}
	if err := tagdump.Golden(schemaGolden, out, update.Asked()); err != nil {
		t.Error(err)
	}
}

func TestSchemaKinds(t *testing.T) {
	var want []string
	for _, r := range schemaRoots() {
		want = append(want, r.Kind)
	}
	slices.Sort(want)
	got, err := tagdump.KindsIn(".")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(got, want) {
		t.Errorf("the code decodes the kinds %v, the roots hold %v", got, want)
	}
	if len(got) != 11 {
		t.Errorf("%d kinds found, want the 11 of the loader", len(got))
	}
}

func stringsOf[T ~string](vs []T) []string {
	out := make([]string, len(vs))
	for i, v := range vs {
		out[i] = string(v)
	}
	return out
}
