// SPDX-License-Identifier: BSD-3-Clause

// Package sanitize makes raw output safe to share.
//
// Run rewrites a capture directory, with a recorded trace and an exporter's metrics file taken with it, and RunPaired those
// two alone. Rule files class each property by name, so that identifiers get one stable pseudonym across the files of a
// run, and a report is written beside the output. The output stays marked UNSANITIZED until the residual scan finds
// nothing; a finding is reported by location and class, never by value. Prepare settles a run before its input exists.
// VerifyOutput runs the scan alone on a finished output, and ScanTrace on a trace. A key and the identity map hold the
// originals and stay with the operator.
//
// A program that uses this package calls version.Set and version.For first: the report, the stamp of a trace, the identity
// map and the markers name the build that made them. Without For they have a version alone, which is how tyto's are written,
// and without Set that is the one Go's build information gives, or unknown.
//
// # Stages
//
// A run first settles its settings, its key and rule files, and where the outputs go: settings.go, inputs.go, ruleset.go,
// waivers.go, place.go, and prepare.go for Prepare. Then runner.capture, or runner.pairedOnly for RunPaired, takes it through
// these in order, and no output is made before the sweep:
//
//   - Collect: read every input and note the originals it holds, by rule and by shape. collect.go, with collectbody.go,
//     collectheader.go, collecturl.go and collectcert.go for where they stand and collectwords.go for the words that are none;
//     collectdir.go, collecttrace.go, ipmi.go with ipmifields.go, inband.go and metrics.go for each form of input; formats.go
//     and tracein.go read them.
//   - Plan: draw a pseudonym for each original, in each form it is written in. plan.go; idmap.go carries a map in and out.
//   - Sweep: write each output with its originals replaced. sweep.go, with sweepurl.go and sweepkeys.go,
//     over the matcher of match.go; output.go, etags.go and traceout.go.
//   - Scan: read what was written, for what is left. scanner.go, with scandir.go, scantrace.go and scanjson.go for each form and
//     credscan.go for credentials; verify.go and recorded.go run it alone.
//   - Report: write the report and, when nothing was found, take the marker off, move the output from staging and stamp a
//     trace. job.go, stage.go, unmark.go, stamp.go.
//
// paired.go takes a trace and a metrics file through the same stages. Collect and Scan share the guards of shapes.go, which
// tell a shape that is no identifier. Each stage finds URLs by freetext.go, reads JSON by json.go, opens coded bodies by
// coding.go and tells the schemas and registries, which no rule reads, by verbatim.go.
//
// # What a run made
//
// The runner in sanitize.go owns it all, and a stage registers what it makes as it makes it. When the run ends, temp is let
// go whatever happened. The outputs and the report, in undo, are removed when the run fails, but not when it ends with
// findings, nor once keep is set, which is when the report is written: from there they stay. The identity map, in maps, is
// removed unless the run was clean or ended with findings. When a run fails after a marker came off, remark puts it back, and
// the output with it into staging.
package sanitize
