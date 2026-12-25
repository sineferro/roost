// SPDX-License-Identifier: BSD-3-Clause

// Package marker creates, checks and removes the UNSANITIZED marker, the file that says a directory holds raw data.
//
// A marker names the tool that wrote it and its version, and only a tool of this package can write one. Present and Above
// say whether a tree or a parent directory carries one, so that a tool can refuse marked output. Removing a marker is
// the sanitizer's, which exports it only for a trace it has scanned.
//
// The version is that of the roost module in the program, which version.Code gives, and not of the program. A tyto from
// before roost was a program of its own named the tools after itself, tyto capture and so on, with its own version: those
// texts are read as the same tools, and written no more.
package marker
