// SPDX-License-Identifier: BSD-3-Clause

package toolfile_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/sineferro/roost/format/toolfile"
	"github.com/sineferro/roost/testing/testkit"
	"github.com/sineferro/roost/yamlfile"
)

// each is n of item, each with its number where it has a %d.
func each(n int, item string) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = item
		if strings.Contains(item, "%d") {
			out[i] = fmt.Sprintf(item, i)
		}
	}
	return out
}

const (
	tlBad  = "is not a valid tool: "
	tlHead = "apiVersion: roost/v1\nkind: Tool\n"
	tlBld  = "build:\n  steps:\n    - [go, build, -o, \"{install}/probe\", .]\n  exe: probe\n"
	tlRun  = "run:\n  argv: [\"{auth}\", --url, \"{url}\", \"{args}\"]\n  auth: {basic: [--login-file, \"{login-file}\"]}\n"
	tlOK   = tlHead + tlBld + tlRun + "output: json\n"

	tlSum = "3f2a3f2a3f2a3f2a3f2a3f2a3f2a3f2a3f2a3f2a3f2a3f2a3f2a3f2a3f2a3f2a"
	tlPre = tlHead + "prebuilt:\n  path: /opt/site/bin/sometool\n  sha256: " + tlSum + "\n" +
		"run:\n  argv: [--host, \"{addr}\", --insecure, \"{auth}\", \"{args}\"]\n" +
		"  auth: {basic: [--credentials, \"{login-file}\"]}\noutput: text\n"

	tlFull = tlHead + `build:
  src: probe
  steps:
    - [go, build, -trimpath, -o, "{install}/probe", .]
    - [cp, "{src}/extra", "{install}/extra"]
  exe: probe
  timeout: 5m
run:
  argv: ["{auth}", -k, --url, "{url}", "{data}", "{args}"]
  auth:
    basic: [--login-file, "{login-file}", --auth, basic]
    session: [--login-file, "{login-file}", --auth, session]
    token: [--token-file, "{token-file}"]
  env: {LC_ALL: C, HERE: "{install}", WHERE: "{addr}"}
  timeout: 1m
output: json
`
)

// tlWith is body with the first old replaced by new; an old it lacks is a mistake in the row.
func tlWith(body, old, new string) string {
	if !strings.Contains(body, old) {
		panic("the row replaces " + old + ", which the tool lacks")
	}
	return strings.Replace(body, old, new, 1)
}

// tlRow is a tool and what reading it is refused with.
type tlRow struct{ name, body, why string }

func tlArgv(args string) string { return tlWith(tlOK, `["{auth}", --url, "{url}", "{args}"]`, args) }

func tlBuildPart(p string) string { return tlWith(tlOK, tlBld, "build:\n"+p) }

func tlStep(step string) string {
	return tlBuildPart("  steps:\n    - " + step + "\n  exe: probe\n")
}

var tlRefusals = []tlRow{
	{"both build and prebuilt", tlWith(tlOK, tlBld, tlBld+"prebuilt:\n  path: /bin/x\n  sha256: "+tlSum+"\n"),
		tlBad + "/prebuilt: a prebuilt beside a build"},
	{"a step that is null", tlWith(tlOK, "  steps:\n", "  steps:\n    - ~\n"),
		tlBad + "/build/steps/0: a null, which would read as left out"},
	{"neither build nor prebuilt", tlWith(tlOK, tlBld, ""), tlBad + "neither build nor prebuilt"},
	{"an output of neither word", tlWith(tlOK, "output: json", "output: HUNTER2"),
		tlBad + "/output: an output that is neither json nor text"},
	{"an output in capitals", tlWith(tlOK, "output: json", "output: JSON"),
		tlBad + "/output: an output that is neither json nor text"},
	{"no output", tlWith(tlOK, "output: json\n", ""), tlBad + "/output: an output that is neither json nor text"},
	{"a key tyto does not know", tlOK + "HUNTER2: x\n", "has an unknown field"},
	{"the key that once made a tool tyto itself", tlWith(tlOK, tlBld, "self: true\n"), "has an unknown field"},
	{"the run key that once kept a directory", tlWith(tlOK, "output:", "  dir: scenario\noutput:"), "has an unknown field"},
	{"a key of the build that tyto does not know", tlWith(tlOK, "  exe: probe", "  exe: probe\n  HUNTER2: x"),
		"has an unknown field"},
	{"a machine's kind", tlWith(tlOK, "kind: Tool", "kind: Machine"), "is of another kind"},
	{"another version", tlWith(tlOK, "roost/v1", "tyto/v2"), "has an unknown version"},
	{"a steps value of the wrong type", tlWith(tlOK, "    - [go, build, -o, \"{install}/probe\", .]\n", "    - HUNTER2\n"),
		"has a value of the wrong type"},
	{"an anchor", tlWith(tlOK, "output: json", "output: &a json"), "has an anchor"},
	{"a key twice", tlOK + "output: text\n", "has a key twice"},

	{"no build step", tlBuildPart("  steps: []\n  exe: probe\n"), tlBad + "/build/steps: not 1 to 16 build steps"},
	{"17 build steps", tlBuildPart("  steps:\n" + strings.Repeat("    - [true]\n", 17) + "  exe: probe\n"),
		tlBad + "/build/steps: not 1 to 16 build steps"},
	{"a build step of no arguments", tlStep("[]"), tlBad + "/build/steps/0: not 1 to 64 arguments"},
	{"a build step of 65 arguments", tlStep("[" + strings.Join(each(65, "a"), ", ") + "]"),
		tlBad + "/build/steps/0: not 1 to 64 arguments"},
	{"a build step argument of 1025 bytes", tlStep("[go, " + strings.Repeat("a", 1025) + "]"),
		tlBad + "/build/steps/0/1: a text over 1 KiB"},
	{"a build step of an empty command", tlStep("[\"\", x]"), tlBad + "/build/steps/0/0: a command of no name"},
	{"a build of no exe", tlBuildPart("  steps:\n    - [true]\n"),
		tlBad + "/build/exe: an exe that is not a clean relative path"},
	{"an exe that is absolute", tlWith(tlOK, "exe: probe", "exe: /bin/probe"),
		tlBad + "/build/exe: an exe that is not a clean relative path"},
	{"an exe that escapes", tlWith(tlOK, "exe: probe", "exe: ../probe"),
		tlBad + "/build/exe: an exe that is not a clean relative path"},
	{"an exe that is unclean", tlWith(tlOK, "exe: probe", "exe: a/../probe"),
		tlBad + "/build/exe: an exe that is not a clean relative path"},
	{"an exe of a dot segment", tlWith(tlOK, "exe: probe", "exe: ./probe"),
		tlBad + "/build/exe: an exe that is not a clean relative path"},
	{"an exe of a double slash", tlWith(tlOK, "exe: probe", "exe: a//probe"),
		tlBad + "/build/exe: an exe that is not a clean relative path"},
	{"an exe of a trailing slash", tlWith(tlOK, "exe: probe", "exe: probe/"),
		tlBad + "/build/exe: an exe that is not a clean relative path"},
	{"an exe that is a dot", tlWith(tlOK, "exe: probe", "exe: ."),
		tlBad + "/build/exe: an exe that is not a clean relative path"},
	{"an exe of a placeholder", tlWith(tlOK, "exe: probe", "exe: \"{install}/probe\""),
		tlBad + "/build/exe: a placeholder that has no value here"},
	{"an exe that is two dots", tlWith(tlOK, "exe: probe", "exe: .."),
		tlBad + "/build/exe: an exe that is not a clean relative path"},
	{"an exe over 1 KiB", tlWith(tlOK, "exe: probe", "exe: "+strings.Repeat("a", 1025)), tlBad + "/build/exe: a text over 1 KiB"},
	{"a src of a path", tlWith(tlOK, "build:\n", "build:\n  src: a/b\n"),
		tlBad + "/build/src: a src that is not the name of a directory"},
	{"a src that escapes", tlWith(tlOK, "build:\n", "build:\n  src: ..\n"),
		tlBad + "/build/src: a src that is not the name of a directory"},
	{"a src that is a dot", tlWith(tlOK, "build:\n", "build:\n  src: .\n"),
		tlBad + "/build/src: a src that is not the name of a directory"},
	{"a src that is absolute", tlWith(tlOK, "build:\n", "build:\n  src: /tmp\n"),
		tlBad + "/build/src: a src that is not the name of a directory"},
	{"a src with a space", tlWith(tlOK, "build:\n", "build:\n  src: \"a b\"\n"),
		tlBad + "/build/src: a src that is not the name of a directory"},
	{"a build timeout of nothing", tlWith(tlOK, "  exe: probe\n", "  exe: probe\n  timeout: 0s\n"),
		tlBad + "/build/timeout: a timeout that is not above 0s and at most 1h"},
	{"a build timeout below nothing", tlWith(tlOK, "  exe: probe\n", "  exe: probe\n  timeout: -1s\n"),
		tlBad + "/build/timeout: a timeout that is not above 0s and at most 1h"},
	{"a build timeout past an hour", tlWith(tlOK, "  exe: probe\n", "  exe: probe\n  timeout: 1h0m0.000000001s\n"),
		tlBad + "/build/timeout: a timeout that is not above 0s and at most 1h"},
	{"a build timeout that is no duration", tlWith(tlOK, "  exe: probe\n", "  exe: probe\n  timeout: HUNTER2\n"),
		"has a value of the wrong type"},

	{"a build timeout in octal", tlWith(tlOK, "  exe: probe\n", "  exe: probe\n  timeout: 010\n"),
		tlBad + "/build/timeout: " + yamlfile.ErrNumber.Error()},
	{"a prebuilt path that is relative", tlWith(tlPre, "/opt/site/bin/sometool", "bin/sometool"),
		tlBad + "/prebuilt/path: a prebuilt path that is not absolute and clean"},
	{"a prebuilt path that is unclean", tlWith(tlPre, "/opt/site/bin/sometool", "/opt/../bin/sometool"),
		tlBad + "/prebuilt/path: a prebuilt path that is not absolute and clean"},
	{"a prebuilt path of a trailing slash", tlWith(tlPre, "/opt/site/bin/sometool", "/opt/sometool/"),
		tlBad + "/prebuilt/path: a prebuilt path that is not absolute and clean"},
	{"a prebuilt path of the root", tlWith(tlPre, "/opt/site/bin/sometool", "/"),
		tlBad + "/prebuilt/path: a prebuilt path that is not absolute and clean"},
	{"a prebuilt path of nothing", tlWith(tlPre, "path: /opt/site/bin/sometool", "path: \"\""),
		tlBad + "/prebuilt/path: a prebuilt path that is not absolute and clean"},
	{"a prebuilt path with a brace", tlWith(tlPre, "/opt/site/bin/sometool", "/opt/{install}/x"),
		tlBad + "/prebuilt/path: a placeholder that has no value here"},
	{"a prebuilt path over 1 KiB", tlWith(tlPre, "/opt/site/bin/sometool", "/"+strings.Repeat("a", 1024)),
		tlBad + "/prebuilt/path: a text over 1 KiB"},
	{"a sha256 in capitals", tlWith(tlPre, "3f2a3f2a", "3F2A3F2A"),
		tlBad + "/prebuilt/sha256: a sha256 that is not 64 lower-case hex digits"},
	{"a sha256 of 63 digits", tlWith(tlPre, "3f2a3f2a3f2a3f2a3f2a3f2a3f2a3f2a3f2a3f2a3f2a3f2a3f2a3f2a3f2a3f2a\n",
		"3f2a3f2a3f2a3f2a3f2a3f2a3f2a3f2a3f2a3f2a3f2a3f2a3f2a3f2a3f2a3f2\n"),
		tlBad + "/prebuilt/sha256: a sha256 that is not 64 lower-case hex digits"},
	{"a sha256 of 65 digits", tlWith(tlPre, "3f2a\n", "3f2a0\n"),
		tlBad + "/prebuilt/sha256: a sha256 that is not 64 lower-case hex digits"},
	{"a sha256 that is not hex", tlWith(tlPre, "3f2a3f2a", "3f2a3f2g"),
		tlBad + "/prebuilt/sha256: a sha256 that is not 64 lower-case hex digits"},
	{"no sha256", tlWith(tlPre, "  sha256: 3f2a3f2a3f2a3f2a3f2a3f2a3f2a3f2a3f2a3f2a3f2a3f2a3f2a3f2a3f2a3f2a\n", ""),
		tlBad + "/prebuilt/sha256: a sha256 that is not 64 lower-case hex digits"},

	{"no run arguments", tlWith(tlOK, `  argv: ["{auth}", --url, "{url}", "{args}"]`, "  argv: []"),
		tlBad + "/run/argv: not 1 to 64 arguments"},
	{"65 run arguments", tlArgv("[\"{auth}\", \"{args}\", " + strings.Join(each(63, "a"), ", ") + "]"),
		tlBad + "/run/argv: not 1 to 64 arguments"},
	{"a run argument of 1025 bytes", tlArgv("[\"{auth}\", \"{args}\", " + strings.Repeat("a", 1025) + "]"),
		tlBad + "/run/argv/2: a text over 1 KiB"},
	{"an auth fragment of 17 arguments", tlWith(tlOK, "[--login-file, \"{login-file}\"]",
		"["+strings.Join(each(17, "a"), ", ")+"]"), tlBad + "/run/auth/basic: more than 16 arguments"},
	{"an auth fragment argument of 1025 bytes", tlWith(tlOK, "[--login-file, \"{login-file}\"]",
		"["+strings.Repeat("a", 1025)+"]"), tlBad + "/run/auth/basic/0: a text over 1 KiB"},
	{"an auth map of no entry", tlWith(tlOK, "  auth: {basic: [--login-file, \"{login-file}\"]}\n", "  auth: {}\n"),
		tlBad + "/run/auth: no authentication"},
	{"no auth map", tlWith(tlOK, "  auth: {basic: [--login-file, \"{login-file}\"]}\n", ""),
		tlBad + "/run/auth: no authentication"},
	{"an authentication of another word", tlWith(tlOK, "{basic: [", "{digest: ["),
		tlBad + "/run/auth/digest: an authentication that is none of basic, session and token"},
	{"an authentication in capitals", tlWith(tlOK, "{basic: [", "{Basic: ["),
		tlBad + "/run/auth/Basic: an authentication that is none of basic, session and token"},
	{"33 env entries", tlWith(tlOK, "  auth:", "  env: {"+strings.Join(each(33, "A%d: x"), ", ")+"}\n  auth:"),
		tlBad + "/run/env: more than 32 variables"},
	{"an env name in lower case", tlWith(tlOK, "  auth:", "  env: {lc_all: C}\n  auth:"),
		tlBad + "/run/env/lc_all: a variable's name that is not capitals, digits and underscores, 64 at most"},
	{"an env name that starts with a digit", tlWith(tlOK, "  auth:", "  env: {1A: C}\n  auth:"),
		tlBad + "/run/env/1A: a variable's name that is not capitals, digits and underscores, 64 at most"},
	{"an env name with a dash", tlWith(tlOK, "  auth:", "  env: {A-B: C}\n  auth:"),
		tlBad + "/run/env/A-B: a variable's name that is not capitals, digits and underscores, 64 at most"},
	{"an env name of 65 bytes", tlWith(tlOK, "  auth:", "  env: {"+strings.Repeat("A", 65)+": C}\n  auth:"),
		tlBad + "/run/env/AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA: a variable's name that is not " +
			"capitals, digits and underscores, 64 at most"},
	{"an env value of 1025 bytes", tlWith(tlOK, "  auth:", "  env: {A: "+strings.Repeat("x", 1025)+"}\n  auth:"),
		tlBad + "/run/env/A: a text over 1 KiB"},
	{"a run timeout of nothing", tlWith(tlOK, "output:", "  timeout: 0s\noutput:"),
		tlBad + "/run/timeout: a timeout that is not above 0s and at most 15m"},
	{"a run timeout below nothing", tlWith(tlOK, "output:", "  timeout: -1m\noutput:"),
		tlBad + "/run/timeout: a timeout that is not above 0s and at most 15m"},
	{"a run timeout past 15 minutes", tlWith(tlOK, "output:", "  timeout: 15m0.000000001s\noutput:"),
		tlBad + "/run/timeout: a timeout that is not above 0s and at most 15m"},

	{"a placeholder outside the set", tlArgv("[\"{auth}\", \"{args}\", \"{HUNTER2}\"]"),
		tlBad + "/run/argv/2: a placeholder that has no value here"},
	{"the fingerprint placeholder that once was", tlArgv("[\"{auth}\", \"{args}\", \"{fingerprint}\"]"),
		tlBad + "/run/argv/2: a placeholder that has no value here"},
	{"the key file placeholder that once was", tlArgv("[\"{auth}\", \"{args}\", \"{key-file}\"]"),
		tlBad + "/run/argv/2: a placeholder that has no value here"},
	{"a user placeholder", tlArgv("[\"{auth}\", \"{args}\", \"{user}\"]"),
		tlBad + "/run/argv/2: a placeholder that has no value here"},
	{"a password placeholder", tlArgv("[\"{auth}\", \"{args}\", \"{password}\"]"),
		tlBad + "/run/argv/2: a placeholder that has no value here"},
	{"a token placeholder", tlArgv("[\"{auth}\", \"{args}\", \"{token}\"]"),
		tlBad + "/run/argv/2: a placeholder that has no value here"},
	{"a placeholder with a space", tlArgv("[\"{auth}\", \"{args}\", \"{ addr}\"]"),
		tlBad + "/run/argv/2: a placeholder that has no value here"},
	{"a placeholder in capitals", tlArgv("[\"{auth}\", \"{args}\", \"{ADDR}\"]"),
		tlBad + "/run/argv/2: a placeholder that has no value here"},
	{"an opening brace alone", tlArgv("[\"{auth}\", \"{args}\", \"a{b\"]"),
		tlBad + "/run/argv/2: a brace that is no placeholder"},
	{"a closing brace alone", tlArgv("[\"{auth}\", \"{args}\", \"a}b\"]"), tlBad + "/run/argv/2: a brace that is no placeholder"},
	{"a doubled brace", tlArgv("[\"{auth}\", \"{args}\", \"{{addr}}\"]"), tlBad + "/run/argv/2: a brace that is no placeholder"},
	{"a login file in the argv", tlArgv("[\"{auth}\", \"{args}\", \"{login-file}\"]"),
		tlBad + "/run/argv/2: a placeholder that has no value here"},
	{"a token file in the argv", tlArgv("[\"{auth}\", \"{args}\", \"{token-file}\"]"),
		tlBad + "/run/argv/2: a placeholder that has no value here"},
	{"a src in the argv", tlArgv("[\"{auth}\", \"{args}\", \"{src}\"]"),
		tlBad + "/run/argv/2: a placeholder that has no value here"},
	{"an install in the argv of a prebuilt tool", tlWith(tlPre, "--insecure", "\"{install}\""),
		tlBad + "/run/argv/2: a placeholder that has no value here"},
	{"an install in the env of a prebuilt tool", tlWith(tlPre, "  auth:", "  env: {A: \"{install}\"}\n  auth:"),
		tlBad + "/run/env/A: a placeholder that has no value here"},
	{"an args in a build step", tlStep("[go, \"{args}\"]"), tlBad + "/build/steps/0/1: a placeholder that has no value here"},
	{"an addr in a build step", tlStep("[go, \"{addr}\"]"), tlBad + "/build/steps/0/1: a placeholder that has no value here"},
	{"a url in a build step", tlStep("[go, \"{url}\"]"), tlBad + "/build/steps/0/1: a placeholder that has no value here"},
	{"a login file in a build step", tlStep("[go, \"{login-file}\"]"),
		tlBad + "/build/steps/0/1: a placeholder that has no value here"},
	{"a data placeholder in the env", tlWith(tlOK, "  auth:", "  env: {A: \"{data}\"}\n  auth:"),
		tlBad + "/run/env/A: a placeholder that has no value here"},
	{"an args placeholder in the env", tlWith(tlOK, "  auth:", "  env: {A: \"{args}\"}\n  auth:"),
		tlBad + "/run/env/A: a placeholder that has no value here"},
	{"a login file in the env", tlWith(tlOK, "  auth:", "  env: {A: \"{login-file}\"}\n  auth:"),
		tlBad + "/run/env/A: a placeholder that has no value here"},
	{"an addr in an auth fragment", tlWith(tlOK, "\"{login-file}\"]", "\"{login-file}\", \"{addr}\"]"),
		tlBad + "/run/auth/basic/2: a placeholder that has no value here"},
	{"an install in an auth fragment", tlWith(tlOK, "\"{login-file}\"]", "\"{login-file}\", \"{install}\"]"),
		tlBad + "/run/auth/basic/2: a placeholder that has no value here"},
	{"an args in an auth fragment", tlWith(tlOK, "\"{login-file}\"]", "\"{login-file}\", \"{args}\"]"),
		tlBad + "/run/auth/basic/2: a placeholder that has no value here"},
	{"a token file in a basic fragment", tlWith(tlOK, "\"{login-file}\"]", "\"{token-file}\"]"),
		tlBad + "/run/auth/basic/1: a placeholder that has no value here"},
	{"a token file in a session fragment", tlWith(tlOK, "{basic: [--login-file, \"{login-file}\"]}",
		"{session: [\"{token-file}\"]}"), tlBad + "/run/auth/session/0: a placeholder that has no value here"},
	{"a login file in a token fragment", tlWith(tlOK, "{basic: [--login-file, \"{login-file}\"]}",
		"{token: [\"{login-file}\"]}"), tlBad + "/run/auth/token/0: a placeholder that has no value here"},
	{"a data placeholder in an auth fragment", tlWith(tlOK, "\"{login-file}\"]", "\"{data}\"]"),
		tlBad + "/run/auth/basic/1: a placeholder that has no value here"},

	{"no args placeholder", tlArgv("[\"{auth}\", --url, \"{url}\"]"), tlBad + "/run/argv: no argument {args}"},
	{"two args placeholders", tlArgv("[\"{auth}\", \"{args}\", \"{args}\"]"), tlBad + "/run/argv/2: a placeholder repeated"},
	{"an args placeholder in the middle of an argument", tlArgv("[\"{auth}\", \"{args}\", \"x{args}\"]"),
		tlBad + "/run/argv/2: a placeholder that must be a whole argument"},
	{"no auth placeholder", tlArgv("[\"{args}\"]"), tlBad + "/run/argv: no argument {auth}"},
	{"two auth placeholders", tlArgv("[\"{auth}\", \"{auth}\", \"{args}\"]"), tlBad + "/run/argv/1: a placeholder repeated"},
	{"an auth placeholder in the middle of an argument", tlArgv("[\"--x={auth}\", \"{args}\"]"),
		tlBad + "/run/argv/0: a placeholder that must be a whole argument"},
	{"two data placeholders", tlArgv("[\"{auth}\", \"{args}\", \"{data}\", \"{data}\"]"),
		tlBad + "/run/argv/3: a placeholder repeated"},
	{"a data placeholder in the middle of an argument", tlArgv("[\"{auth}\", \"{args}\", \"-d={data}\"]"),
		tlBad + "/run/argv/2: a placeholder that must be a whole argument"},

	{"a control byte in an argument", tlArgv("[\"{auth}\", \"{args}\", \"a\\x01b\"]"),
		tlBad + "/run/argv/2: a text holding a control byte"},
	{"a control byte in an exe", tlWith(tlOK, "exe: probe", "exe: \"a\\x01\""),
		tlBad + "/build/exe: a text holding a control byte"},
	{"a control byte in a prebuilt path", tlWith(tlPre, "/opt/site/bin/sometool", "\"/opt/a\\x01b\""),
		tlBad + "/prebuilt/path: a text holding a control byte"},
	{"a NUL byte in a build step", tlStep("[go, \"a\\0b\"]"), tlBad + "/build/steps/0/1: a text holding a control byte"},
	{"a newline in an env value", tlWith(tlOK, "  auth:", "  env: {A: \"a\\nb\"}\n  auth:"),
		tlBad + "/run/env/A: a text holding a control byte"},
	{"a delete byte in an auth fragment", tlWith(tlOK, "--login-file,", "\"a\\x7fb\","),
		tlBad + "/run/auth/basic/0: a text holding a control byte"},
}

var tlAccepted = []tlRow{
	{"a build tool", tlOK, ""},
	{"a tool of a source directory, a data placeholder, three authentications and an env", tlFull, ""},
	{"a prebuilt tool", tlPre, ""},
	{"a text tool", tlWith(tlOK, "output: json", "output: text"), ""},
	{"16 build steps", tlBuildPart("  steps:\n" + strings.Repeat("    - [true]\n", 16) + "  exe: probe\n"), ""},
	{"a build step of 64 arguments of 1024 bytes",
		tlStep("[go, " + strings.Join(each(63, strings.Repeat("a", 1024)), ", ") + "]"), ""},
	{"a build timeout of an hour", tlWith(tlOK, "  exe: probe\n", "  exe: probe\n  timeout: 1h\n"), ""},
	{"a run timeout of 15 minutes", tlWith(tlOK, "output:", "  timeout: 15m\noutput:"), ""},
	{"a timeout of a nanosecond", tlWith(tlOK, "output:", "  timeout: 1ns\noutput:"), ""},
	{"a build timeout left empty in a flow mapping, which is none",
		tlHead + "build: {steps: [[true]], exe: probe, timeout: }\n" + tlRun + "output: json\n", ""},
	{"64 run arguments", tlArgv("[\"{auth}\", \"{args}\", " + strings.Join(each(62, "a"), ", ") + "]"), ""},
	{"a run argument of 1024 bytes", tlArgv("[\"{auth}\", \"{args}\", " + strings.Repeat("a", 1024) + "]"), ""},
	{"an auth fragment of 16 arguments",
		tlWith(tlOK, "[--login-file, \"{login-file}\"]", "["+strings.Join(each(16, "a"), ", ")+"]"), ""},
	{"an auth fragment of no argument", tlWith(tlOK, "[--login-file, \"{login-file}\"]", "[]"), ""},
	{"32 env entries", tlWith(tlOK, "  auth:", "  env: {"+strings.Join(each(32, "A%d: x"), ", ")+"}\n  auth:"), ""},
	{"an env name of 64 bytes", tlWith(tlOK, "  auth:", "  env: {_"+strings.Repeat("A", 63)+": C}\n  auth:"), ""},
	{"an env value of 1024 bytes", tlWith(tlOK, "  auth:", "  env: {A: "+strings.Repeat("x", 1024)+"}\n  auth:"), ""},
	{"an env value of nothing", tlWith(tlOK, "  auth:", "  env: {A: \"\"}\n  auth:"), ""},
	{"an install in the argv of a build tool", tlArgv("[\"{auth}\", \"{install}/data\", \"{args}\"]"), ""},
	{"an addr and a url inside an argument", tlArgv("[\"{auth}\", \"--host={addr}\", \"--url={url}/x\", \"{args}\"]"), ""},
	{"a login file inside an argument", tlWith(tlOK, "[--login-file, \"{login-file}\"]", "[\"--login-file={login-file}\"]"), ""},
	{"an exe in a directory", tlWith(tlOK, "exe: probe", "exe: bin/probe"), ""},
	{"an exe of 1024 bytes", tlWith(tlOK, "exe: probe", "exe: "+strings.Repeat("a", 1024)), ""},
	{"a prebuilt path of 1024 bytes", tlWith(tlPre, "/opt/site/bin/sometool", "/"+strings.Repeat("a", 1023)), ""},
	{"a src of an id", tlWith(tlOK, "build:\n", "build:\n  src: other-1.x\n"), ""},
	{"a build step of a path first", tlStep("[./configure, --prefix, \"{install}\"]"), ""},
	{"an empty argument", tlArgv("[\"{auth}\", \"\", \"{args}\"]"), ""},
	{"a text with a non-ASCII byte", tlArgv("[\"{auth}\", \"\u00e9\", \"{args}\"]"), ""},
}

func TestToolRefusals(t *testing.T) {
	hit := map[string]bool{}
	for _, c := range tlRefusals {
		t.Run(c.name, func(t *testing.T) {
			tool, err := toolfile.Read([]byte(c.body))
			if err == nil || !testkit.Says(err.Error(), c.why) {
				t.Errorf("Read = %v, %v; want %q", tool != nil, err, c.why)
			}
			if err != nil && strings.Contains(testkit.Unplaced(err.Error()), "HUNTER2") {
				t.Errorf("the error quotes what it read: %v", err)
			}
			hit[testkit.Unplaced(c.why)] = true
		})
	}
	// Every cause the checks give is one a row above meets.
	for _, cause := range testkit.Causes(t, "valid.go") {
		if !hit[tlBad+cause] {
			t.Errorf("no row refuses a tool with %q", cause)
		}
	}
}

func TestToolAccepts(t *testing.T) {
	for _, c := range tlAccepted {
		t.Run(c.name, func(t *testing.T) {
			if _, err := toolfile.Read([]byte(c.body)); err != nil {
				t.Errorf("Read = %v", err)
			}
		})
	}
}

func TestToolReads(t *testing.T) {
	tool, err := toolfile.Read([]byte(tlFull))
	if err != nil {
		t.Fatal(err)
	}
	b := tool.Build
	if tool.Prebuilt != nil || b == nil || b.Src != "probe" || b.Exe != "probe" || len(b.Steps) != 2 ||
		!slices.Equal(b.Steps[0], []string{"go", "build", "-trimpath", "-o", "{install}/probe", "."}) ||
		b.Limit() != 5*time.Minute {
		t.Errorf("the build read as %+v", b)
	}
	r := tool.Run
	if !slices.Equal(r.Argv, []string{"{auth}", "-k", "--url", "{url}", "{data}", "{args}"}) || tool.Output != "json" ||
		!slices.Equal(r.Auth["token"], []string{"--token-file", "{token-file}"}) || len(r.Auth) != 3 ||
		r.Env["LC_ALL"] != "C" || r.Limit() != time.Minute {
		t.Errorf("the run read as %+v", r)
	}
	p, err := toolfile.Read([]byte(tlPre))
	if err != nil {
		t.Fatal(err)
	}
	if p.Build != nil || p.Prebuilt == nil || p.Prebuilt.Path != "/opt/site/bin/sometool" || p.Output != "text" ||
		!strings.HasPrefix(p.Prebuilt.SHA256, "3f2a") {
		t.Errorf("a prebuilt tool read as %+v %+v", p.Prebuilt, p.Output)
	}
	if got := p.Run.Limit(); got != 2*time.Minute {
		t.Errorf("a run with no timeout is bound to %v, want 2m", got)
	}
	d, err := toolfile.Read([]byte(tlOK))
	if err != nil {
		t.Fatal(err)
	}
	if got := d.Build.Limit(); got != 15*time.Minute {
		t.Errorf("a build with no timeout is bound to %v, want 15m", got)
	}
}

func TestToolBounds(t *testing.T) {
	at := func(t *testing.T, at, past, said string) {
		t.Helper()
		if _, err := toolfile.Read([]byte(at)); err != nil {
			t.Errorf("at the bound: %v", err)
		}
		if _, err := toolfile.Read([]byte(past)); !testkit.Says(fmt.Sprint(err), said) {
			t.Errorf("one past: %v, want %q", err, said)
		}
	}
	t.Run("a file of 64 KiB reads; one a byte longer is refused", func(t *testing.T) {
		at(t, testkit.Pad(tlOK, 64<<10), testkit.Pad(tlOK, 64<<10+1), "is over the byte limit")
	})
	t.Run("a build timeout of an hour reads, a nanosecond more is refused", func(t *testing.T) {
		in := func(d string) string { return tlWith(tlOK, "  exe: probe\n", "  exe: probe\n  timeout: "+d+"\n") }
		at(t, in("1h"), in("1h0m0.000000001s"),
			tlBad+"/build/timeout: a timeout that is not above 0s and at most 1h")
	})
	t.Run("a run timeout of 15 minutes reads, a nanosecond more is refused", func(t *testing.T) {
		in := func(d string) string { return tlWith(tlOK, "output:", "  timeout: "+d+"\noutput:") }
		at(t, in("15m"), in("15m0.000000001s"),
			tlBad+"/run/timeout: a timeout that is not above 0s and at most 15m")
	})
	t.Run("a file of many nodes is refused, not read", func(t *testing.T) {
		wide := tlWith(tlOK, "output:", "  env: {"+strings.Join(each(5000, "A%d: x"), ", ")+"}\noutput:")
		if _, err := toolfile.Read([]byte(wide)); err == nil {
			t.Error("a mapping of 5000 entries read")
		}
	})
}
