// SPDX-License-Identifier: BSD-3-Clause

package platform_test

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/sineferro/roost/platform"
)

func TestFirmwareUpdateParameters(t *testing.T) {
	const refusals = "refusals: {bad: {now: {status: 400, form: redfish, messageId: PropertyValueNotInList}}, " +
		"late: {task: {phase: verify, messages: [ImageVerificationFailed]}}}"
	t.Run("T-MODEL-352", func(t *testing.T) {
		for _, c := range []struct {
			name, params string
			loads        bool
		}{
			{"no parameters", "{}", true},
			{"every parameter", "{maxImage: 1048576, task: {collection: /redfish/v1/TaskService/Tasks, " +
				"type: '#Task.v1_4_3.Task'}, " + refusals + ", mismatch: late, busy: bad, tooLarge: bad}", true},
			{"a bound at the most", "{maxImage: 4294967296}", true},
			{"a refusal that is an answer or a Task", "{" + refusals + "}", true},
			{"a bound below none", "{maxImage: -1}", false},
			{"a bound past the most", "{maxImage: 4294967297}", false},
			{"a Task collection outside the service", "{task: {collection: /elsewhere}}", false},
			{"a Task collection that is no path", "{task: {collection: 'x y'}}", false},
			{"a Task type that is none", "{task: {type: Task}}", false},
			{"a form named that is not stated", "{" + refusals + ", mismatch: nowhere}", false},
			{"a name with no refusals at all", "{busy: bad}", false},
			{"a refusal of neither shape", "{refusals: {bad: {}}}", false},
			{"a refusal of both", "{refusals: {bad: {now: {status: 400, form: empty}, task: {phase: verify}}}}", false},
			{"an answer of a status that is none", "{refusals: {bad: {now: {status: 99, form: empty}}}}", false},
			{"an answer in the page form", "{refusals: {bad: {now: {status: 400, form: page}}}}", false},
			{"an answer that redirects", "{refusals: {bad: {now: {status: 307, form: empty, location: https}}}}", false},
			{"a Task that ends in no phase of an update", "{refusals: {bad: {task: {phase: lunch}}}}", false},
			{"a message that is no name", "{refusals: {bad: {task: {phase: verify, messages: ['a b']}}}}", false},
			{"nine messages", "{refusals: {bad: {task: {phase: verify, messages: [a, b, c, d, e, f, g, h, i]}}}}", false},
			{"an unknown parameter", "{maxBytes: 1}", false},
			{"a fetch of both protocols", "{fetch: {protocols: [HTTP, HTTPS]}}", true},
			{"a fetch of one protocol and a limit", "{fetch: {protocols: [HTTPS], limit: 30m}}", true},
			{"a fetch with its failure form", "{" + refusals + ", fetch: {protocols: [HTTP]}, fetchFailed: bad}", true},
			{"a fetch in the background", "{fetch: {protocols: [HTTP], background: true}}", true},
			{"a fetch in a background that is no boolean", "{fetch: {protocols: [HTTP], background: soon}}", false},
			{"a fetch of no protocols", "{fetch: {protocols: []}}", false},
			{"a fetch that names none", "{fetch: {}}", false},
			{"a fetch of a protocol it cannot read", "{fetch: {protocols: [HTTPS, FTP]}}", false},
			{"a fetch of a protocol twice", "{fetch: {protocols: [HTTP, HTTP]}}", false},
			{"a fetch whose protocol is in the wrong case", "{fetch: {protocols: [https]}}", false},
			{"a fetch's own bound, over that of a push", "{maxImage: 1, fetch: {protocols: [HTTP], maxImage: 4294967296}}", true},
			{"a fetch's bound past the most", "{fetch: {protocols: [HTTP], maxImage: 4294967297}}", false},
			{"a fetch's bound below none", "{fetch: {protocols: [HTTP], maxImage: -1}}", false},
			{"a fetch limit past the most", "{fetch: {protocols: [HTTP], limit: 30m1s}}", false},
			{"a fetch limit below none", "{fetch: {protocols: [HTTP], limit: -1s}}", false},
			{"a fetch limit that is no duration", "{fetch: {protocols: [HTTP], limit: soon}}", false},
			{"a fetch with an unknown member", "{fetch: {protocols: [HTTP], retries: 2}}", false},
			{"a failure form that is not stated", "{" + refusals + ", fetch: {protocols: [HTTP]}, fetchFailed: nowhere}", false},
			{"a failure form with no fetch", "{" + refusals + ", fetchFailed: bad}", false},
		} {
			t.Run(c.name, func(t *testing.T) {
				p, err := platform.Load(tree(map[string]string{bmcSet: bmcWith("{firmware-update: " + c.params + "}")}), b1)
				if c.loads != (err == nil) {
					t.Fatalf("Load = %v; want it to load: %v", err, c.loads)
				}
				if err != nil && !errors.Is(err, platform.ErrMalformed) {
					t.Errorf("refused as %v, want malformed", err)
				}
				if c.loads && p.Sets["bmc"].Capabilities.FirmwareUpdate == nil {
					t.Error("loaded with the capability off")
				}
			})
		}
		t.Run("the parameters are read as written", func(t *testing.T) {
			p, err := platform.Load(tree(map[string]string{bmcSet: bmcWith("{firmware-update: {maxImage: 7, " + refusals +
				", busy: bad}}")}), b1)
			if err != nil {
				t.Fatal(err)
			}
			f := p.Sets["bmc"].Capabilities.FirmwareUpdate
			if f.Fetch != nil {
				t.Errorf("a fetch where none is written: %+v", f.Fetch)
			}
			late := f.Refusals["late"].Task
			if f.MaxImage != 7 || f.Busy != "bad" || f.Refusals["bad"].Now.Status != 400 || late.Phase != "verify" ||
				len(late.Messages) != 1 {
				t.Errorf("read %+v", f)
			}
		})
	})
}

func TestFirmwareUpdateTargets(t *testing.T) {
	const refusals = "refusals: {bad: {now: {status: 400, form: redfish, messageId: PropertyValueNotInList}}}"
	t.Run("a set honours targets only in a refusal form it states", func(t *testing.T) {
		for _, c := range []struct {
			name, params, want string
			loads              bool
		}{
			{"targets honoured, in a form stated", "{" + refusals + ", targets: bad}", "bad", true},
			{"nothing stated", "{" + refusals + "}", "", true},
			{"a form that is not stated", "{" + refusals + ", targets: nowhere}", "", false},
			{"a form with no refusals at all", "{targets: bad}", "", false},
		} {
			t.Run(c.name, func(t *testing.T) {
				p, err := platform.Load(tree(map[string]string{bmcSet: bmcWith("{firmware-update: " + c.params + "}")}), b1)
				if c.loads != (err == nil) {
					t.Fatalf("Load = %v; want it to load: %v", err, c.loads)
				}
				if err != nil {
					if !errors.Is(err, platform.ErrMalformed) {
						t.Errorf("refused as %v, want malformed", err)
					}
					return
				}
				if got := p.Sets["bmc"].Capabilities.FirmwareUpdate.Targets; got != c.want {
					t.Errorf("targets read as %q, want %q", got, c.want)
				}
			})
		}
	})
}

// What a target stands for is firmware that the controller flashes: one kind of one part, or a list of several.
func TestFirmwareUpdateTargetFirmware(t *testing.T) {
	const at = "/capabilities/firmware-update/targetFirmware"
	const member = at + "/~1redfish~1v1~1A"
	numbered := func(n int, form string) string {
		var out []string
		for i := range n {
			out = append(out, fmt.Sprintf(form, i))
		}
		return strings.Join(out, ", ")
	}
	const each = "/redfish/v1/%d: bios.fw"
	for _, c := range []struct {
		name, stated string
		want         []string // of /redfish/v1/A
		kind         error
		refused      string
	}{
		{"one", "/redfish/v1/A: bios.fw", []string{"bios.fw"}, nil, ""},
		{"several", "/redfish/v1/A: [bios.fw, psu1.fw], /redfish/v1/B: bios.fw", []string{"bios.fw", "psu1.fw"}, nil, ""},
		{"at the bound", numbered(64, each), nil, nil, ""},
		{"past the bound", numbered(65, each), nil, platform.ErrMalformed, at + ": empty, or more than 64 entries"},
		{"no target", "", nil, platform.ErrMalformed, at + ": empty, or more than 64 entries"},
		{"an empty list", "/redfish/v1/A: []", nil, platform.ErrMalformed, member + ": no firmware, or more than 64"},
		{"a list past the bound", "/redfish/v1/A: [" + numbered(65, "bios.f%d") + "]", nil, platform.ErrMalformed,
			member + ": no firmware, or more than 64"},
		{"a list of one", "/redfish/v1/A: [bios.fw]", nil, platform.ErrMalformed, "no word and no list of several"},
		{"what is no text", "/redfish/v1/A: {bios: fw}", nil, platform.ErrMalformed, "no word and no list of several"},
		{"one twice", "/redfish/v1/A: [bios.fw, psu1.fw, bios.fw]", nil, platform.ErrMalformed, member + "/2: given twice"},
		{"a target that is no path", "A: bios.fw", nil, platform.ErrMalformed, at + "/A: "},
		{"a part that the hardware lacks", "/redfish/v1/A: [bios.fw, disk.fw]", nil, platform.ErrReference,
			member + "/1: no firmware that the controller flashes"},
		{"a firmware that the part lacks", "/redfish/v1/A: bios.os", nil, platform.ErrReference,
			member + "/0: no firmware that the controller flashes"},
		{"a part that the controller does not flash", "/redfish/v1/A: gpu1.fw", nil, platform.ErrReference,
			member + "/0: no firmware that the controller flashes"},
	} {
		t.Run(c.name, func(t *testing.T) {
			p, err := platform.Load(tree(map[string]string{bmcSet: bmcWith("{firmware-update: {refusals: {bad: {now: " +
				"{status: 400, form: empty}}}, targets: bad, targetFirmware: {" + c.stated + "}}}")}), b1)
			if !errors.Is(err, c.kind) || err != nil && !strings.Contains(err.Error(), c.refused) {
				t.Fatalf("Load = %v, want %v at %q", err, c.kind, c.refused)
			}
			if c.want == nil || err != nil {
				return
			}
			if got := p.Sets["bmc"].Capabilities.FirmwareUpdate.TargetFirmware["/redfish/v1/A"]; !slices.Equal(got, c.want) {
				t.Errorf("read %v, want %v", got, c.want)
			}
		})
	}
	t.Run("with targets that are not honoured", func(t *testing.T) {
		_, err := platform.Load(tree(map[string]string{
			bmcSet: bmcWith("{firmware-update: {targetFirmware: {/redfish/v1/A: bios.fw}}}")}), b1)
		if !errors.Is(err, platform.ErrMalformed) || !strings.HasSuffix(err.Error(), at+": given with no targets") {
			t.Errorf("Load = %v, want it refused", err)
		}
	})
}

// The id of an answer's message and its arguments are texts within their bounds, of an answer that has a message.
func TestFirmwareUpdateAnswerArgs(t *testing.T) {
	const at = "/capabilities/firmware-update/refusals/bad/now"
	for _, c := range []struct{ name, now, refused string }{
		{"one for each place", "form: redfish, messageId: ResourceNotFound, messageArgs: [Image, x]", ""},
		{"none, of a message with places", "form: redfish, messageId: ResourceNotFound", ""},
		{"more than the bound", "form: redfish, messageId: Unheard, messageArgs: [a, b, c, d, e, f, g, h, i]",
			at + "/messageArgs: more than 8 items"},
		{"an empty one", "form: redfish, messageId: ResourceNotFound, messageArgs: [Image, '']", at + "/messageArgs/1: "},
		{"an id over its bound", "form: redfish, messageId: " + strings.Repeat("m", 513), at + "/messageId: over 512 bytes"},
		{"of an answer with no body", "form: empty, messageArgs: [x]", at + "/messageArgs: given with no message to fill"},
	} {
		t.Run(c.name, func(t *testing.T) {
			_, err := platform.Load(tree(map[string]string{bmcSet: bmcWith("{firmware-update: {refusals: {bad: {now: " +
				"{status: 400, " + c.now + "}}}}}")}), b1)
			if (c.refused == "") != (err == nil) || err != nil && (!errors.Is(err, platform.ErrMalformed) ||
				!strings.Contains(err.Error(), c.refused)) {
				t.Errorf("Load = %v, want it refused at %q", err, c.refused)
			}
		})
	}
}

func TestFirmwareUpdatePhases(t *testing.T) {
	for _, c := range []struct {
		name, phases string
		loads        bool
	}{
		{"none stated", "", true},
		{"empty", "{}", false},
		{"stating only times of none", "{verify: {for: 0s}, apply: {for: 0s}}", false},
		{"every phase", "{transfer: {messages: [A.1]}, verify: {for: 10s, messages: [B.1]}, " +
			"apply: {for: 2m, messages: [C.1]}, activate: {messages: [D.1]}}", true},
		{"timings at the most", "{verify: {for: 1h}, apply: {for: 1h}}", true},
		{"a verify of no time", "{verify: {for: 0s}, apply: {for: 1s}}", true},
		{"a verify past the most", "{verify: {for: 1h1s}}", false},
		{"an apply past the most", "{apply: {for: 61m}}", false},
		{"a verify below none", "{verify: {for: -1s}}", false},
		{"an apply that is no duration", "{apply: {for: soon}}", false},
		{"a transfer that takes time", "{transfer: {for: 1s}}", false},
		{"an activate that takes time", "{activate: {for: 1s}}", false},
		{"a phase that is none", "{unpack: {for: 1s}}", false},
		{"a message that is no name", "{verify: {messages: ['a b']}}", false},
		{"eight messages over the phases", "{transfer: {messages: [a, b]}, verify: {messages: [c, d]}, " +
			"apply: {messages: [e, f]}, activate: {messages: [g, h]}}", true},
		{"nine messages over the phases", "{transfer: {messages: [a, b]}, verify: {messages: [c, d]}, " +
			"apply: {messages: [e, f]}, activate: {messages: [g, h, i]}}", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			params := "{}"
			if c.phases != "" {
				params = "{phases: " + c.phases + "}"
			}
			p, err := platform.Load(tree(map[string]string{bmcSet: bmcWith("{firmware-update: " + params + "}")}), b1)
			if c.loads != (err == nil) {
				t.Fatalf("Load = %v; want it to load: %v", err, c.loads)
			}
			if err != nil && !errors.Is(err, platform.ErrMalformed) {
				t.Errorf("refused as %v, want malformed", err)
			}
			if c.loads && (p.Sets["bmc"].Capabilities.FirmwareUpdate.Phases != nil) != (c.phases != "") {
				t.Errorf("phases read as %+v for %q", p.Sets["bmc"].Capabilities.FirmwareUpdate.Phases, c.phases)
			}
		})
	}
	t.Run("the phases are read as written", func(t *testing.T) {
		p, err := platform.Load(tree(map[string]string{bmcSet: bmcWith("{firmware-update: {phases: {transfer: " +
			"{messages: [A.1]}, verify: {for: 10s, messages: [B.1, B.2]}, apply: {for: 2m}}}}")}), b1)
		if err != nil {
			t.Fatal(err)
		}
		ph := p.Sets["bmc"].Capabilities.FirmwareUpdate.Phases
		if !slices.Equal(ph.Transfer.Messages, []string{"A.1"}) || ph.Verify.For != 10*time.Second ||
			!slices.Equal(ph.Verify.Messages, []string{"B.1", "B.2"}) || ph.Apply.For != 2*time.Minute ||
			len(ph.Apply.Messages) != 0 || len(ph.Activate.Messages) != 0 {
			t.Errorf("read %+v", ph)
		}
	})
}

// What the activate phase states of the resets a controller does by itself, over a bmc that powers the host and flashes a bios
// that a host reset realises and power supplies that only an AC cycle does.
func TestFirmwareUpdateActivate(t *testing.T) {
	image := edit("hardware.yaml", "  bios.fw: {realisedBy: host-reset}\n",
		"  bios.fw: {realisedBy: host-reset}\n  bmc.image: {realisedBy: controller-reset}\n")
	own := func(rule string) map[string]string {
		hw := strings.Replace(image["hardware.yaml"], "  bios: {kind: bios, firmware: [fw]}\n",
			"  bios: {kind: bios, firmware: [fw]}\n  bmc: {kind: bmc, firmware: [image]}\n", 1)
		hw = strings.Replace(hw, "flash: [bios, ", "flash: [bios, bmc, ", 1)
		return map[string]string{"hardware.yaml": strings.Replace(hw, "bios.fw: {realisedBy: host-reset}", "bios.fw: "+rule, 1)}
	}
	const host, dc = "{realisedBy: host-reset}", "{realisedBy: dc-cycle}"
	others := own(host)
	others["hardware.yaml"] = strings.Replace(others["hardware.yaml"], "flash: [bios, bmc, ", "flash: [bios, ", 1)
	unpowered := own(host)
	unpowered["hardware.yaml"] = strings.Replace(unpowered["hardware.yaml"], "power: host, ", "", 1)
	for _, c := range []struct {
		name, activate, task string
		tree                 map[string]string
		want                 platform.ActivatePhase
		refused              string
	}{
		{"the controller's own reset", "{resets: [controller-reset]}", "", own(host),
			platform.ActivatePhase{Resets: []string{"controller-reset"}}, ""},
		{"its computer's and its own, each with its firmware", "{resets: [host-reset, controller-reset]}", "", own(host),
			platform.ActivatePhase{Resets: []string{"host-reset", "controller-reset"}}, ""},
		{"a stronger reset for what a weaker one realises", "{resets: [dc-cycle]}", "", own(host),
			platform.ActivatePhase{Resets: []string{"dc-cycle"}}, ""},
		{"a state", "{state: Pending}", "", nil, platform.ActivatePhase{State: "Pending"}, ""},
		{"the state it has where none is given", "{state: Running}", "", nil, platform.ActivatePhase{State: "Running"}, ""},
		{"resets of a task that completes as the image is applied", "{resets: [host-reset]}", "applied", nil,
			platform.ActivatePhase{Resets: []string{"host-reset"}}, ""},
		{"nothing, in phases that state nothing else", "{}", "", nil, platform.ActivatePhase{},
			"phases of no message, no time, and no state or resets"},
		{"no reset", "{resets: []}", "", nil, platform.ActivatePhase{}, "/resets: empty"},
		{"one twice", "{resets: [host-reset, host-reset]}", "", nil, platform.ActivatePhase{}, "/resets/1: given twice"},
		{"one that takes the controller's own power", "{resets: [ac-cycle]}", "", nil, platform.ActivatePhase{},
			"/resets/0: "},
		{"a class that is no reset", "{resets: [none]}", "", nil, platform.ActivatePhase{}, "/resets/0: "},
		{"a state of a task that is done", "{state: Completed}", "", nil, platform.ActivatePhase{}, "/state: "},
		{"a state in another case", "{state: pending}", "", nil, platform.ActivatePhase{}, "/state: "},
		{"a state of a task that completes as the image is applied", "{state: Pending}", "applied", nil,
			platform.ActivatePhase{}, "/state: given, where the task is done before its image waits"},
		{"a state of a task that completes as the image has arrived", "{state: Pending}", "transferred", nil,
			platform.ActivatePhase{}, "/state: given, where the task is done before its image waits"},
		{"a reset that realises nothing it flashes", "{resets: [controller-reset]}", "", nil, platform.ActivatePhase{},
			"/resets/0: a reset that it would do for no firmware"},
		{"a reset that realises only what it does not flash", "{resets: [controller-reset]}", "", others,
			platform.ActivatePhase{}, "/resets/0: a reset that it would do for no firmware"},
		{"a stronger reset beside the weaker one that is enough", "{resets: [host-reset, dc-cycle]}", "", own(host),
			platform.ActivatePhase{}, "/resets/1: a reset that it would do for no firmware"},
		{"a weaker reset than its firmware needs", "{resets: [host-reset]}", "", own(dc), platform.ActivatePhase{},
			"/resets/0: a reset that it would do for no firmware"},
		{"a reset of a computer that it does not power", "{resets: [host-reset]}", "", unpowered, platform.ActivatePhase{},
			"/resets/0: a reset of a computer that the controller does not power"},
		{"its own reset where it powers no computer", "{resets: [controller-reset]}", "", unpowered,
			platform.ActivatePhase{Resets: []string{"controller-reset"}}, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			files := maps.Clone(c.tree)
			if files == nil {
				files = map[string]string{}
			}
			task := ""
			if c.task != "" {
				task = "task: {completes: " + c.task + "}, "
			}
			files["topology.yaml"] = answering
			files[bmcSet] = bmcWith("{firmware-update: {" + task + "phases: {activate: " + c.activate + "}}}")
			p, err := platform.Load(tree(files), b1)
			if c.refused != "" {
				if !errors.Is(err, platform.ErrMalformed) || !strings.Contains(err.Error(), c.refused) {
					t.Errorf("Load = %v, want it malformed at %s", err, c.refused)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if got := p.Sets["bmc"].Capabilities.FirmwareUpdate.Phases.Activate; got.State != c.want.State ||
				!slices.Equal(got.Resets, c.want.Resets) {
				t.Errorf("read %+v, want %+v", got, c.want)
			}
		})
	}
}

// The reset that a controller does for an image is the weakest of those stated that realises it.
func TestActivateReset(t *testing.T) {
	for _, c := range []struct {
		stated         []string
		realisedBy, of string
	}{
		{[]string{"dc-cycle", "host-reset"}, "host-reset", "host-reset"},
		{[]string{"dc-cycle", "host-reset"}, "dc-cycle", "dc-cycle"},
		{[]string{"controller-reset", "dc-cycle"}, "host-reset", "dc-cycle"},
		{[]string{"host-reset"}, "dc-cycle", ""},
		{[]string{"host-reset", "dc-cycle"}, "controller-reset", ""},
		{[]string{"controller-reset"}, "controller-reset", "controller-reset"},
		{[]string{"controller-reset", "host-reset", "dc-cycle"}, "ac-cycle", ""},
		{[]string{"controller-reset", "host-reset", "dc-cycle"}, "none", ""},
		{nil, "controller-reset", ""},
	} {
		if got := (platform.ActivatePhase{Resets: c.stated}).Reset(c.realisedBy); got != c.of {
			t.Errorf("of %v, that for an image a %s realises is %q, want %q", c.stated, c.realisedBy, got, c.of)
		}
	}
}

func TestFirmwareUpdateLock(t *testing.T) {
	const phases = "phases: {verify: {for: 1s}}, busy: busy, refusals: {busy: {now: {status: 409, form: redfish, " +
		"messageId: ResourceInUse}}}"
	const taskBusy = "phases: {verify: {for: 1s}}, busy: busy, refusals: {busy: {task: {phase: transfer}}}"
	for _, c := range []struct {
		name, params string
		loads        bool
		want         []string
	}{
		{"none stated", phases, true, nil},
		{"the manager reset", phases + ", lock: [manager-reset]", true, []string{"manager-reset"}},
		{"both", phases + ", lock: [writes, manager-reset]", true, []string{"writes", "manager-reset"}},
		{"a busy form that is a task, with no lock", taskBusy, true, nil},
		{"empty", phases + ", lock: []", false, nil},
		{"null", phases + ", lock: ~", false, nil},
		{"one twice", phases + ", lock: [writes, writes]", false, nil},
		{"one it cannot lock", phases + ", lock: [reads]", false, nil},
		{"one in another case", phases + ", lock: [Writes]", false, nil},
		{"one that is no text", phases + ", lock: [{writes: true}]", false, nil},
		{"a lock that is no list", phases + ", lock: writes", false, nil},
		{"a lock with no phases", "busy: busy, refusals: {busy: {now: {status: 409, form: redfish, " +
			"messageId: ResourceInUse}}}, lock: [manager-reset]", false, nil},
		{"a lock with no busy form", "phases: {verify: {for: 1s}}, lock: [manager-reset]", false, nil},
		{"a lock whose busy form is a task", taskBusy + ", lock: [manager-reset]", false, nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			p, err := platform.Load(tree(map[string]string{bmcSet: bmcWith("{firmware-update: {" + c.params + "}}")}), b1)
			if c.loads != (err == nil) {
				t.Fatalf("Load = %v; want it to load: %v", err, c.loads)
			}
			if err != nil {
				if !errors.Is(err, platform.ErrMalformed) {
					t.Errorf("refused as %v, want malformed", err)
				}
				return
			}
			if got := p.Sets["bmc"].Capabilities.FirmwareUpdate.Lock; !slices.Equal(got, c.want) {
				t.Errorf("the lock read as %v, want %v", got, c.want)
			}
		})
	}
}

func TestFirmwareUpdateFetch(t *testing.T) {
	p, err := platform.Load(tree(map[string]string{bmcSet: bmcWith("{firmware-update: {refusals: {bad: {now: {status: 400, " +
		"form: empty}}}, fetch: {protocols: [HTTPS, HTTP], limit: 90s, background: true}, fetchFailed: bad}}")}), b1)
	if err != nil {
		t.Fatal(err)
	}
	f := p.Sets["bmc"].Capabilities.FirmwareUpdate
	if f.Fetch == nil || !slices.Equal(f.Fetch.Protocols, []string{"HTTPS", "HTTP"}) || f.Fetch.Limit != 90*time.Second ||
		!f.Fetch.Background || f.FetchFailed != "bad" {
		t.Errorf("read %+v, want the fetch as written", f)
	}
}

// A task that is done once the image has arrived ends in no phase after that, as one that is done later may.
func TestTaskRefusalPhase(t *testing.T) {
	const late = "/capabilities/firmware-update/refusals/bad/task/phase: after the image has arrived, where the task is done"
	for _, c := range []struct {
		completes, phase string
		ok               bool
	}{
		{"transferred", "transfer", true}, {"transferred", "verify", true}, {"transferred", "apply", false},
		{"transferred", "activate", false}, {"applied", "apply", true}, {"activated", "activate", true},
	} {
		_, err := platform.Load(tree(map[string]string{bmcSet: bmcWith("{firmware-update: {task: {completes: " + c.completes +
			"}, phases: {verify: {for: 1s}}, refusals: {bad: {task: {phase: " + c.phase + "}}}}}")}), b1)
		if c.ok && err != nil || !c.ok && (!errors.Is(err, platform.ErrMalformed) || !strings.HasSuffix(err.Error(), late)) {
			t.Errorf("a task %s, refused in %s: Load = %v, want taken %v", c.completes, c.phase, err, c.ok)
		}
	}
}

// A list that is refused empty is refused null too, which the decoder would read as left out.
func TestFirmwareUpdateNullLists(t *testing.T) {
	for at, params := range map[string]string{
		"requires":               "{requires: ~}",
		"targetFirmware":         "{targetFirmware: ~}",
		"phases/activate/resets": "{phases: {verify: {for: 1s}, activate: {resets: ~}}}",
	} {
		_, err := platform.Load(tree(map[string]string{bmcSet: bmcWith("{firmware-update: " + params + "}")}), b1)
		if !errors.Is(err, platform.ErrMalformed) ||
			!strings.Contains(err.Error(), ": /capabilities/firmware-update/"+at+": a null") {
			t.Errorf("a null at %s: Load = %v, want it refused there", at, err)
		}
	}
}

func TestFirmwareUpdateRequires(t *testing.T) {
	const good = "{that: 'mirror(bios.mode.active) == Plain', refusal: off}"
	many := func(n int) string { return strings.TrimSuffix(strings.Repeat(good+", ", n), ", ") }
	for _, c := range []struct {
		name, requires, at string
		kind               error
	}{
		{"one of a choice", good, "", nil},
		{"at the bound", many(64), "", nil},
		{"past the bound", many(65), ": empty, or more than 64 entries", platform.ErrMalformed},
		{"none", "", ": empty, or more than 64 entries", platform.ErrMalformed},
		{"a refusal that is not stated", good + ", {that: 'mirror(bios.mode.active) == Plain', refusal: other}",
			"/1/refusal: no refusal that refusals states", platform.ErrMalformed},
		{"no refusal", "{that: 'mirror(bios.mode.active) == Plain'}", "/0/refusal: no refusal that refusals states",
			platform.ErrMalformed},
		{"no condition", "{refusal: off}", "/0/that: a guard of another form than mirror, of a key, equal or not to a word",
			platform.ErrMalformed},
		{"a key that the machine lacks", good + ", {that: 'mirror(bios.other.active) == Plain', refusal: off}",
			"/1/that: a key at which the machine holds nothing", platform.ErrReference},
		{"a value that the choice lacks", "{that: 'mirror(bios.mode.active) == Other', refusal: off}",
			"/0/that: a value that the choice does not have", platform.ErrMalformed},
	} {
		t.Run(c.name, func(t *testing.T) {
			p, err := platform.Load(tree(map[string]string{"hardware.yaml": choosing(aMode, ""),
				bmcSet: bmcWith("{firmware-update: {refusals: {off: {now: {status: 409, form: empty}}}, requires: [" +
					c.requires + "]}}")}), b1)
			if !errors.Is(err, c.kind) ||
				err != nil && !strings.HasSuffix(err.Error(), ": /capabilities/firmware-update/requires"+c.at) {
				t.Fatalf("Load = %v, want %v at %q", err, c.kind, c.at)
			}
			want := platform.UpdateRequirement{That: "mirror(bios.mode.active) == Plain", Refusal: "off"}
			if err == nil {
				if got := p.Sets["bmc"].Capabilities.FirmwareUpdate.Requires; len(got) != strings.Count(c.requires, "that:") ||
					got[0] != want {
					t.Errorf("read %+v, want each as written", got)
				}
			}
		})
	}
}
