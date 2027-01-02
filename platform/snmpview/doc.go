// SPDX-License-Identifier: BSD-3-Clause

// Package snmpview shows a thing of a simulation by SNMP: it makes libhootl's snmp.View of a table of a roost and the JSON
// document of the thing, and turns a SET into calls of the thing's operator. It knows no kind of thing and opens no socket.
//
// A Table is made ready once, by New. For each request the caller gives its View the thing as it is then.
package snmpview
