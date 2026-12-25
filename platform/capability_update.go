// SPDX-License-Identifier: BSD-3-Clause

package platform

import (
	"cmp"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/sineferro/roost/internal/fault"
	"github.com/sineferro/roost/platform/profile"
)

// updatePhases are the phases an update runs in, which a refusal that ends a Task names.
var updatePhases = []string{"transfer", "verify", "apply", "activate"}

// The bounds on an update service: the image it takes, and the messages a refusal holds.
const (
	maxImage        = 4 << 30
	maxTaskMessages = 8
)

// maxFetchLimit is how long the fetch of a SimpleUpdate may take at most.
const maxFetchLimit = 30 * time.Minute

// fetchProtocols are the transfer protocols a fetch may read.
var fetchProtocols = []string{"HTTP", "HTTPS"}

// FirmwareUpdate takes a firmware image pushed to the update service's push URIs, as a body or in a multipart form,
// or fetched from the address a SimpleUpdate action names, and runs it as a Task. The image is hashed as it streams, up
// to maxImage bytes, and kept nowhere. What its digest names is stated in the tree's images file or by the operator: the
// firmware it sets, or a refusal. Refusals are the forms an update is refused in, by name: an immediate answer, or a Task
// that ends in an exception. Mismatch names the one for an image no digest names where digests are stated, Busy the one
// for an update begun while another is under way, and TooLarge the one for an image over maxImage; they answer as the
// family's unsupported, unsupported and malformed answers where not given. A SimpleUpdate action is unsupported unless
// Fetch is given.
type FirmwareUpdate struct {
	// MaxImage is the most bytes of an image, at most 4 GiB; 256 MiB where not given.
	MaxImage int64 `yaml:"maxImage,omitempty"`
	// Fetch lets a SimpleUpdate name an image to fetch, as `protocols`, which are among `HTTP` and `HTTPS`, and `limit`,
	// the most a fetch may take, at most 30m and 2m where not given. The fetch finishes before the update is answered.
	Fetch *UpdateFetch `yaml:"fetch,omitempty"`
	// Task is where the tasks of updates are made, as `collection` and `type`, the service's own where not given, when one
	// is done, as `completes`, and what its messages say, as `messages`.
	Task UpdateTask `yaml:"task,omitempty"`
	// Refusals are the forms an update is refused in, by name; each is `now` (an answer in the family's forms: a
	// `status`, a `form` of `empty` or `redfish`, and a `messageId`) or `task` (a task that ends in an exception, in a
	// `phase` of `transfer`, `verify`, `apply` or `activate`, holding `messages` by id).
	Refusals map[string]UpdateRefusal `yaml:"refusals,omitempty"`
	// Mismatch names the refusal for an image no digest names.
	Mismatch string `yaml:"mismatch,omitempty"`
	// Busy names the refusal for an update begun while another runs.
	Busy string `yaml:"busy,omitempty"`
	// TooLarge names the refusal for an image over `maxImage`.
	TooLarge string `yaml:"tooLarge,omitempty"`
	// FetchFailed names the refusal for an image that could not be fetched, whatever the cause; where not given, a task
	// that ends in `Update.1.0.TransferFailed` in the transfer.
	FetchFailed string `yaml:"fetchFailed,omitempty"`
	// Targets, where given, has the controller honour the targets an update's request names: it names the refusal for a
	// target, a resource, that shows no firmware the controller flashes, and an update writes only the firmware its
	// targets name, all its image sets where they name none. Where it is not given, the request's targets are read under
	// their bounds and ignored.
	Targets string `yaml:"targets,omitempty"`
	// Phases, where given, has an accepted update run in phases on the node clock, each showing its messages in the
	// Task, in place of completing at once. Phases that state no message and no time are refused.
	Phases *PhaseSet `yaml:"phases,omitempty"`
	// Lock is what the controller refuses, in the `busy` form, while an update verifies or applies: `manager-reset`,
	// its own Manager's reset action, and `writes`, every other write but the update's own. Nothing is locked where it
	// is not given, as the standard has it; it is stated only with phases and a `busy` form that answers `now`, and is
	// never empty.
	Lock []string `yaml:"lock,omitempty"`
}

// lockWords are what an update's lock may name.
var lockWords = []string{"manager-reset", "writes"}

// PhaseSet are the phases an accepted update runs in. The transfer is the request itself and takes no node time;
// verify and apply take For each, at most an hour, an apply taking the time its firmware's rule states where it
// states one; activate lasts until the reset that realises the image.
type PhaseSet struct {
	Transfer TransferPhase `yaml:"transfer,omitempty"`
	Verify   VerifyPhase   `yaml:"verify,omitempty"`
	Apply    ApplyPhase    `yaml:"apply,omitempty"`
	Activate ActivatePhase `yaml:"activate,omitempty"`
}

// TransferPhase holds the messages, by id, the Task shows from the request.
type TransferPhase struct {
	Messages []string `yaml:"messages,omitempty"`
}

// VerifyPhase takes For, and holds the messages, by id, the Task shows while it does.
type VerifyPhase struct {
	For      time.Duration `yaml:"for,omitempty"`
	Messages []string      `yaml:"messages,omitempty"`
}

// ApplyPhase takes For unless a firmware's rule states its own time, and holds the messages, by id, the Task shows.
type ApplyPhase struct {
	For      time.Duration `yaml:"for,omitempty"`
	Messages []string      `yaml:"messages,omitempty"`
}

// ActivatePhase holds the messages, by id, the Task shows once the image waits for the reset that realises it.
type ActivatePhase struct {
	Messages []string `yaml:"messages,omitempty"`
}

func (p *PhaseSet) check() error {
	if p == nil {
		return nil
	}
	all := slices.Concat(p.Transfer.Messages, p.Verify.Messages, p.Apply.Messages, p.Activate.Messages)
	const time = "outside 0s to an hour"
	// Phases that state nothing would switch phases on to no visible end.
	return cmp.Or(refuse(len(all) == 0 && p.Verify.For == 0 && p.Apply.For == 0, "", "phases of no message and no time"),
		refuse(p.Verify.For < 0 || p.Verify.For > MaxApply, "/verify/for", time),
		refuse(p.Apply.For < 0 || p.Apply.For > MaxApply, "/apply/for", time),
		refuse(len(all) > maxTaskMessages, "", tooManyMessages),
		messages("transfer/messages", p.Transfer.Messages), messages("verify/messages", p.Verify.Messages),
		messages("apply/messages", p.Apply.Messages), messages("activate/messages", p.Activate.Messages))
}

// tooManyMessages is why phases that show more messages than a task holds are refused.
var tooManyMessages = fmt.Sprintf("more than %d messages in all", maxTaskMessages)

// UpdateFetch says which transfer protocols a SimpleUpdate may name and how long fetching its image may take.
type UpdateFetch struct {
	Protocols []string      `yaml:"protocols"`
	Limit     time.Duration `yaml:"limit,omitempty"`
}

// UpdateTask says where a controller creates the Tasks of its updates, what type they are, and when they are done.
type UpdateTask struct {
	Collection string `yaml:"collection,omitempty"`
	Type       string `yaml:"type,omitempty"`
	// Completes is when the task of an update that runs in `phases` is `Completed`, at 100 %, and is stated only with them.
	// With `activated` it is running until the reset that realises the image; with `applied` it is done once the image is
	// applied, and that reset is left to the client. `applied` shows what some update clients expect, and not what every
	// BMC does.
	Completes string `yaml:"completes,omitempty"`
	// Messages are what the messages the tasks show say, each by an id that a phase or a refusal gives, or by
	// `Update.1.0.TransferFailed` where a failed fetch ends in it. What is not given here is taken from the message registry
	// of that name and version in the capture, or for a `Base` message from the DMTF's own. A task's message has its
	// `Message` where the text is known and an argument is given for each place in it, and its `MessageArgs` where they are
	// given or a known text has no place; what is not known is left out.
	Messages map[string]TaskMessage `yaml:"messages,omitempty"`
}

// TaskMessage is what one message of a task says.
type TaskMessage struct {
	// Message is its text, in which `%1` and on stand for its arguments; the registry's where not given.
	Message string `yaml:"message,omitempty"`
	// MessageArgs are its arguments, in their order, at most 8.
	MessageArgs []string `yaml:"messageArgs,omitempty"`
}

// place is where an argument goes in a message's text.
var place = regexp.MustCompile(`%([1-9][0-9]*)`)

// check holds m to a text or arguments, in their bounds, and an argument for each place of a text it gives.
func (m TaskMessage) check() error {
	unfilled := slices.ContainsFunc(place.FindAllStringSubmatch(m.Message, -1), func(at []string) bool {
		n, err := strconv.Atoi(at[1])
		return err != nil || n > len(m.MessageArgs)
	})
	return cmp.Or(refuse(m.Message == "" && len(m.MessageArgs) == 0, "", "neither a message nor messageArgs"),
		refuse(len(m.Message) > maxCapValue, "/message", "over 512 bytes"),
		refuse(len(m.MessageArgs) > maxMessageArgs, "/messageArgs", "more than 8 items"), texts("messageArgs", m.MessageArgs),
		refuse(unfilled, "/message", "a place that no argument fills"))
}

// TransferFailed is the message a Task ends in where a fetch failed and no refusal is named for it.
const TransferFailed = "Update.1.0.TransferFailed"

// TaskMessages are the ids of the messages that the Tasks of f's updates may show, sorted, each once.
func (f *FirmwareUpdate) TaskMessages() []string {
	var ids []string
	if p := f.Phases; p != nil {
		ids = slices.Concat(p.Transfer.Messages, p.Verify.Messages, p.Apply.Messages, p.Activate.Messages)
	}
	for _, r := range f.Refusals {
		if r.Task != nil {
			ids = append(ids, r.Task.Messages...)
		}
	}
	if f.Fetch != nil && f.FetchFailed == "" {
		ids = append(ids, TransferFailed)
	}
	slices.Sort(ids)
	return slices.Compact(ids)
}

// The words of Completes; "" takes the first.
const (
	completesActivated = "activated"
	CompletesApplied   = "applied"
)

var taskCompletes = []string{"", completesActivated, CompletesApplied}

// UpdateRefusal is one form an update is refused in: an immediate answer in the family's forms, or a Task that ends
// in an exception in a phase, with the messages it holds. Exactly one is given.
type UpdateRefusal struct {
	Now  *profile.Refusal `yaml:"now,omitempty"`
	Task *TaskRefusal     `yaml:"task,omitempty"`
}

// TaskRefusal is a Task that ends in an exception during Phase, holding Messages by their ids.
type TaskRefusal struct {
	Phase    string   `yaml:"phase"`
	Messages []string `yaml:"messages,omitempty"`
}

func (f *FirmwareUpdate) check() error {
	c, t := f.Task.Collection, f.Task
	stated := func(at, n string) error {
		_, ok := f.Refusals[n]
		return refuse(n != "" && !ok, at, "no refusal that refusals states")
	}
	shown := f.TaskMessages()
	return cmp.Or(refuse(f.MaxImage < 0 || f.MaxImage > maxImage, "/maxImage", "outside 0 to 4 GiB"),
		pathAt("/task/collection", c, false),
		refuse(c != "" && !strings.HasPrefix(c, "/redfish/v1/"), "/task/collection", "no path below /redfish/v1/"),
		refuse(t.Type != "" && !taskType.MatchString(t.Type), "/task/type", "no type as #Task.v1_7_4.Task"),
		refuse(len(f.Refusals) > maxCapEntries, "/refusals", "more than 64 entries"),
		fault.Values("refusals", f.Refusals, func(n string, r UpdateRefusal) error {
			return cmp.Or(refuse(!IsName(n) || len(n) > maxCapValue, "", noID), r.check())
		}),
		stated("/mismatch", f.Mismatch), stated("/busy", f.Busy), stated("/tooLarge", f.TooLarge),
		stated("/fetchFailed", f.FetchFailed), stated("/targets", f.Targets),
		refuse(f.FetchFailed != "" && f.Fetch == nil, "/fetchFailed", "given with no fetch"),
		fault.Under(f.Fetch.check(), "fetch"),
		fault.Under(f.Phases.check(), "phases"), word("/task/completes", t.Completes, taskCompletes),
		refuse(t.Completes != "" && f.Phases == nil, "/task/completes", "given with no phases"),
		fault.Values("task/messages", t.Messages, func(id string, m TaskMessage) error {
			return cmp.Or(refuse(!slices.Contains(shown, id), "", "a message that no update shows"), m.check())
		}), f.checkLock())
}

func (f *FirmwareUpdate) checkLock() error {
	if f.Lock == nil {
		return nil
	}
	return cmp.Or(refuse(len(f.Lock) == 0, "/lock", "empty"), refuse(f.Phases == nil, "/lock", "given with no phases"),
		refuse(f.Refusals[f.Busy].Now == nil, "/lock", "given with no busy form that answers now"),
		fault.Each("lock", f.Lock, func(w string) error { return word("", w, lockWords) }), once("lock", f.Lock))
}

func (f *UpdateFetch) check() error {
	if f == nil {
		return nil
	}
	return cmp.Or(refuse(len(f.Protocols) == 0, "/protocols", "no protocol"),
		fault.Each("protocols", f.Protocols, func(p string) error { return word("", p, fetchProtocols) }),
		once("protocols", f.Protocols),
		refuse(f.Limit < 0 || f.Limit > maxFetchLimit, "/limit", "below zero, or over "+maxFetchLimit.String()))
}

func (r UpdateRefusal) check() error {
	if (r.Now == nil) == (r.Task == nil) {
		return refuse(true, "", "not one of now and task")
	}
	if n := r.Now; n != nil {
		return fault.Under(cmp.Or(refuse(n.Status < 100 || n.Status > 599, "/status", "outside 100 to 599"),
			refuse(n.Form != profile.Empty && n.Form != profile.Redfish, "/form", "neither empty nor redfish"),
			refuse(n.Location != "", "/location", "given, where an update's refusal has none"),
			refuse(len(n.Message) > maxCapValue, "/message", "over 512 bytes")), "now")
	}
	return fault.Under(cmp.Or(word("/phase", r.Task.Phase, updatePhases), messages("messages", r.Task.Messages)), "task")
}
