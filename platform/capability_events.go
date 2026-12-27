// SPDX-License-Identifier: BSD-3-Clause

package platform

import (
	"cmp"
	"regexp"
	"time"

	"github.com/sineferro/roost/internal/fault"
)

// The words of a log model: what a full log does, the entry types and severities an entry takes, the directions of an
// event, and the events of a controller's own that append an entry.
var (
	logFull       = []string{"wrap", "stop"}
	logEntryTypes = []string{"Event", "SEL", "Oem"}
	logSeverities = []string{"OK", "Warning", "Critical"}
	logDirections = []string{"assert", "deassert"}
	logEvents     = []string{controllerReset, LogCleared, hostReset, dcCycle, LogCycleSkipped}
	logMembers    = []string{LogLinks, LogWhole}
)

// The words of Members; one not given follows the capture.
const (
	LogLinks = "links"
	LogWhole = "whole"
)

// LogCleared is the event of a log that a client cleared, which appends to that log alone.
const LogCleared = "log-cleared"

// LogCycleSkipped is the event of a dc-cycle-or-skip that the controller skipped.
const LogCycleSkipped = "dc-cycle-skipped"

// The bounds on a log model: the entries a log holds, the logs of a set, the triggers of an entry and the arguments of its
// message.
const (
	MaxLogCapacity = 4096
	MaxLogs        = 8
	maxTriggers    = 8
	maxMessageArgs = 8
)

// eventData is an event's data as the SEL holds it: one to three bytes, in hex.
var eventData = regexp.MustCompile(`^([0-9A-Fa-f]{2}){1,3}$`)

// EventLog is the model of the controller's logs, each by a name of its own in Logs. A log not named is served as
// captured and never grows.
type EventLog struct {
	// Logs are the logs modelled, by a name of their own, from 1 to 8; an operator's act names a log by it.
	Logs map[string]LogModel `yaml:"logs"`
}

// LogModel is one log: the LogService at Service, whose captured entries it starts with, oldest first. It appends the
// entry of Entries whose triggers match each event of the machine, in the order of their names, dated by the controller's
// clock; an operator's act appends one by its name. It holds at most Capacity entries, from 1 to 4096: when full a log
// that wraps drops its oldest, and one that stops appends nothing more. With FirmwareClears a change of the
// controller's own firmware empties it, and its ids start again. Type is the OData type of the entries it appends,
// #LogEntry.v1_15_0.LogEntry where not given.
type LogModel struct {
	// Service is the path of the LogService the log is.
	Service string `yaml:"service"`
	// Capacity is the most entries it holds, from 1 to 4096.
	Capacity int `yaml:"capacity"`
	// Full is what it does when full: `wrap` drops its oldest entry, `stop` appends nothing more.
	Full string `yaml:"full"`
	// FirmwareClears empties it, its ids starting again, when the controller's own firmware changes.
	FirmwareClears bool `yaml:"firmwareClears,omitempty"`
	// Type is the OData type of the entries it appends, `#LogEntry.v1_15_0.LogEntry` where not given.
	Type string `yaml:"type,omitempty"`
	// Members is what the collection of its entries holds of each unasked: `links`, or the `whole` entry. Where not given it is
	// what the captured collection holds, and links where that holds none. With `$expand` each entry is whole, once.
	Members string `yaml:"members,omitempty"`
	// Entries are the entries it appends, by a name of their own, at most 64; where several match one event, they
	// append in the order of their names.
	Entries map[string]LogEntry `yaml:"entries"`
}

// LogEntry is one entry a log appends, as its EntryType, Severity, Message, MessageId and MessageArgs, and the Event
// fields an entry of the SEL carries, where given. It appends at each event On names; with none, only by an operator's
// act.
type LogEntry struct {
	// On are the events that append it, at most 8; with none, only an operator's act does.
	On []LogTrigger `yaml:"on,omitempty"`
	// EntryType is the entry's type: `SEL`, `Oem`, or the generic event entry's.
	EntryType string `yaml:"entryType"`
	// Severity is the entry's severity: `OK`, `Warning` or `Critical`.
	Severity string `yaml:"severity"`
	// Message is the text of its message.
	Message string `yaml:"message"`
	// MessageID is its MessageId, where given.
	MessageID string `yaml:"messageId,omitempty"`
	// MessageArgs are the arguments of its message, at most 8.
	MessageArgs []string `yaml:"messageArgs,omitempty"`
	// Event is the event a SEL entry records, where given.
	Event *LogEvent `yaml:"event,omitempty"`
}

// LogEvent is the event an entry records, as a SEL record holds it: the Generator that raised it, the SensorType and
// SensorNumber it is of, its EventType, from 0 to 255, and its Direction, assert or deassert, and its Data, one to three
// bytes in hex.
type LogEvent struct {
	// Generator is the GeneratorId of what raised it.
	Generator string `yaml:"generator"`
	// SensorType is the type of the sensor it is of.
	SensorType string `yaml:"sensorType"`
	// SensorNumber is the number of its sensor, from 0 to 255.
	SensorNumber int `yaml:"sensorNumber"`
	// EventType is its event type, from 0 to 255.
	EventType int `yaml:"eventType"`
	// Direction is `assert` or `deassert`.
	Direction string `yaml:"direction"`
	// Data is its event data, one to three bytes in hex.
	Data string `yaml:"data"`
}

// LogTrigger is one event that appends an entry: a machine Key taking the value To, any value where To is not given,
// or going where Gone is set; or an Event of the controller's own.
type LogTrigger struct {
	// Key is the machine key whose change appends the entry, such as `host.power`, or `f:board.absent` for a fault.
	// What the machine starts with is no change: a state, a fault or a signal's reading that it starts at appends nothing.
	Key string `yaml:"key,omitempty"`
	// To is the value Key takes that appends it; any value where not given.
	To string `yaml:"to,omitempty"`
	// Gone appends it as Key goes, in place of To.
	Gone bool `yaml:"gone,omitempty"`
	// Event is an event of the controller's own in place of Key: `controller-reset`; `log-cleared`, a client's clear of the
	// log the entry is of; `host-reset` or `dc-cycle`, a reset of the computer that a client asked the controller
	// for, by whichever act, as it begins; or `dc-cycle-skipped`, a `dc-cycle-or-skip` that the hardware's guard did not let
	// by, as it is asked for.
	Event string `yaml:"event,omitempty"`
}

func (l *EventLog) check() error {
	if n := len(l.Logs); n == 0 || n > MaxLogs {
		return refuse(true, "/logs", "no log, or more than 8")
	}
	services := map[string]bool{}
	return fault.Values("logs", l.Logs, func(n string, m LogModel) error {
		twice := services[m.Service]
		services[m.Service] = true
		return cmp.Or(refuse(!IsName(n) || len(n) > maxCapValue, "", noID), m.check(),
			refuse(twice, "/service", "that of another log"))
	})
}

func (m LogModel) check() error {
	return cmp.Or(pathAt("/service", m.Service, true),
		refuse(m.Capacity < 1 || m.Capacity > MaxLogCapacity, "/capacity", "outside 1 to 4096"), word("/full", m.Full, logFull),
		refuse(m.Type != "" && !taskType.MatchString(m.Type), "/type", noType),
		word("/members", cmp.Or(m.Members, LogLinks), logMembers),
		refuse(len(m.Entries) == 0 || len(m.Entries) > maxCapEntries, "/entries", "no entry, or more than 64"),
		fault.Values("entries", m.Entries, func(n string, e LogEntry) error {
			return cmp.Or(refuse(!IsName(n) || len(n) > maxCapValue, "", noID), e.check())
		}))
}

// noType is why a type of OData is refused.
const noType = "no type as #LogEntry.v1_15_0.LogEntry"

func (e LogEntry) check() error {
	return cmp.Or(word("/entryType", e.EntryType, logEntryTypes), word("/severity", e.Severity, logSeverities),
		refuse(!value(e.Message), "/message", noValue),
		refuse(e.MessageID != "" && !messageName.MatchString(e.MessageID), "/messageId", noMessage),
		refuse(len(e.MessageArgs) > maxMessageArgs, "/messageArgs", "more than 8 items"), texts("messageArgs", e.MessageArgs),
		refuse(len(e.On) > maxTriggers, "/on", "more than 8 items"), fault.Each("on", e.On, LogTrigger.check),
		fault.Under(e.Event.check(), "event"))
}

func (v *LogEvent) check() error {
	if v == nil {
		return nil
	}
	const octet = "outside 0 to 255"
	return cmp.Or(refuse(!value(v.Generator), "/generator", noValue), refuse(!value(v.SensorType), "/sensorType", noValue),
		refuse(v.SensorNumber < 0 || v.SensorNumber > 255, "/sensorNumber", octet),
		refuse(v.EventType < 0 || v.EventType > 255, "/eventType", octet), word("/direction", v.Direction, logDirections),
		refuse(!eventData.MatchString(v.Data), "/data", "no one to three bytes in hexadecimal"))
}

func (t LogTrigger) check() error {
	if t.Event != "" {
		return cmp.Or(word("/event", t.Event, logEvents), refuse(t.Key != "" || t.To != "" || t.Gone, "",
			"an event beside a key"))
	}
	return cmp.Or(refuse(!value(t.Key), "/key", noValue), refuse(len(t.To) > maxCapValue, "/to", "over 512 bytes"),
		refuse(t.Gone && t.To != "", "/to", "given of a key that goes"))
}

// The bounds on an event service: the subscriptions and the streams it holds at once, and how long a push may wait.
const (
	maxSubscriptions = 64
	maxStreams       = 16
	maxPushTimeout   = 5 * time.Minute
)

// EventService sends each entry an event log appends as an event: by push to each destination subscribed in the
// subscriptions its captured event service links, and to each client of its captured server-sent event stream. The
// service is the one the service root links, or the one at Service, where the controller's own is elsewhere, as a
// relayed controller's is. It holds at most Subscriptions subscriptions, from 1 to 64, and Streams streams, from 1 to
// 16, at once; a push that fails is tried again as the captured service states it, and each waits at most Timeout, over
// zero and at most 5m of node time, for its answer.
type EventService struct {
	// Service is the path of the event service, where the controller's own is not the one the service root links.
	Service string `yaml:"service"`
	// Subscriptions is the most subscriptions it holds at once, from 1 to 64.
	Subscriptions int `yaml:"subscriptions"`
	// Streams is the most stream clients it serves at once, from 1 to 16.
	Streams int `yaml:"streams"`
	// Timeout is how long a push waits for its answer: over zero and at most 5m of node time.
	Timeout time.Duration `yaml:"timeout"`
}

func (s *EventService) check() error {
	return cmp.Or(pathAt("/service", s.Service, false),
		refuse(s.Subscriptions < 1 || s.Subscriptions > maxSubscriptions, "/subscriptions", "outside 1 to 64"),
		refuse(s.Streams < 1 || s.Streams > maxStreams, "/streams", "outside 1 to 16"),
		refuse(s.Timeout <= 0 || s.Timeout > maxPushTimeout, "/timeout", "not over zero and at most 5m"))
}
