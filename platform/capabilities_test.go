// SPDX-License-Identifier: BSD-3-Clause

package platform_test

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/sineferro/roost/platform"
	"github.com/sineferro/roost/testing/testkit"
)

// listOf is a YAML flow list of n short values.
func listOf(n int) string {
	vs := make([]string, n)
	for i := range vs {
		vs[i] = fmt.Sprintf("v%d", i)
	}
	return "[" + strings.Join(vs, ", ") + "]"
}

// posts is a YAML flow list of n POST states, each held a second.
func posts(n int) string {
	vs := make([]string, n)
	for i := range vs {
		vs[i] = fmt.Sprintf("{state: S%d, for: 1s}", i)
	}
	return "[" + strings.Join(vs, ", ") + "]"
}

// pointersOf is a YAML flow list of n stored pointers.
func pointersOf(n int) string {
	vs := make([]string, n)
	for i := range vs {
		vs[i] = fmt.Sprintf("{pointer: /v%d, kind: boolean}", i)
	}
	return "[" + strings.Join(vs, ", ") + "]"
}

// mapOf is a YAML flow map of n short entries.
func mapOf(n int) string {
	vs := make([]string, n)
	for i := range vs {
		vs[i] = fmt.Sprintf("T%d: on", i)
	}
	return "{" + strings.Join(vs, ", ") + "}"
}

// Each capability's parameters load in their forms, at each bound and in each switch position, and are refused one
// past a bound, out of a position, or not well formed.
func TestCapabilityParameters(t *testing.T) {
	long := strings.Repeat("x", 512)
	mirror := func(over string) string {
		return "mirrored-boot-order: {resource: '{system}/Oem/Fixed', pointer: /Order, modePointer: /Mode, modes: [A], " +
			"deviceAfter: ':'" + over + "}"
	}
	post := "post-code: {resource: '{manager}/Post', pointer: /Code, off: '0', init: [a]"
	for _, c := range []struct {
		name, caps string
		loads      bool
	}{
		{"every capability, at its defaults where it has them", "{reset: {}, boot-override: {}, boot-order: {}, " +
			mirror("") + ", staged-settings: {}, stored-settings: {resources: [/redfish/v1/X]}, " + post +
			"}, virtual-media: {protocols: [HTTP]}}", true},
		{"none", "{}", true},
		{"a capability of null", "{boot-order: null}", false},
		{"a capability of a tilde", "{boot-order: ~}", false},
		{"a capability left empty", "\n  boot-order:\n  reset: {}", false},
		{"64 reset acts", "{reset: {acts: " + mapOf(64) + "}}", true},
		{"65 reset acts", "{reset: {acts: " + mapOf(65) + "}}", false},
		{"a reset act of no name", "{reset: {acts: {On: ''}}}", false},
		{"every reset act", "{reset: {acts: {A: on, B: off, C: shutdown, D: restart, E: nmi, F: button, G: host-reset, " +
			"H: dc-cycle}}}", true},
		{"a reset act no system takes", "{reset: {acts: {On: explode}}}", false},
		{"64 override modes", "{boot-override: {modes: " + listOf(64) + "}}", true},
		{"65 override modes", "{boot-override: {modes: " + listOf(65) + "}}", false},
		{"an override that keeps its target once taken", "{boot-override: {targetAfterOnce: keep}}", true},
		{"an override that shows none once taken", "{boot-override: {targetAfterOnce: none}}", true},
		{"an override of another target once taken", "{boot-override: {targetAfterOnce: other}}", false},
		{"an enablement of 512 bytes", "{boot-override: {enablements: [" + long + "]}}", true},
		{"an enablement of 513 bytes", "{boot-override: {enablements: [x" + long + "]}}", false},
		{"a boot order with an unknown parameter", "{boot-order: {at: x}}", false},
		{"a boot order at a settings resource too", "{boot-order: {settings: '{system}/Settings'}}", true},
		{"a boot order at settings that are no path", "{boot-order: {settings: Settings}}", false},
		{"a boot order at settings that are the system", "{boot-order: {settings: '{system}'}}", false},
		{"an override at a settings resource too", "{boot-override: {settings: '{system}/Settings', livePatch: take}}", true},
		{"an override at settings that are no path", "{boot-override: {settings: Settings}}", false},
		{"an override at settings that are the system", "{boot-override: {settings: '{system}'}}", false},
		{"both boot capabilities at a settings resource alone", "{boot-override: {settings: '{system}/Settings', " +
			"livePatch: refuse}, boot-order: {settings: '{system}/Settings', livePatch: refuse}}", true},
		{"an override that nothing takes", "{boot-override: {livePatch: refuse}}", false},
		{"a boot order that nothing takes", "{boot-order: {livePatch: refuse}}", false},
		{"an override that the system stages", "{boot-override: {settings: '{system}/Settings', livePatch: stage}}", false},
		{"a boot order that the system stages", "{boot-order: {settings: '{system}/Settings', livePatch: stage}}", false},
		{"sessions kept across a reset, with a parameter", "{reset-keeps-sessions: {for: 1s}}", false},
		{"a mirrored boot order of no modes", "{" + strings.Replace(mirror(""), "modes: [A]", "modes: []", 1) + "}", false},
		{"a mirrored boot order of no device rule or mode", "{mirrored-boot-order: {resource: '{system}/Oem/Fixed', " +
			"pointer: /Order, modes: [A]}}", true},
		{"a mirrored boot order shown elsewhere than written", "{" + mirror(", showPointer: /Shown, showModePointer: /M2") +
			"}", true},
		{"a mirrored boot order shown at a pointer badly escaped", "{" + mirror(", showPointer: /a~2") + "}", false},
		{"64 mirrored modes", "{" + strings.Replace(mirror(""), "modes: [A]", "modes: "+listOf(64), 1) + "}", true},
		{"65 mirrored modes", "{" + strings.Replace(mirror(""), "modes: [A]", "modes: "+listOf(65), 1) + "}", false},
		{"a path of 512 bytes", "{" + strings.Replace(mirror(""), "/Oem/Fixed", "/"+strings.Repeat("p", 503), 1) + "}", true},
		{"a path of 513 bytes", "{" + strings.Replace(mirror(""), "/Oem/Fixed", "/"+strings.Repeat("p", 504), 1) + "}", false},
		{"a pointer of 512 bytes", "{" + strings.Replace(mirror(""), "pointer: /Order", "pointer: /"+long[1:], 1) + "}",
			true},
		{"a pointer of 513 bytes", "{" + strings.Replace(mirror(""), "pointer: /Order", "pointer: /"+long, 1) + "}",
			false},
		{"a mirrored boot order at a path out of the tree", "{" + strings.Replace(mirror(""), "/Oem/Fixed", "/../x", 1) +
			"}", false},
		{"a mirrored boot order at a path under no root", "{" + strings.Replace(mirror(""), "'{system}/Oem/Fixed'",
			"Oem/Fixed", 1) + "}", false},
		{"a mirrored boot order at a pointer to the root", "{" + strings.Replace(mirror(""), "pointer: /Order",
			"pointer: ''", 1) + "}", false},
		{"a mirrored boot order at a pointer badly escaped", "{" + strings.Replace(mirror(""), "pointer: /Order",
			"pointer: /a~2", 1) + "}", false},
		{"staged settings staging, by delta, at the next POST", "{staged-settings: {object: '{system}/Settings/Pending', " +
			"livePatch: stage, copy: delta, applyOn: next-post}}", true},
		{"staged settings refusing, in full, at once", "{staged-settings: {livePatch: refuse, copy: full, " +
			"applyOn: immediate}}", true},
		{"staged settings of another live patch", "{staged-settings: {livePatch: merge}}", false},
		{"staged settings of another copy", "{staged-settings: {copy: half}}", false},
		{"staged settings of another apply", "{staged-settings: {applyOn: reboot}}", false},
		{"staged settings on the system itself", "{staged-settings: {resource: '{system}', attributes: /Settings}}", true},
		{"staged settings under a manager",
			"{staged-settings: {resource: '{manager}/Config', object: '{manager}/Config/Pending'}}", true},
		{"staged settings at a pointer to the root", "{staged-settings: {resource: '{system}', attributes: '/'}}", false},
		{"staged settings at a pointer badly escaped", "{staged-settings: {attributes: /a~2}}", false},
		{"staged settings that fail an apply keeping them", "{staged-settings: {applyFailure: {messages: [A.1.Failed, " +
			"B.1.Bad], settings: kept}}}", true},
		{"staged settings that fail an apply emptying them", "{staged-settings: {applyFailure: {messages: [A.1.Failed], " +
			"settings: emptied}}}", true},
		{"a failed apply leaving the settings otherwise", "{staged-settings: {applyFailure: {messages: [A.1], " +
			"settings: merged}}}", false},
		{"a failed apply of no message", "{staged-settings: {applyFailure: {messages: [], settings: kept}}}", false},
		{"a failed apply of settings applied at once", "{staged-settings: {applyOn: immediate, applyFailure: " +
			"{messages: [A.1], settings: kept}}}", false},
		{"a failed apply of a message not an id", "{staged-settings: {applyFailure: {messages: ['a b'], settings: kept}}}",
			false},
		{"a failed apply of a message twice", "{staged-settings: {applyFailure: {messages: [A.1, A.1], settings: kept}}}",
			false},
		{"a failed apply of 9 messages", "{staged-settings: {applyFailure: {messages: [A.1, A.2, A.3, A.4, A.5, A.6, " +
			"A.7, A.8, A.9], settings: kept}}}", false},
		{"certificate replacement of a certificate", "{certificate-replace: {certificate: /redfish/v1/C/1}}", true},
		{"certificate replacement of no certificate", "{certificate-replace: {}}", false},
		{"certificate replacement of a certificate at no path", "{certificate-replace: {certificate: C/1}}", false},
		{"stored settings by pointer", "{stored-settings: {pointers: [{pointer: /Oem/X, kind: boolean}]}}", true},
		{"stored settings of a list of texts", "{stored-settings: {pointers: [{pointer: /X/Servers, kind: strings}]}}", true},
		{"stored settings of nothing", "{stored-settings: {}}", false},
		{"stored settings of another kind", "{stored-settings: {pointers: [{pointer: /X, kind: object}]}}", false},
		{"stored settings of any list", "{stored-settings: {pointers: [{pointer: /X, kind: array}]}}", false},
		{"stored settings at an identity", "{stored-settings: {pointers: [{pointer: /Id, kind: string}]}}", false},
		{"stored settings at an annotation", "{stored-settings: {pointers: [{pointer: /Oem/@odata.type, kind: string}]}}",
			false},
		{"stored settings at a password", "{stored-settings: {pointers: [{pointer: /Password, kind: string}]}}", false},
		{"stored settings of an account", "{stored-settings: {resources: [/redfish/v1/AccountService/Accounts/1]}}", false},
		{"stored settings of a session", "{stored-settings: {resources: [/redfish/v1/SessionService/Sessions/1]}}", false},
		{"stored settings of 64 pointers", "{stored-settings: {pointers: " + pointersOf(64) + "}}", true},
		{"stored settings of 65 pointers", "{stored-settings: {pointers: " + pointersOf(65) + "}}", false},
		{"stored settings of 64 resources", "{stored-settings: {resources: " + strings.ReplaceAll(listOf(64), "v",
			"/redfish/v1/v") + "}}", true},
		{"stored settings of 65 resources", "{stored-settings: {resources: " + strings.ReplaceAll(listOf(65), "v",
			"/redfish/v1/v") + "}}", false},
		{"a post code of no init codes", "{" + strings.Replace(post, "init: [a]", "init: []", 1) + "}}", false},
		{"a post code of no off code", "{" + strings.Replace(post, "off: '0'", "off: ''", 1) + "}}", false},
		{"a post code of 64 init codes", "{" + strings.Replace(post, "init: [a]", "init: "+listOf(64), 1) + "}}", true},
		{"a post code of 65 init codes", "{" + strings.Replace(post, "init: [a]", "init: "+listOf(65), 1) + "}}", false},
		{"virtual media of no protocols", "{virtual-media: {protocols: []}}", false},
		{"virtual media of an eject rule not a boolean", "{virtual-media: {protocols: [HTTP], ejectKeepsImage: maybe}}",
			false},
		{"virtual media of every DMTF protocol, from a collection, the protocol optional", "{virtual-media: {protocols: " +
			"[CIFS, FTP, SFTP, HTTP, HTTPS, NFS, SCP, TFTP], collection: '{manager}/VirtualMedia', protocolOptional: true}}",
			true},
		{"virtual media of a protocol it has no URL rule for", "{virtual-media: {protocols: [OEM]}}", false},
		{"virtual media from a collection not a path", "{virtual-media: {protocols: [HTTP], collection: Media}}", false},
		{"network links of the system's interfaces", "{network-links: {}}", true},
		{"network links of a collection under the manager", "{network-links: {collection: '{manager}/Interfaces'}}", true},
		{"network links from a collection not a path", "{network-links: {collection: Interfaces}}", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			fsys := tree(map[string]string{bmcSet: bmcWith(c.caps)})
			p, err := platform.Load(fsys, b1)
			if c.loads != (err == nil) {
				t.Fatalf("Load = %v; want it to load: %v", err, c.loads)
			}
			if err != nil && (!errors.Is(err, platform.ErrMalformed) || strings.Contains(testkit.Unplaced(err.Error()), "Oem")) {
				t.Errorf("refused as %v, want malformed in fixed words", err)
			}
			if c.loads && c.caps != "{}" && p.Sets["bmc"].Capabilities.On() == nil {
				t.Error("loaded with no capability named")
			}
		})
	}
}

// A set naming any one capability alone loads, and that one is what is on; the table holds a row for each capability.
func TestEveryCapabilityLoadsAlone(t *testing.T) {
	alone := map[string]string{"reset": "{}", "boot-override": "{}", "boot-order": "{}", "staged-settings": "{}",
		"mirrored-boot-order": "{resource: '{system}/Oem/Order', pointer: /Order}",
		"stored-settings":     "{pointers: [{pointer: /X, kind: boolean}]}",
		"post-code":           "{resource: '{manager}/Post', pointer: /Code, off: '0', init: [a]}",
		"virtual-media":       "{protocols: [HTTP]}", "network-links": "{}", "password-keeps-sessions": "{}",
		"reset-keeps-sessions": "{}",
		"desync":               "{effects: [{effect: power-on, outcome: dropped}]}",
		"surface-life":         "{redfish: {restart: 1s}}",
		"load":                 "{silent: {when: {connections: 1}}}",
		"firmware-update":      "{}",
		"attestation":          "{parts: [{part: gpu1, integrity: /redfish/v1/ComponentIntegrity/G1}]}",
		"event-log":            "{logs: {sel: {service: '{system}/Log', capacity: 1, full: stop, entries: {e: " + entry + "}}}}",
		"event-service":        "{subscriptions: 1, streams: 1, timeout: 1s}",
		"certificate-replace":  "{certificate: '{manager}/NetworkProtocol/HTTPS/Certificates/1'}",
		"machine-acts":         "{acts: [{path: '{system}/Actions/Oem/V.Reset', pointer: /ResetType, value: X, act: ac-cycle}]}",
		"choices":              "{places: [{choice: bios.mode, at: '{system}#/Mode'}]}",
		"certificates":         "{collections: [{collection: '{system}/C', most: 1}]}"}
	if len(alone) != len(platform.CapabilityNames()) {
		t.Fatalf("%d rows for %d capabilities", len(alone), len(platform.CapabilityNames()))
	}
	for _, name := range platform.CapabilityNames() {
		t.Run(name, func(t *testing.T) {
			fsys := tree(map[string]string{"hardware.yaml": choosing(aMode, ""),
				bmcSet: bmcWith("{" + name + ": " + alone[name] + "}")})
			p, err := platform.Load(fsys, b1)
			if err != nil {
				t.Fatalf("Load = %v", err)
			}
			if on := p.Sets["bmc"].Capabilities.On(); !slices.Equal(on, []string{name}) {
				t.Errorf("on = %v; want %s alone", on, name)
			}
		})
	}
}
