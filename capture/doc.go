// SPDX-License-Identifier: BSD-3-Clause

// Package capture crawls a BMC's Redfish service into a capture directory, read-only toward the BMC.
//
// Run is one capture, into a directory that MakeDir makes. Load and Reopen make one from settled settings, Flags, whose
// text the journal of a run records and a resume reads back. The crawl is bounded by caps on requests, runtime, bodies,
// links and log pages, and a run that hits one ends partial, which a later run resumes. The raw capture is written marked
// UNSANITIZED where git ignores it and is never served; the sanitizer takes the marker off only when its scan finds
// nothing. The run logs out on every exit path. A run ends with a shared exit code or one of
// ExitPartial, ExitAuth and ExitLogout.
//
// A program that uses this package calls version.Set and version.For first: the marker and capture.json name the build that
// made them, and a capture is resumed only by that build. Without For they have a version alone, which is how tyto's are
// written, and without Set that is the one Go's build information gives, or unknown. A build of an unknown version or of a
// modified tree, -dirty, resumes no capture.
package capture
