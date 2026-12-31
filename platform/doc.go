// SPDX-License-Identifier: BSD-3-Clause

// Package platform loads and validates a platform tree: the hardware model, the topology, bundles,
// and one controller set per controller and firmware level.
//
// Load reads a tree for one bundle. LoadBundles reads the whole tree, each file once, and gives a Platform for each bundle; it
// alone fills Platform.Bundles. Both refuse a tree when a file they read breaks a rule of the format, in words that name the
// file and never quote it. A set that none of the bundles selects, itself or for its templates, is read only where the recipe
// that emulates its controller at a bundle holds for its level too.
//
// A bundle gives each controller a level, and a set is what one controller is at one level: where its templates come from,
// its capabilities and its hand-written rows. A set of an exposed controller, one on a network, may list captures, the first
// its primary: the one that a start answers from when it names none. A joined controller is reached only through an exposed
// one, so its set takes its templates from the capture it was seen in, or from another of its own sets. A Platform is
// covered when each exposed controller's set has a primary capture of its own, taken at the very levels of the bundle.
//
// A capability is a type that holds parameters and checks them, and no more. What it makes a node do is the simulator's.
//
//   - platform.go: Platform and Set, the errors and the bounds. load.go: loading. load_captures.go: where a set's templates
//     come from, and the captures it lists.
//   - tree.go: the files a tree may hold. read.go: the bounded reader that decodes each.
//   - hardware.go, topology.go, firmware.go, controller_set.go, divergences.go, states.go, placement.go and pci_layout.go:
//     the types of the files, each with the rules it keeps. words.go: the words and names they share.
//   - hardware_rules.go: the expressions of a hardware file, parsed, and what they may name. hardware_events.go: the events
//     that reach a part.
//   - capabilities.go: the table of the capabilities, and those of no parameter or of one path. The files that begin
//     capability_: the others.
//   - ipmi.go and the files that begin ipmi_: what a set states for IPMI over LAN.
//   - emulation.go: how a controller's own firmware is run in an emulator, with emulation_parts.go for the parts on its buses,
//     emulation_adc.go for its analog inputs, emulation_storage.go for what it boots from and emulation_values.go for the
//     sizes and values. emulation_check.go: the rules it keeps. emulation_file.go: reading that file.
package platform
