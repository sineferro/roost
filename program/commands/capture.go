// SPDX-License-Identifier: BSD-3-Clause

package commands

import (
	"context"
	"fmt"
	"strings"

	"github.com/sineferro/roost/program/cli"
	"github.com/sineferro/roost/program/config"
	"github.com/sineferro/roost/program/exit"
)

var verifyExits = []exit.Row{
	{Kind: exit.OK, Words: "clean"},
	{Kind: exit.Findings, Words: "residual findings, each named on standard error"},
	{Kind: exit.Usage, Words: "usage error: a bad flag, input or path, or a filesystem the operator must fix"},
	{Kind: exit.Internal, Words: "internal error"},
}

var sanitizeExits = []exit.Row{
	{Kind: exit.OK, Words: "clean; the marker was removed"},
	{Kind: exit.Findings, Words: "residual findings: the output stays marked, see the report"},
	{Kind: exit.Usage,
		Words: "usage error: a bad flag, key, input or path, or a filesystem the operator must fix; or stopped"},
	{Kind: exit.Internal, Words: "internal error"},
}

var fillExits = []exit.Row{
	{Kind: exit.OK, Words: "the output is written, or the variables"},
	{Kind: exit.Usage, Words: "usage error: a bad flag, value, map or path, or a filesystem the operator must fix"},
	{Kind: exit.Internal, Words: "internal error"},
}

var tagExits = []exit.Row{
	{Kind: exit.OK, Words: "the tags are recorded"},
	{Kind: exit.Usage, Words: "usage error: a bad flag, a capture that is not complete, or a path the operator must fix"},
	{Kind: exit.Internal, Words: "internal error"},
}

const captureLong = `Record a BMC's Redfish service into a capture directory and sanitize it.

The raw capture is written marked UNSANITIZED under the roost's captures/raw/, git-ignored, and kept, so a roost,
from --roost or {env}ROOST, is required unless both --raw and --out are given. Once the capture is complete it is
sanitized, with the key --key names or one of its own, even when the logout failed (exit 12): with --out the
sanitized capture is written there; otherwise it is staged beside the raw one as <name>.sanitized and a clean one is
moved with its report to the roost's captures/sanitized/<name>/, while one with findings stays staged, marked. --raw
writes the raw capture alone, at --out when given, else in the roost, and needs no key. A run that stops before it is
complete is not sanitized; one whose stop allows a resume is sanitized once a resume completes it.

A flag can also be set under its name in the --config YAML file, and a flag beats the file. These
settings are keys of the file alone, with no flag: %s. These limits are fixed and no setting:
%s. The environment sets {env}ROOST and {env}KEY, as --roost and --key do, and the
credentials alone. Durations are Go durations (250ms, 5m), counts decimal integers, and a boolean
given in the file is one of 1, t, T, TRUE, true, True, 0, f, F, FALSE, false or False.

The credentials come from {env}USER and {env}PASSWORD. One unset is asked for when standard input and
standard error are both terminals, and is a usage error otherwise.

A {env} variable that no command of {program} reads is refused, naming it, so that a misspelt one is not
dropped without a word; those that begin {env}TEST_ belong to the tests and are not.`

const captureSanitizeLong = `Make a capture directory, a directory of IPMI dumps or one of in-band output safe to share.

In-band output is what tools print as root on a server's own operating system: lspci, lspci -vvv, lshw -json,
dmidecode, and find /sys/devices. A directory of one machine's holds a file for each, named lspci, lspci-vvv, lshw.json,
dmidecode and sys-devices, or --tools says which file is whose. The output has the tools' names. What no reader knows is
redacted, and the report's unread member says how much of what shape. The kept member of a clean run's lists the texts that
came through, for a person to read. Sanitize the machines of a fleet with one --key; two of them may by chance get one MAC
address, IP address or serial number, so equal ones in two outputs prove nothing.

The output is written marked, scanned where it is written, and loses its marker only when the run finds nothing.
With --out it is written there. Without it a roost is needed, from --roost or {env}ROOST: the output is staged as
<input name>.sanitized under the roost's captures/raw/, and a clean one is moved with its report to the roost's
captures/sanitized/<input name>/, while one with findings stays staged, marked, and the run says where. --roost is
ignored when --out is given. A --metrics-out output is marked by the file beside it named for it with .UNSANITIZED
added, which comes off with the output's marker. Inside a git work tree --out, --report, --trace-out and
--metrics-out must be paths git ignores, or the run is refused.

SIGINT (Ctrl-C), SIGTERM or SIGHUP stops a run before its output is whole, exit 2, and the run takes back all that it wrote;
a second signal ends it at once, and what it wrote stays: remove it.

A flag can also be set under its name in the --config YAML file, and a flag beats the file; {env}KEY and {env}ROOST
name the key file and the roost as --key and --roost do. These settings are keys of the file alone, with no flag: %s.`

const captureTagLong = `Record the named states, the unit and the family a capture shows, after it was taken, as {program} capture
--state, --unit and --family do when it is taken. At least one of --state, --unit and --family is required.

The states replace any the capture records, the unit any unit and the family any family; a flag not given leaves what the
capture holds. The unit is an opaque label: it follows the same rules as a unit a roost's controller set lists. The family
is the one the tools read the capture as: one that records none, or the wrong one, is given it this way before they do.
With no roost to look in, tag holds the family to the form of a family's name alone: a tool that reads the capture
refuses one that is neither in its roost nor built in. Only capture.json changes. A
sanitized capture is tagged in place: capture verify reads the report beside it for its rules alone, so a late tag
changes nothing it holds the capture to, and it scans the states, the unit and the family as it scans every member. A
roost that lists the capture holds its tags to what it records.`

const captureVerifyLong = `Run the residual scan alone over a sanitized capture directory, directory of IPMI dumps or one of
in-band output, as capture sanitize scans what it writes. Nothing is written. A directory of in-band output that holds any
other file is refused, and one that still holds its UNSANITIZED marker exits 1, as the run that wrote it had findings.

With the report beside the output, <output name>.sanitize-report.json, the rule files it lists are applied, and --rules,
if given, must name the same files in the same order. The run exits 2, naming the first file that differs, when a name
or a file's digest is not the one the report lists. Without the report it says so, holds no file to a digest,
and says that it cannot vouch for the output and what it checked: the exit code is the scan's alone. A MAC address in the form of
a pseudonym is a finding when the report does not list it among those the run wrote; with no list verify says that it cannot
tell, but one in a schema or a registry, which no rule reads, is a finding then too. {env}ROOST names the roost whose sanitizer
directory holds them, as --roost does.`

const captureFillLong = `Write a sanitized capture again with values of your own for its MAC addresses, serial numbers, names and
addresses, so that it reads as the capture of a machine that you make up. The map that capture sanitize writes beside its
output, <output name>.sanitize-map.jsonl, says what each one is, by a name such as gpu1.serial, and where it stands. The new
value stands at all of those places, in the notation and the base64 that each has, in paths and links too, and what follows from
it is mended: lengths, hashes, certificates, an IPv6 address that is made from a MAC address.

Begin with --print-variables, which writes a YAML file of every variable and what it is now, and change that:

  {program} capture fill --in DIR --print-variables > values.yaml
  {program} capture fill --in DIR --values values.yaml --out NEW

What the file leaves out stays as it is, or with --key is drawn anew. A value that its variable does not take, a name that the
map does not have, two variables that would become the same, and a map of another capture are refused, and nothing is written.
The new capture has a map and a report of its own beside it, so it can be verified, and filled again.

Do not give the values of a real machine to a capture that you share: they are then in it, and in its map.`

func captureTool() cli.Tool {
	return cli.Tool{
		Use: "capture", Short: "Record a BMC's Redfish service and sanitize the capture",
		Long: fmt.Sprintf(captureLong, strings.Join(config.Names(captureFlags, config.Config), ", "),
			strings.Join(config.Names(captureFlags, config.Default), ", ")),
		Exits: captureExits, Flags: captureFlags,
		Run: func(ctx context.Context, env config.Env, set map[string]string, _ []string) error {
			return runCapture(ctx, env, set)
		},
		Sub: []cli.Tool{{
			Use: "sanitize", Short: "Make a capture directory safe to share",
			Long:  fmt.Sprintf(captureSanitizeLong, strings.Join(config.Names(captureSanitizeFlags, config.Config), ", ")),
			Exits: sanitizeExits, Flags: captureSanitizeFlags,
			Run: func(ctx context.Context, env config.Env, set map[string]string, _ []string) error {
				return stoppable(ctx, func(ctx context.Context) error { return captureSanitize(ctx, env, set) })
			},
		}, {
			Use: "fill", Short: "Write a sanitized capture again with values of your own",
			Long: captureFillLong, Exits: fillExits, Flags: captureFillFlags,
			Run: func(ctx context.Context, env config.Env, set map[string]string, _ []string) error {
				return stoppable(ctx, func(ctx context.Context) error { return captureFill(ctx, env, set) })
			},
		}, {
			Use: "tag", Short: "Record the named states, the unit and the family a complete capture directory shows",
			Long: captureTagLong, Exits: tagExits, Flags: tagFlags,
			Run: func(_ context.Context, _ config.Env, set map[string]string, _ []string) error {
				return tagCapture(set)
			},
		}, {
			Use:   "verify",
			Short: "Run the residual scan alone over a sanitized capture directory, IPMI dumps or in-band output",
			Long:  captureVerifyLong, Exits: verifyExits, Flags: captureVerifyFlags,
			Run: func(ctx context.Context, env config.Env, set map[string]string, _ []string) error {
				return captureVerify(ctx, env, set)
			},
		}}}
}
