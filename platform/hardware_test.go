// SPDX-License-Identifier: BSD-3-Clause

package platform_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/sineferro/roost/platform"
)

// A host's timings load as stated, each within a day, for a computer the hardware has; a controller's boot alike.
func TestHostTimings(t *testing.T) {
	hosts := "hosts:\n  host: {post: [{state: A, for: 2s}, {state: B, for: 24h}], complete: C, shutdownTime: 3s, powerTime: 4s}\n"
	day := "hosts:\n  host: {post: [{state: A, for: 24h}], complete: C, shutdownTime: 24h, powerTime: 24h}\n"
	p := load(t, tree(map[string]string{"hardware.yaml": base["hardware.yaml"] + day}), b1)
	if h := p.Hardware.Hosts["host"]; *h.PowerTime != 24*time.Hour || *h.ShutdownTime != 24*time.Hour {
		t.Errorf("a host of timings of a day loads %+v", p.Hardware.Hosts["host"])
	}
	p = load(t, tree(map[string]string{"hardware.yaml": base["hardware.yaml"] + strings.Replace(hosts, "complete: C",
		"complete: C, noBoot: D, settings: {part: bios, firmware: fw, kept: true}", 1)}), b1)
	h := p.Hardware.Hosts["host"]
	if len(h.Post) != 2 || h.Post[1] != (platform.PostStep{State: "B", For: 24 * time.Hour}) || h.Complete != "C" ||
		h.NoBoot != "D" || *h.Settings != (platform.HostSettings{Part: "bios", Firmware: "fw", Kept: true}) ||
		*h.ShutdownTime != 3*time.Second || *h.PowerTime != 4*time.Second {
		t.Errorf("host %+v, want it as stated", h)
	}
	sixtyFour := strings.Replace(hosts, "[{state: A, for: 2s}, {state: B, for: 24h}]", posts(64), 1)
	if p := load(t, tree(map[string]string{"hardware.yaml": base["hardware.yaml"] + sixtyFour}), b1); len(
		p.Hardware.Hosts["host"].Post) != 64 {
		t.Errorf("a POST of 64 states loads %d", len(p.Hardware.Hosts["host"].Post))
	}
	if h.ConsolePort != "" {
		t.Errorf("a host that states no console port loads %q", h.ConsolePort)
	}
	for _, port := range []string{"ttyS0", "ttyS1"} {
		at := strings.Replace(hosts, "complete: C", "complete: C, consolePort: "+port, 1)
		p := load(t, tree(map[string]string{"hardware.yaml": base["hardware.yaml"] + at}), b1)
		if got := p.Hardware.Hosts["host"].ConsolePort; got != port {
			t.Errorf("a console on %s loads %q", port, got)
		}
	}
	unstated := strings.Replace(hosts, "shutdownTime: 3s", "shutdownTime: ", 1)
	unset := tree(map[string]string{"hardware.yaml": base["hardware.yaml"] + unstated})
	if h := load(t, unset, b1).Hardware.Hosts["host"]; h.ShutdownTime != nil {
		t.Errorf("a shutdown left empty loads %v, want none", *h.ShutdownTime)
	}
	boot := with("hardware.yaml", "power: host, flash", "power: host, boot: 24h, flash")
	if p := load(t, tree(map[string]string{"hardware.yaml": boot}), b1); *p.Hardware.Wiring["bmc"].Boot != 24*time.Hour {
		t.Errorf("controller boot %v, want a day", *p.Hardware.Wiring["bmc"].Boot)
	}
	for _, c := range []struct {
		name, edit string
		want       error
	}{
		{"a host of no computer", strings.Replace(hosts, "  host:", "  gpu1:", 1), platform.ErrReference},
		{"a POST state held too long", strings.Replace(hosts, "24h", "24h1s", 1), platform.ErrMalformed},
		{"a POST state named twice", strings.Replace(hosts, "state: B", "state: A", 1), platform.ErrMalformed},
		{"a POST state of the boot complete", strings.Replace(hosts, "state: B", "state: C", 1), platform.ErrMalformed},
		{"a POST state unnamed", strings.Replace(hosts, "state: B", "state: ''", 1), platform.ErrMalformed},
		{"the old key shutdown", strings.Replace(hosts, "shutdownTime: 3s", "shutdown: 3s", 1), platform.ErrMalformed},
		{"the old key power", strings.Replace(hosts, "powerTime: 4s", "power: 4s", 1), platform.ErrMalformed},
		{"a shutdown of none", strings.Replace(hosts, "shutdownTime: 3s", "shutdownTime: 0s", 1), platform.ErrMalformed},
		{"a power delay of none", strings.Replace(hosts, "powerTime: 4s", "powerTime: 0s", 1), platform.ErrMalformed},
		{"a host that completes at nothing", strings.Replace(hosts, "complete: C", "complete: ''", 1), platform.ErrMalformed},
		{"a no-boot state of nothing", strings.Replace(hosts, "complete: C", "complete: C, noBoot: ''", 1),
			platform.ErrMalformed},
		{"a no-boot state of the POST", strings.Replace(hosts, "complete: C", "complete: C, noBoot: B", 1),
			platform.ErrMalformed},
		{"settings held by no part", strings.Replace(hosts, "complete: C",
			"complete: C, settings: {part: nic, firmware: fw}", 1), platform.ErrReference},
		{"settings held by a part with no firmware", strings.Replace(hosts, "complete: C",
			"complete: C, settings: {part: baseboard, firmware: fw}", 1), platform.ErrReference},
		{"settings held by a firmware the part lacks", strings.Replace(hosts, "complete: C",
			"complete: C, settings: {part: bios, firmware: me}", 1), platform.ErrReference},
		{"settings held by a part and no firmware", strings.Replace(hosts, "complete: C",
			"complete: C, settings: {part: bios}", 1), platform.ErrReference},
		{"a no-boot state of the boot complete", strings.Replace(hosts, "complete: C", "complete: C, noBoot: C", 1),
			platform.ErrMalformed},
		{"a console on a third port", strings.Replace(hosts, "complete: C", "complete: C, consolePort: ttyS2", 1),
			platform.ErrMalformed},
		{"a console on a device's path", strings.Replace(hosts, "complete: C", "complete: C, consolePort: /dev/ttyS1", 1),
			platform.ErrMalformed},
		{"a console on nothing", strings.Replace(hosts, "complete: C", "complete: C, consolePort: ''", 1),
			platform.ErrMalformed},
		{"a negative shutdown", strings.Replace(hosts, "shutdownTime: 3s", "shutdownTime: -1s", 1), platform.ErrMalformed},
		{"a power delay past a day", strings.Replace(hosts, "powerTime: 4s", "powerTime: 24h1s", 1), platform.ErrMalformed},
		{"65 POST states", strings.Replace(hosts, "[{state: A, for: 2s}, {state: B, for: 24h}]", posts(65), 1),
			platform.ErrMalformed},
	} {
		_, err := platform.Load(tree(map[string]string{"hardware.yaml": base["hardware.yaml"] + c.edit}), b1)
		if !errors.Is(err, c.want) {
			t.Errorf("%s: Load = %v, want %v", c.name, err, c.want)
		}
	}
	none := with("hardware.yaml", "power: host, flash", "power: host, boot: 0s, flash")
	if _, err := platform.Load(tree(map[string]string{"hardware.yaml": none}), b1); !errors.Is(err, platform.ErrMalformed) {
		t.Errorf("a controller boot of none: Load = %v, want refused", err)
	}
	long := with("hardware.yaml", "power: host, flash", "power: host, boot: 24h1s, flash")
	if _, err := platform.Load(tree(map[string]string{"hardware.yaml": long}), b1); !errors.Is(err, platform.ErrMalformed) {
		t.Errorf("a controller boot over a day: Load = %v, want refused", err)
	}
}

func TestModelErrors(t *testing.T) {
	hw := func(old, new string) map[string]string { return edit("hardware.yaml", old, new) }
	fed := func(sources, graph string) map[string]string {
		return hw(feeds, "sources: {feed-a: {external: true}, "+sources+"}\n  graph: {feed-a: [psu1], "+graph+"}\n")
	}
	for _, c := range []struct {
		name  string
		edits map[string]string
		want  error
		file  string // the file the refusal names, when another check could refuse the tree too
	}{
		{"a component name with a dot", hw("  bridge1:", "  bridge.1:"), platform.ErrMalformed, ""},
		{"a component named for the node", hw("  bridge1:", "  node:"), platform.ErrMalformed, ""},
		{"a computer and a component with one id", hw("  bridge1:", "  host:"), platform.ErrMalformed, ""},
		{"a class with a slash", hw("class: x3", "class: x/3"), platform.ErrMalformed, ""},
		{"a parent spelled node", hw("parent: host", "parent: node"), platform.ErrReference, ""},
		{"a component that is its own parent", hw("parent: host", "parent: gpu1"), platform.ErrMalformed, ""},
		{"a parent cycle", hw("  gpu1: {parent: host,",
			"  bridge1: {parent: gpu1, regions: [power]}\n  gpu1: {parent: bridge1,"),
			platform.ErrMalformed, ""},
		{"a computer under a component", hw("    regions: [power, boot-progress]\n",
			"    parent: bridge1\n    regions: [power, boot-progress]\n"),
			platform.ErrMalformed, ""},
		{"a flash pattern that matches nothing", hw(`flash: [bios, "psu*"]`, `flash: [bios, "psu*", "cpld*"]`),
			platform.ErrReference, ""},
		{"a sensor pattern that matches nothing", hw(`sensors: ["psu*.*"]`, `sensors: ["fan*.*"]`), platform.ErrReference, ""},
		{"a pattern that is not a pattern", hw(`sensors: ["psu*.*"]`, `sensors: ["psu[.*"]`), platform.ErrMalformed, ""},
		{"a flash two controllers report", hw(`flash: ["gpu*", "bridge*"]`, `flash: ["gpu*", "bridge*", bios]`),
			platform.ErrMalformed, ""},
		{"power wired to something that is not a computer", hw("power: host", "power: gpu1"), platform.ErrReference, ""},
		{"a power graph from an unknown feed", hw("graph: {feed-a: [psu1]}", "graph: {feed-b: [psu1]}"),
			platform.ErrReference, ""},
		{"a power graph to an unknown part", hw("graph: {feed-a: [psu1]}", "graph: {feed-a: [psu9]}"), platform.ErrReference, ""},
		{"a part that feeds itself", fed("psu1: {}", "psu1: [psu1]"), platform.ErrMalformed, ""},
		{"a part fed by one that it feeds", fed("psu1: {}, gpu1: {}, baseboard: {}",
			"psu1: [gpu1], gpu1: [bridge1, baseboard], baseboard: [psu1]"), platform.ErrMalformed, ""},
		{"a signal of no component", hw("  gpu1.temp:", "  gpu9.temp:"), platform.ErrReference, ""},
		{"a board that is not a component", hw("board: baseboard", "board: tray"), platform.ErrReference, ""},
		{"a part that is its own board", hw("baseboard: {kind: board}", "baseboard: {kind: board, board: baseboard}"),
			platform.ErrMalformed, ""},
		{"a part carried by a part it carries", hw("baseboard: {kind: board}", "baseboard: {kind: board, board: gpu1}"),
			platform.ErrMalformed, ""},
		{"a controller seen through no join", edit("topology.yaml",
			"joins:\n  - {from: bmc, to: rly, mode: redirect, readiness: host-boot-complete}\n",
			"joins: []\n"), platform.ErrReference, "topology.yaml"},
		{"a join mode but redirect", edit("topology.yaml",
			"joins:\n  - {from: bmc, to: rly, mode: redirect, readiness: host-boot-complete}\n",
			"joins:\n  - {from: bmc, to: rly, mode: aggregation-service, readiness: always}\n"),
			platform.ErrMalformed, "topology.yaml"},
		{"a join with no readiness", edit("topology.yaml",
			"joins:\n  - {from: bmc, to: rly, mode: redirect, readiness: host-boot-complete}\n",
			"joins:\n  - {from: bmc, to: rly, mode: redirect}\n"), platform.ErrMalformed, "topology.yaml"},
		{"a join with an unknown readiness", edit("topology.yaml",
			"joins:\n  - {from: bmc, to: rly, mode: redirect, readiness: host-boot-complete}\n",
			"joins:\n  - {from: bmc, to: rly, mode: redirect, readiness: host-ready}\n"),
			platform.ErrMalformed, "topology.yaml"},
		{"a join that names a link", edit("topology.yaml",
			"joins:\n  - {from: bmc, to: rly, mode: redirect, readiness: host-boot-complete}\n",
			"joins:\n  - {from: bmc, to: rly, mode: redirect, link: usb-net, readiness: host-boot-complete}\n"),
			platform.ErrMalformed, "topology.yaml"},
		{"a computer named for the node", hw("  host: {}", "  host: {}\n  node: {}"), platform.ErrMalformed, "hardware.yaml"},
	} {
		t.Run(c.name, func(t *testing.T) {
			p, err := platform.Load(tree(c.edits), b1)
			if !errors.Is(err, c.want) || p != nil {
				t.Fatalf("Load = %v, %v; want %v", p, err, c.want)
			}
			if file := c.file; file != "" && !strings.Contains(err.Error(), file) {
				t.Errorf("Load = %v, want the refusal to name %s", err, file)
			}
		})
	}
	t.Run("both readiness words load", func(t *testing.T) {
		for _, word := range []string{"host-boot-complete", "always"} {
			p := load(t, tree(edit("topology.yaml", "readiness: host-boot-complete", "readiness: "+word)), b1)
			if got := p.Topology.Joins[0].Readiness; string(got) != word {
				t.Errorf("readiness %q, want %q", got, word)
			}
		}
	})
	t.Run("a component may sit under another, and a part may transform a parent event", func(t *testing.T) {
		p := load(t, tree(hw("  gpu1: {parent: host,",
			"  bridge1: {parent: gpu1, regions: [power], parentEvents: {ac-loss: propagate}}\n  gpu1: {parent: host,")), b1)
		if p.Hardware.Statechart["bridge1"].Parent != "gpu1" {
			t.Errorf("statechart %+v", p.Hardware.Statechart)
		}
	})
}
