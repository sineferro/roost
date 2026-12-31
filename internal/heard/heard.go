// SPDX-License-Identifier: BSD-3-Clause

// Package heard tells what a BMC said because of what was done to its machine from what it says by itself. It is given what
// each capture of a series shows, and lays the rounds of a trouble side by side.
package heard

// Shot is what one capture shows. A place is the path of a resource, or that and # and the pointer of what is in it.
type Shot struct {
	// Logs are the entries of each log, by the path of its collection of them.
	Logs map[string]Log
	// State is what stands at each place that tells of health, power or a link, and Present for each resource itself.
	State map[string]string
	// Sensors are by the place of the object that gives name and reading.
	Sensors map[string]Sensor
	// Unread are the resources that were asked for and gave no answer that can be read.
	Unread map[string]bool
}

// The states that no BMC gives: Present is a resource's that is there, and Given and NoReading a sensor's, at its Reading, as it
// has one or shows null.
const (
	Present   = "present"
	Given     = "given"
	NoReading = "none"
)

// Log is a log as a capture shows it.
type Log struct {
	Entries []Entry // in the order given
	// Cut says that the capture has not all of it, and that what is missing may be the newest.
	Cut bool
}

// Entry is one entry of a log.
type Entry struct {
	ID        string   `json:"-"`
	Created   string   `json:"-"`
	Type      string   `json:"entryType,omitempty"`
	Severity  string   `json:"severity,omitempty"`
	MessageID string   `json:"messageId,omitempty"`
	Message   string   `json:"message,omitempty"`
	Args      []string `json:"messageArgs,omitempty"`
	Origin    string   `json:"origin,omitempty"` // the path of its OriginOfCondition
}

// Is says whether e and o are one entry, read twice.
func (e Entry) Is(o Entry) bool { return e.ID == o.ID && e.Created == o.Created && e.same(o) }

// Sensor is what a sensor shows.
type Sensor struct {
	Name    string
	Reading *float64 // nil where it gives none
	// Limits are by the words that a hardware file has for them, as upper-critical.
	Limits map[string]float64
	// Reads is the place of its reading, and Shows that of each limit.
	Reads string
	Shows map[string]string
}
