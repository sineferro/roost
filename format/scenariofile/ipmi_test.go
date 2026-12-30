// SPDX-License-Identifier: BSD-3-Clause

package scenariofile_test

import (
	"bytes"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/sineferro/libhootl/net/rmcp"
	"github.com/sineferro/roost/format/scenariofile"
	"github.com/sineferro/roost/testing/testkit"
	"github.com/sineferro/roost/yamlfile"
)

// scIPMI is a scenario that needs IPMI whose steps are a read that saves tag and the ipmi steps given, each the members
// within its braces.
func scIPMI(steps ...string) string {
	out := scHead + "needs: [ipmi]\nroles: [m]\nwith: {h: \"41\", long: 1, l: [a], yes: true, none: null, odd: \"4\"}\nsteps:\n" +
		"  - {request: {login: admin, method: GET, path: /redfish/v1, save: [{name: tag, at: /Id}]}}\n"
	for _, s := range steps {
		out += "  - ipmi: {" + s + "}\n"
	}
	return out
}

// scIPMIExpect is scIPMI of one command with the expect given.
func scIPMIExpect(e string) string { return scIPMI("login: admin, netFn: 6, command: 1, expect: " + e) }

const (
	scGetID = "netFn: 0x06, command: 0x01"
)

// numberAt is the refusal of a number of the first step's command at key, as every number of a roost is held.
func numberAt(key string) string {
	return bad + "/steps/1/ipmi/" + key + ": " + yamlfile.ErrNumber.Error()
}

// scIPMIRefusals are the steps over IPMI that a check refuses, each by its step.
var scIPMIRefusals = []scRow{
	{"a command with no need of IPMI", strings.Replace(scIPMI("login: admin, "+scGetID), "[ipmi]", "[sensors]", 1),
		bad + "/steps/1/ipmi: an ipmi command in a scenario that does not need ipmi"},
	{"a command of no login", scIPMI(scGetID),
		bad + "/steps/1/ipmi/login: a login that is neither admin nor a user and a password"},
	{"a login that is another word", scIPMI("login: HUNTER2, " + scGetID),
		bad + "/steps/1/ipmi/login: a login that is neither admin nor a user and a password"},
	{"a login with a member more", scIPMI("login: {user: a, password: b, HUNTER2: c}, " + scGetID),
		bad + "/steps/1/ipmi/login: a login that is neither admin nor a user and a password"},
	{"a login of no password", scIPMI("login: {user: HUNTER2, password: \"\"}, " + scGetID),
		bad + "/steps/1/ipmi/login: a login that is neither admin nor a user and a password"},
	{"a user of 17 bytes", scIPMI("login: {user: " + strings.Repeat("u", 17) + ", password: b}, " + scGetID),
		bad + "/steps/1/ipmi/login/user: a user over 16 bytes"},
	{"a password of 21 bytes", scIPMI("login: {user: a, password: " + strings.Repeat("p", 21) + "}, " + scGetID),
		bad + "/steps/1/ipmi/login/password: a password over 20 bytes"},
	{"a user of an unknown parameter", scIPMI("login: {user: \"{HUNTER2}\", password: b}, " + scGetID),
		bad + "/steps/1/ipmi/login/user: a placeholder that is no parameter and no role of the scenario"},
	{"a level there is not", scIPMI("login: admin, level: oem, " + scGetID),
		bad + "/steps/1/ipmi/level: a level that is none of callback, user, operator and administrator"},
	{"a suite that IPMI leaves to a vendor", scIPMI("login: admin, suite: 0x80, " + scGetID),
		bad + "/steps/1/ipmi/suite: a cipher suite that IPMI does not define"},
	{"a suite past a byte", scIPMI("login: admin, suite: 273, " + scGetID),
		bad + "/steps/1/ipmi/suite: a cipher suite that IPMI does not define"},
	{"no netFn", scIPMI("login: admin, command: 1"),
		bad + "/steps/1/ipmi/netFn: a netFn that no request has: it is even, and 0x00 to 0x3e"},
	{"the netFn of an answer", scIPMI("login: admin, netFn: 0x07, command: 1"),
		bad + "/steps/1/ipmi/netFn: a netFn that no request has: it is even, and 0x00 to 0x3e"},
	{"a netFn past six bits", scIPMI("login: admin, netFn: 0x40, command: 1"),
		bad + "/steps/1/ipmi/netFn: a netFn that no request has: it is even, and 0x00 to 0x3e"},
	{"a netFn past a byte", scIPMI("login: admin, netFn: 0x106, command: 1"),
		bad + "/steps/1/ipmi/netFn: a netFn that no request has: it is even, and 0x00 to 0x3e"},
	{"no command", scIPMI("login: admin, netFn: 6"), bad + "/steps/1/ipmi/command: a command outside 0x00 to 0xff"},
	{"a command past a byte", scIPMI("login: admin, netFn: 6, command: 0x100"),
		bad + "/steps/1/ipmi/command: a command outside 0x00 to 0xff"},
	{"a command below none", scIPMI("login: admin, netFn: 6, command: -1"), numberAt("command")},
	{"data of 513 bytes", scIPMI("login: admin, " + scGetID + ", data: \"" + strings.Repeat("00", 513) + "\""),
		bad + "/steps/1/ipmi/data: data over 512 bytes"},
	{"data of half a byte", scIPMI("login: admin, " + scGetID + ", data: \"abc\""),
		bad + "/steps/1/ipmi/data: bytes that are not a text of hexadecimal digits, two for each"},
	{"data of other text", scIPMI("login: admin, " + scGetID + ", data: HUNTER2x"),
		bad + "/steps/1/ipmi/data: bytes that are not a text of hexadecimal digits, two for each"},
	{"data that is a number", scIPMI("login: admin, " + scGetID + ", data: 10"),
		bad + "/steps/1/ipmi/data: bytes that are not a text of hexadecimal digits, two for each"},
	{"data that is a list", scIPMI("login: admin, " + scGetID + ", data: [1, 2]"),
		bad + "/steps/1/ipmi/data: bytes that are not a text of hexadecimal digits, two for each"},
	{"data of no bytes", scIPMI("login: admin, " + scGetID + ", data: \"\""),
		bad + "/steps/1/ipmi/data: bytes that are not a text of hexadecimal digits, two for each"},
	{"data of an unknown parameter", scIPMI("login: admin, " + scGetID + ", data: \"{HUNTER2}\""),
		bad + "/steps/1/ipmi/data: a placeholder that is no parameter and no role of the scenario"},
	{"data of a parameter that is a number", scIPMI("login: admin, " + scGetID + ", data: \"{long}\""),
		bad + "/steps/1/ipmi/data: a placeholder in bytes whose value is not a text of hexadecimal digits, two for each"},
	{"data of a parameter that is a truth value", scIPMI("login: admin, " + scGetID + ", data: \"00{yes}\""),
		bad + "/steps/1/ipmi/data: a placeholder in bytes whose value is not a text of hexadecimal digits, two for each"},
	{"data of a parameter that is null", scIPMI("login: admin, " + scGetID + ", data: \"{none}\""),
		bad + "/steps/1/ipmi/data: a placeholder in bytes whose value is not a text of hexadecimal digits, two for each"},
	{"data of a parameter that is no whole bytes", scIPMI("login: admin, " + scGetID + ", data: \"{odd}{odd}\""),
		bad + "/steps/1/ipmi/data: a placeholder in bytes whose value is not a text of hexadecimal digits, two for each"},
	{"data of a role", scIPMI("login: admin, " + scGetID + ", data: \"{m}\""),
		bad + "/steps/1/ipmi/data: a placeholder in bytes whose value is not a text of hexadecimal digits, two for each"},
	{"data of a list", scIPMI("login: admin, " + scGetID + ", data: \"{l}\""),
		bad + "/steps/1/ipmi/data: a list parameter where a text goes"},
	{"data of a parameter that one machine has as a number", strings.Replace(scIPMI("login: admin, "+scGetID+", data: \"{h}\""),
		"steps:", "machines: {m1: {with: {h: 41}}}\nsteps:", 1),
		bad + "/steps/1/ipmi/data: a placeholder in bytes whose value is not a text of hexadecimal digits, two for each"},
	{"a byte of a parameter that is a number", scIPMIExpect("{at: {0: \"{long}\"}}"),
		bad + "/steps/1/ipmi/expect/at/0: a placeholder in bytes whose value is not a text of hexadecimal digits, two for each"},
	{"a suite in octal", scIPMI("login: admin, suite: 021, " + scGetID), numberAt("suite")},
	{"a netFn in octal", scIPMI("login: admin, netFn: 0o6, command: 1"), numberAt("netFn")},
	{"a command with a leading zero", scIPMI("login: admin, netFn: 6, command: 010"), numberAt("command")},
	{"a command with a leading zero that no octal has", scIPMI("login: admin, netFn: 6, command: 08"), numberAt("command")},
	{"a command in binary", scIPMI("login: admin, netFn: 6, command: 0b10"), numberAt("command")},
	{"a command with an underscore", scIPMI("login: admin, netFn: 6, command: 1_0"), numberAt("command")},
	{"a command with a sign", scIPMI("login: admin, netFn: 6, command: +6"), numberAt("command")},
	{"a command after 0X", scIPMI("login: admin, netFn: 6, command: 0X10"), numberAt("command")},
	{"a command that is no whole number", scIPMI("login: admin, netFn: 6, command: 1.0"), numberAt("command")},
	{"a command past what an int holds", scIPMI("login: admin, netFn: 6, command: 99999999999999999999"),
		bad + "/steps/1/ipmi/command: a command outside 0x00 to 0xff"},
	{"a command that is a text", scIPMI("login: admin, netFn: 6, command: \"6\""), "has a value of the wrong type"},
	{"a code with a leading zero", scIPMIExpect("{code: 00}"), numberAt("expect/code")},
	{"a length with a leading zero", scIPMIExpect("{length: 010}"), numberAt("expect/length")},
	{"a save of a length with a leading zero", scIPMI("login: admin, " + scGetID + ", save: [{name: a, at: 0, length: 01}]"),
		numberAt("save/0/length")},
	{"a save at the end of the length expected", scIPMI("login: admin, " + scGetID +
		", expect: {length: 2}, save: [{name: a, at: 2}]"),
		bad + "/steps/1/ipmi/save/0: a save of bytes past the end of the answer"},
	{"a save past the end of the length expected", scIPMI("login: admin, " + scGetID +
		", expect: {length: 2}, save: [{name: a, at: 1, length: 2}]"),
		bad + "/steps/1/ipmi/save/0: a save of bytes past the end of the answer"},
	{"an expect of no checks", scIPMIExpect("{}"), bad + "/steps/1/ipmi/expect: an expect of no checks"},
	{"an expect of 65 tests", scIPMIExpect("{at: {" + scOffsets(65) + "}}"),
		bad + "/steps/1/ipmi/expect: an expect of more than 64 checks"},
	{"a code past a byte", scIPMIExpect("{code: 256}"),
		bad + "/steps/1/ipmi/expect/code: a completion code outside 0x00 to 0xff"},
	{"a length past the most", scIPMIExpect("{length: 513}"), bad + "/steps/1/ipmi/expect/length: a length outside 0 to 512"},
	{"an outcome", scIPMIExpect("{outcome: ok}"), bad + "/steps/1/ipmi/expect/outcome: a check that this answer has nothing for"},
	{"a status", scIPMIExpect("{status: 200}"), bad + "/steps/1/ipmi/expect/status: a check that this answer has nothing for"},
	{"an exit", scIPMIExpect("{exit: 0}"), bad + "/steps/1/ipmi/expect/exit: a check that this answer has nothing for"},
	{"headers", scIPMIExpect("{headers: {ETag: a}}"),
		bad + "/steps/1/ipmi/expect/headers: a check that this answer has nothing for"},
	{"a capture check", scIPMIExpect("{captured: {json: true}}"),
		bad + "/steps/1/ipmi/expect/captured: a check that this answer has nothing for"},
	{"an excluded text", scIPMIExpect("{excludes: [a]}"),
		bad + "/steps/1/ipmi/expect/excludes: a check that this answer has nothing for"},
	{"a contained text", scIPMIExpect("{contains: [a]}"),
		bad + "/steps/1/ipmi/expect/contains: a check that this answer has nothing for"},
	{"a golden", scIPMIExpect("{golden: g}"), bad + "/steps/1/ipmi/expect/golden: a check that this answer has nothing for"},
	{"an offset that is a pointer", scIPMIExpect("{at: {/HUNTER2: \"00\"}}"),
		bad + "/steps/1/ipmi/expect/at/~1HUNTER2: an offset that is no whole number from 0 to 511"},
	{"an offset not written as decimal writes it", scIPMIExpect("{at: {\"01\": \"00\"}}"),
		bad + "/steps/1/ipmi/expect/at/01: an offset that is no whole number from 0 to 511"},
	{"an offset below none", scIPMIExpect("{at: {-1: \"00\"}}"),
		bad + "/steps/1/ipmi/expect/at/-1: an offset that is no whole number from 0 to 511"},
	{"an offset past the most", scIPMIExpect("{at: {512: \"00\"}}"),
		bad + "/steps/1/ipmi/expect/at/512: an offset that is no whole number from 0 to 511"},
	{"bytes that end past the most", scIPMIExpect("{at: {511: \"0000\"}}"),
		bad + "/steps/1/ipmi/expect/at/511: a test of bytes past the end of the answer"},
	{"an offset past the length expected", scIPMIExpect("{length: 2, at: {2: \"00\"}}"),
		bad + "/steps/1/ipmi/expect/at/2: a test of bytes past the end of the answer"},
	{"a saved value past the length expected", scIPMIExpect("{length: 2, at: {2: {same: tag}}}"),
		bad + "/steps/1/ipmi/expect/at/2: a test of bytes past the end of the answer"},
	{"one of some values past the length expected", scIPMIExpect("{length: 2, at: {1: {oneOf: [\"00\", \"0000\"]}}}"),
		bad + "/steps/1/ipmi/expect/at/1: a test of bytes past the end of the answer"},
	{"a byte that is a number", scIPMIExpect("{at: {0: 10}}"),
		bad + "/steps/1/ipmi/expect/at/0: bytes that are not a text of hexadecimal digits, two for each"},
	{"a byte that is null", scIPMIExpect("{at: {0: null}}"), bad + "/steps/1/ipmi/expect/at/0: a test that bytes do not have"},
	{"a byte that is a row of the status", scIPMIExpect("{at: {0: {source: HUNTER2}}}"),
		bad + "/steps/1/ipmi/expect/at/0: bytes that are not a text of hexadecimal digits, two for each"},
	{"a list test", scIPMIExpect("{at: {0: {has: \"00\"}}}"), bad + "/steps/1/ipmi/expect/at/0: a test that bytes do not have"},
	{"a oneOf of none", scIPMIExpect("{at: {0: {oneOf: []}}}"), bad + "/steps/1/ipmi/expect/at/0/oneOf: no values"},
	{"a oneOf with a value that is no bytes", scIPMIExpect("{at: {0: {oneOf: [\"00\", HUNTER2]}}}"),
		bad + "/steps/1/ipmi/expect/at/0/oneOf/1: bytes that are not a text of hexadecimal digits, two for each"},
	{"a same of nothing saved", scIPMIExpect("{at: {0: {same: HUNTER2}}}"),
		bad + "/steps/1/ipmi/expect/at/0/same: a name saved by no earlier step"},
	{"a mask that is no bytes", scIPMIExpect("{at: {0: {mask: HUNTER2, equal: \"00\"}}}"),
		bad + "/steps/1/ipmi/expect/at/0/mask: bytes that are not a text of hexadecimal digits, two for each"},
	{"a mask that is a number", scIPMIExpect("{at: {0: {mask: 10, equal: \"00\"}}}"),
		bad + "/steps/1/ipmi/expect/at/0/mask: bytes that are not a text of hexadecimal digits, two for each"},
	{"a mask longer than its bytes", scIPMIExpect("{at: {0: {mask: \"0101\", equal: \"00\"}}}"),
		bad + "/steps/1/ipmi/expect/at/0: bytes of another length than their mask"},
	{"a mask shorter than its bytes, some a parameter's", scIPMIExpect("{at: {0: {mask: \"01\", not: \"0000{h}\"}}}"),
		bad + "/steps/1/ipmi/expect/at/0/not: bytes of another length than their mask"},
	{"a mask of one value of some", scIPMIExpect("{at: {0: {oneOf: [\"00\", \"0000\"], mask: \"01\"}}}"),
		bad + "/steps/1/ipmi/expect/at/0/oneOf/1: bytes of another length than their mask"},
	{"a save of a header", scIPMI("login: admin, " + scGetID + ", save: [{name: a, header: ETag}]"),
		bad + "/steps/1/ipmi/save/0/header: a key that a save of bytes does not take"},
	{"a save of the answer whole", scIPMI("login: admin, " + scGetID + ", save: [{name: a, answer: true}]"),
		bad + "/steps/1/ipmi/save/0/answer: a key that a save of bytes does not take"},
	{"a save at a pointer", scIPMI("login: admin, " + scGetID + ", save: [{name: a, at: /Id}]"),
		bad + "/steps/1/ipmi/save/0/at: an offset that is no whole number from 0 to 511"},
	{"a save of no bytes", scIPMI("login: admin, " + scGetID + ", save: [{name: a, at: 0, length: 0}]"),
		bad + "/steps/1/ipmi/save/0/length: a save of no bytes"},
	{"a save past the most", scIPMI("login: admin, " + scGetID + ", save: [{name: a, at: 511, length: 2}]"),
		bad + "/steps/1/ipmi/save/0: a save of bytes past the end of the answer"},
	{"a save under a name taken", scIPMI("login: admin, " + scGetID + ", save: [{name: tag, at: 0}]"),
		bad + "/steps/1/ipmi/save/0/name: a saved name that is taken"},
	{"a login expected to hold", scIPMI("login: admin, expect: {login: HUNTER2}"),
		bad + "/steps/1/ipmi/expect/login: a login expected to be other than refused"},
	{"a login refused beside a netFn", scIPMI("login: admin, netFn: 6, expect: {login: refused}"),
		bad + "/steps/1/ipmi: a login refused beside a command"},
	{"a login refused beside a command", scIPMI("login: admin, command: 1, expect: {login: refused}"),
		bad + "/steps/1/ipmi: a login refused beside a command"},
	{"a login refused beside data", scIPMI("login: admin, data: \"00\", expect: {login: refused}"),
		bad + "/steps/1/ipmi: a login refused beside a command"},
	{"a login refused beside a save", scIPMI("login: admin, save: [{name: a, at: 0}], expect: {login: refused}"),
		bad + "/steps/1/ipmi: a login refused beside a command"},
	{"a login refused beside a code", scIPMI("login: admin, expect: {login: refused, code: 0}"),
		bad + "/steps/1/ipmi/expect: a login refused beside another check"},
	{"a login refused beside a length", scIPMI("login: admin, expect: {login: refused, length: 0}"),
		bad + "/steps/1/ipmi/expect: a login refused beside another check"},
	{"a login refused beside a byte", scIPMI("login: admin, expect: {login: refused, at: {0: \"00\"}}"),
		bad + "/steps/1/ipmi/expect: a login refused beside another check"},
	{"a login refused beside a status", scIPMI("login: admin, expect: {login: refused, status: 401}"),
		bad + "/steps/1/ipmi/expect: a login refused beside another check"},
	{"a command beside another kind", strings.Replace(scIPMI("login: admin, "+scGetID), "  - ipmi:",
		"  - bundle: {bundle: b}\n    ipmi:", 1), bad + "/steps/1: a step of more than one kind"},
	{"a wait for a command and a request", scIPMIWait("request: "+scRead+", ipmi: {login: admin, "+scGetID+"}", "{code: 0}"),
		bad + "/steps/1/wait: a wait for more than one thing"},
	{"a wait for a command and the status", scIPMIWait("operatorStatus: true, ipmi: {login: admin, "+scGetID+"}", "{code: 0}"),
		bad + "/steps/1/wait: a wait for more than one thing"},
	{"a wait for a command with an expect of its own",
		scIPMIWait("ipmi: {login: admin, "+scGetID+", expect: {code: 0}}", "{code: 0}"),
		bad + "/steps/1/wait/ipmi: a wait's command with an expect or a save of its own"},
	{"a wait for a command that saves", scIPMIWait("ipmi: {login: admin, "+scGetID+", save: [{name: a, at: 0}]}", "{code: 0}"),
		bad + "/steps/1/wait/ipmi: a wait's command with an expect or a save of its own"},
	{"a wait for a command that is none", scIPMIWait("ipmi: {login: admin, netFn: 7, command: 1}", "{code: 0}"),
		bad + "/steps/1/wait/ipmi/netFn: a netFn that no request has: it is even, and 0x00 to 0x3e"},
	{"a wait for a command held to a status", scIPMIWait("ipmi: {login: admin, "+scGetID+"}", "{status: 200}"),
		bad + "/steps/1/wait/expect/status: a check that this answer has nothing for"},
	{"a wait for a login refused", scIPMIWait("ipmi: {login: admin, "+scGetID+"}", "{login: refused}"),
		bad + "/steps/1/wait/expect/login: a check that this answer has nothing for"},
	{"a require of a command", strings.Replace(scIPMI(), "steps:\n", "require:\n  - {wait: {polls: 1, ipmi: {login: admin, "+
		scGetID+"}, expect: {code: 0}}}\nsteps:\n", 1), bad + "/require/0: a require that is not one read of a path"},
	{"a code of a Redfish answer", scExpect("{code: 0}"),
		bad + "/steps/0/session/requests/0/expect/code: a check that this answer has nothing for"},
	{"a length of a client's answer", scClient("{auth: basic, args: [root], expect: {length: 0}}"),
		bad + "/steps/0/client/expect/length: a check that this answer has nothing for"},
	{"a login of an operator status", scWait("{operatorStatus: true, polls: 1, expect: {login: refused}}"),
		bad + "/steps/0/wait/expect/login: a check that this answer has nothing for"},
	{"a mask of a Redfish value", scExpect("{at: {/Id: {mask: \"01\", equal: \"01\"}}}"),
		bad + "/steps/0/session/requests/0/expect/at/~1Id/mask: a mask of a value that is not bytes"},
	{"a save of a length of a Redfish answer",
		scReq("{method: GET, path: /redfish/v1, save: [{name: a, at: /Id, length: 1}]}"),
		bad + "/steps/0/session/requests/0/save/0/length: a length of a save that is not of bytes"},
	{"a mask beside no test", scIPMIExpect("{at: {0: {mask: \"01\", HUNTER2: \"00\"}}}"), "has a value of the wrong type"},
	{"a mask beside two tests", scIPMIExpect("{at: {0: {mask: \"01\", equal: \"00\", not: \"01\"}}}"),
		"has a value of the wrong type"},
	{"a key a step does not have", scIPMI("login: admin, HUNTER2: 1, " + scGetID), "has an unknown field"},
}

// scIPMIAccepted are steps over IPMI that read, at the edges of those refused.
var scIPMIAccepted = []scRow{
	{"a command of the least", scIPMI("login: admin, " + scGetID), ""},
	{"a command of the numbers at their edges", scIPMI("login: admin, netFn: 0, command: 0",
		"login: {user: "+strings.Repeat("u", 16)+", password: "+strings.Repeat("p", 20)+"}, level: callback, suite: 0, "+
			"netFn: 0x3e, command: 0xff, data: \""+strings.Repeat("Ab", 512)+"\", expect: {code: 0xff, length: 512, "+
			"at: {511: \"00\", 0: \""+strings.Repeat("00", 512)+"\"}}, save: [{name: a, at: 511, length: 1}, {name: b, at: 0}]"),
		""},
	{"a suite of an algorithm that few compute", scIPMI("login: admin, suite: 4, " + scGetID), ""},
	{"64 tests", scIPMIExpect("{at: {" + scOffsets(64) + "}}"), ""},
	{"64 tests beside a code and a length", scIPMIExpect("{code: 0, length: 512, at: {" + scOffsets(64) + "}}"), ""},
	{"a save to the end of the length expected", scIPMI("login: admin, " + scGetID +
		", expect: {length: 2}, save: [{name: a, at: 1}, {name: b, at: 0, length: 2}]"), ""},
	{"numbers that no machine uses in bytes", strings.Replace(scIPMI("login: admin, "+scGetID+", data: \"{h}\""), "steps:",
		"machines: {m1: {with: {long: 2}}, m2: {with: {h: \"42\"}}}\nsteps:", 1), ""},
	{"an answer of no data", scIPMIExpect("{length: 0}"), ""},
	{"every test of bytes, with placeholders", scIPMI("login: {user: \"{h}\", password: \"{$tag}\"}, " + scGetID +
		", data: \"{$tag}00{h}\", expect: {at: {0: {not: \"{h}\"}, 1: {oneOf: [\"00\", \"{$tag}\"]}, 2: {same: tag}, " +
		"3: {mask: \"0f0f\", equal: \"{h}00\"}, 5: {same: tag, mask: \"01\"}}}"), ""},
	{"a login refused", scIPMI("login: {user: a, password: b}, level: user, suite: 3, expect: {login: refused}"), ""},
	{"a named check", strings.Replace(scIPMIExpect("ok"), "steps:", "checks: {ok: {code: 0}}\nsteps:", 1), ""},
	{"a wait for a command, by a named check", strings.Replace(scIPMIWait("ipmi: {login: admin, "+scGetID+"}", "ok"), "steps:",
		"checks: {ok: {at: {0: \"00\"}}}\nsteps:", 1), ""},
}

func init() {
	scRefusals = append(scRefusals, scIPMIRefusals...)
	scAccepted = append(scAccepted, scIPMIAccepted...)
}

func scIPMIWait(of, expect string) string {
	return strings.Replace(scIPMI(""), "ipmi: {}", "wait: {polls: 1, "+of+", expect: "+expect+"}", 1)
}

// scOffsets are n tests of a byte, each at an offset of its own.
func scOffsets(n int) string {
	out := make([]string, n)
	for i := range out {
		out[i] = fmt.Sprintf("%d: \"00\"", i)
	}
	return strings.Join(out, ", ")
}

func TestScenarioIPMI(t *testing.T) {
	t.Run("a step reads as it is written", func(t *testing.T) {
		s, err := scenariofile.Read([]byte(scIPMI("login: {user: a, password: b}, level: operator, suite: 3, "+
			"netFn: 0x0a, command: 0x43, data: \"00ff\", expect: {code: 0xc9, length: 3, "+
			"at: {1: {mask: \"08\", not: \"08\"}}}, "+
			"save: [{name: next, at: 0, length: 2}]", "login: admin, "+scGetID)))
		if err != nil {
			t.Fatalf("Read = %v", err)
		}
		i := s.Steps[1].IPMI
		suite, defined := i.Cipher()
		if i.Login.Login != (scenariofile.Login{User: "a", Password: "b"}) || i.Privilege() != rmcp.PrivilegeOperator ||
			!defined ||
			suite.ID != 3 || *i.NetFn != 0x0a || *i.Command != 0x43 || i.Data.V != "00ff" {
			t.Errorf("the command read as %+v", i)
		}
		if e := i.Expect; *e.Code != 0xc9 || *e.Length != 3 || e.At["1"].Op != "not" || e.At["1"].Mask != "08" ||
			e.At["1"].Value.V != "08" {
			t.Errorf("the expect read as %+v", e)
		}
		if v := i.Save; len(v) != 1 || v[0].Name != "next" || v[0].At != "0" || *v[0].Length != 2 {
			t.Errorf("the save read as %+v", v)
		}
		i = s.Steps[2].IPMI
		if suite, _ := i.Cipher(); !i.Login.Admin || i.Privilege() != rmcp.PrivilegeAdministrator || suite.ID != 17 {
			t.Errorf("what a step leaves out is login %+v, level %d, suite %d; want admin at 4 under 17", i.Login,
				i.Privilege(), suite.ID)
		}
	})
}

func TestFillBytes(t *testing.T) {
	lookup := func(name string) ([]byte, bool) {
		b, ok := map[string][]byte{"hex": []byte(`"0aF0"`), "number": []byte("12"), "half": []byte(`"a"`),
			"list": []byte(`["0a"]`), "truth": []byte("true"), "text": []byte(`"HUNTER2"`)}[name]
		return b, ok
	}
	for s, want := range map[string][]byte{"{hex}01{hex}": {0x0a, 0xf0, 1, 0x0a, 0xf0}, "": {}, "{number}": nil, "{list}": nil,
		"{truth}": nil, "{half}{half}": nil, "{text}": nil, "{gone}": nil} {
		if got, ok := scenariofile.FillBytes(s, lookup); ok != (want != nil) || !bytes.Equal(got, want) {
			t.Errorf("FillBytes(%s) = % x, %v; want % x", s, got, ok, want)
		}
	}
}

// FuzzIPMIStep reads a step over IPMI of whatever members: one that reads is one that a run can send, and one that does
// not is refused in fixed words.
func FuzzIPMIStep(f *testing.F) {
	words := map[string]bool{}
	for _, c := range slices.Concat(scRefusals, scScheduleRefusals) {
		words[testkit.Unplaced(c.why)] = true
	}
	for _, c := range slices.Concat(scIPMIRefusals, scIPMIAccepted) {
		if _, step, ok := strings.Cut(c.body, "  - ipmi: "); ok {
			f.Add(strings.TrimSuffix(step, "\n"))
		}
	}
	f.Fuzz(func(t *testing.T, step string) {
		s, err := scenariofile.Read([]byte(scIPMI() + "  - ipmi: " + step + "\n"))
		if err != nil {
			if why := testkit.Unplaced(err.Error()); !words[why] && !testkit.YAMLRefused(why) {
				t.Fatalf("a refusal outside the vocabulary: %q", err)
			}
			return
		}
		for _, st := range s.Steps {
			i := st.IPMI
			if i == nil || i.Refused() {
				continue
			}
			if suite, ok := i.Cipher(); !ok || suite.ID != 17 && scenariofile.Num(suite.ID) != *i.Suite {
				t.Fatalf("the suite %v, %v", suite, ok)
			}
			if p := i.Privilege(); p < rmcp.PrivilegeCallback || p > rmcp.PrivilegeAdministrator {
				t.Fatalf("the level %d", p)
			}
			netFn, command := uint8(*i.NetFn), uint8(*i.Command) //nolint:gosec // judged by the read
			if text, ok := i.Data.V.(string); ok && !strings.Contains(text, "{") {
				if data, ok := scenariofile.FillBytes(text, nil); !ok || len(data) > scenariofile.MaxIPMIData {
					t.Fatalf("data of %d bytes, %v", len(data), ok)
				}
			}
			// A network function has six bits.
			if netFn > 0x3f || scenariofile.Num(netFn) != *i.NetFn || scenariofile.Num(command) != *i.Command {
				t.Fatalf("a command that cannot be sent: %d, %d", *i.NetFn, *i.Command)
			}
		}
	})
}
