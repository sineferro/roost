// SPDX-License-Identifier: BSD-3-Clause

// Package inband takes what identifies one machine out of what tools run as root on its own operating system print: lspci,
// lshw, dmidecode and a listing of /sys/devices.
//
// A reader for each tool splits all of a file into parts, and what a reader does not know is unread, which is redacted: so a
// form nobody foresaw is lost, not leaked. Read each file with Collector.Add, draw a pseudonym for each of its Originals,
// and write each file with Writer.Write. Collecting comes first over every file, because a value has one pseudonym wherever
// it stands and in whatever form: a MAC address in an interface's name, in the serial number of a PCI device and in a GUID.
//
// Check looks for what is left. It shares nothing with the writing but the readers, which it asks what is unread and what is
// never kept.
package inband
