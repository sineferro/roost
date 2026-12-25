// SPDX-License-Identifier: BSD-3-Clause

// Package version names the source a binary was built from.
package version

import (
	"cmp"
	"runtime/debug"
	"strings"
)

var stamped string

// Set makes stamp, unless it is empty, the version of this build. A program calls it once, before anything reads the
// version, with a variable of its own main package, which -ldflags -X sets from git at build time; see scripts/version.sh.
// The variable is not here because -X drops the name of one that is not there without a word, as this package's would
// be once a program of another module uses it.
func Set(stamp string) { stamped = stamp }

// Code is the version of the roost module in this build, the same in every program that holds the same roost, whatever its
// own version: Go's version of the module and never a stamp, since a program of another module knows no more of the roost
// in it.
func Code() string {
	info, _ := debug.ReadBuildInfo()
	return hooked(codeIn(info))
}

// Build is Code as a field that holds a version alone gives it: after roost/, since one with none before it is that of a
// tyto from before roost was a module of its own.
func Build() string { return "roost/" + Code() }

// codeIn is the version of the roost module that info gives, as the program's own module or among what it is built with,
// and unknown where it gives none.
func codeIn(info *debug.BuildInfo) string {
	if info != nil && info.Main.Path == module {
		return released(info.Main.Version)
	}
	return cmp.Or(roostIn(info), unknown)
}

// Identified says whether Code names the code of this build: an unknown version does not, nor one of a work tree with
// changes.
func Identified() bool {
	v := Code()
	return v != unknown && !strings.HasSuffix(v, "+dirty")
}

// String is the version of this build: its stamp, else what Go's build information gives.
func String() string {
	if stamped != "" {
		return hooked(stamped)
	}
	info, _ := debug.ReadBuildInfo()
	return hooked(fromBuild(info))
}

// module is the path of the module that holds the capture tools and the formats.
const module = "github.com/sineferro/roost"

const unknown = "unknown"

// Roost is the version of the roost module in this build, "" in a build of that module's own program.
func Roost() string {
	info, _ := debug.ReadBuildInfo()
	return roostIn(info)
}

// roostIn is the version of the roost module that info lists among what the program is built with: unknown where it was
// built from a directory, "" where there is none.
func roostIn(info *debug.BuildInfo) string {
	if info == nil {
		return ""
	}
	for _, dep := range info.Deps {
		if dep.Path != module {
			continue
		}
		if dep.Replace != nil {
			dep = dep.Replace
		}
		return released(dep.Version)
	}
	return ""
}

// released is v, a module's version in Go's build information, and unknown where that is none.
func released(v string) string {
	if v == "" || v == "(devel)" {
		return unknown
	}
	return v
}

// fromBuild is the version info gives: the VCS revision cut to seven characters, -dirty when the tree
// was modified; else a module version, as go install of a tagged module records; else unknown.
func fromBuild(info *debug.BuildInfo) string {
	if info == nil {
		return unknown
	}
	var rev, modified string
	for _, s := range info.Settings {
		switch s.Key {
		case "vcs.revision":
			rev = s.Value
		case "vcs.modified":
			modified = s.Value
		}
	}
	if len(rev) >= 7 {
		if modified == "true" {
			return rev[:7] + "-dirty"
		}
		return rev[:7]
	}
	return released(info.Main.Version)
}
