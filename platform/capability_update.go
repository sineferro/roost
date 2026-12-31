// SPDX-License-Identifier: BSD-3-Clause

package platform

import (
	"cmp"
	"errors"
	"fmt"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"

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
	// MaxImage is the most bytes of an image, at most 4 GiB; 256 MiB where not given. A `fetch` may state one of its own.
	MaxImage int64 `yaml:"maxImage,omitempty"`
	// Fetch lets a SimpleUpdate name an image to fetch, as `protocols`, which are among `HTTP` and `HTTPS`, and `limit`,
	// the most a fetch may take, at most 30m and 2m where not given. The fetch finishes before the update is answered,
	// unless `background` says otherwise.
	Fetch *UpdateFetch `yaml:"fetch,omitempty"`
	// Task is where the tasks of updates are made, as `collection` and `type`, the service's own where not given, when one
	// is done, as `completes`, and what its messages say, as `messages`.
	Task UpdateTask `yaml:"task,omitempty"`
	// Refusals are the forms an update is refused in, by name; each is `now` (an answer in the family's forms: a
	// `status`, a `form` of `empty` or `redfish`, a `messageId` and its `messageArgs`) or `task` (a task that
	// ends in an exception, in a `phase` of `transfer`, `verify`, `apply` or `activate`, holding `messages` by id).
	Refusals map[string]UpdateRefusal `yaml:"refusals,omitempty"`
	// Mismatch names the refusal for an image no digest names.
	Mismatch string `yaml:"mismatch,omitempty"`
	// Busy names the refusal for an update begun while another runs.
	Busy string `yaml:"busy,omitempty"`
	// TooLarge names the refusal for a pushed image over `maxImage`.
	TooLarge string `yaml:"tooLarge,omitempty"`
	// FetchFailed names the refusal for an image that could not be fetched, whatever the cause; where not given, a task
	// that ends in `Update.1.0.TransferFailed` in the transfer.
	FetchFailed string `yaml:"fetchFailed,omitempty"`
	// Targets, where given, has the controller honour the targets an update's request names: it names the refusal for a
	// target, a resource, that shows no firmware the controller flashes, and an update writes only the firmware its
	// targets name, all its image sets where they name none. Where it is not given, the request's targets are read under
	// their bounds and ignored.
	Targets string `yaml:"targets,omitempty"`
	// TargetFirmware is the firmware that a target stands for where it is not the one whose version its resource shows, by the
	// target's path: one as `<part>.<firmware>`, or a list of several, such as all that an image for a computer sets. An
	// update that names the target writes what its image sets of them all. It is stated only with targets, of firmware that the
	// controller flashes, and is never empty. A controller refuses two targets that `{system}` or `{manager}` makes one path.
	TargetFirmware map[string]FirmwareNames `yaml:"targetFirmware,omitempty"`
	// Phases, where given, has an accepted update run in phases on the node clock, each showing its messages in the
	// Task, in place of completing at once. Without them only an update whose image installs a computer runs on, to the end
	// of what it installs. Phases that state no message, no time, and no state or resets of the activate are refused.
	Phases *PhaseSet `yaml:"phases,omitempty"`
	// Lock is what the controller refuses, in the `busy` form, while an update verifies or applies: `manager-reset`,
	// its own Manager's reset action, and `writes`, every other write but the update's own. Nothing is locked where it
	// is not given, as the standard has it; it is stated only with phases and a `busy` form that answers `now`, and is
	// never empty.
	Lock []string `yaml:"lock,omitempty"`
	// Requires is what must hold for an update to be taken, in order: the first that does not hold refuses it, before the
	// controller reads or fetches any image, and once more when it has the image.
	Requires []UpdateRequirement `yaml:"requires,omitempty"`
}

// FirmwareNames are kinds of firmware of parts, each as `<part>.<firmware>`. A file writes a single one as its word alone, and
// not as a list.
type FirmwareNames []string

var errFirmwareNames = errors.New("firmware that is no word and no list of several")

// UnmarshalYAML reads one name, or a list of several.
func (f *FirmwareNames) UnmarshalYAML(n *yaml.Node) error {
	if !oneOrSeveral(n, (*[]string)(f)) {
		return errFirmwareNames
	}
	return nil
}

// UpdateRequirement is one thing that must hold for an update to be taken.
type UpdateRequirement struct {
	// That is the condition, in the form of a chart's guards, such as `mirror(card.link.active) == true`, of a key that the
	// machine of the hardware file may hold.
	That string `yaml:"that"`
	// Refusal names the refusal for an update while it does not hold.
	Refusal string `yaml:"refusal"`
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

// ActivatePhase holds the messages, by id, the Task shows once the image waits for the reset that realises it, the state it
// is in while it waits, and the resets that the controller does by itself in place of leaving them to a client.
type ActivatePhase struct {
	Messages []string `yaml:"messages,omitempty"`
	// State is the `TaskState` of the task while its image waits, a word of the DMTF's for a task that is not finished. It
	// is not stated of a task that `completes` as the image is `applied` or `transferred`, which is then done.
	State string `yaml:"state,omitempty"`
	// Resets are the resets that the controller does by itself as soon as an image that waits for one is applied: its own
	// `controller-reset`, and a `host-reset` or a `dc-cycle` of the computer it powers. It does none where it is not given,
	// and the image waits until a client, or the operator, makes the reset. A computer's reset is the weakest stated one that
	// realises every image of the update that one of them does, and is made before the controller's own. One is made as a
	// client's is, once: it waits for a power request or a reset under way to end, and where the machine refuses it for
	// another reason, or the computer is off, the image waits as where none is stated. Until then the controller refuses
	// another update in the `busy` form. A controller that is reset first, or restored from a snapshot, makes none. The
	// list is never empty, and one that the controller would make for no firmware that it flashes is refused.
	Resets []string `yaml:"resets,omitempty"`
}

// The resets that a controller may do by itself to realise an image, and the states of a task whose image waits.
var (
	activateResets = []string{controllerReset, hostReset, dcCycle}
	activateStates = []string{"", "Running", "Starting", "Pending", "Suspended", "Interrupted", "Service"}
)

const controllerReset, hostReset, dcCycle = "controller-reset", "host-reset", "dc-cycle"

// Reset is the one of Resets that the controller does for an image of a firmware that realisedBy makes active: the weakest
// that does, "" for none.
func (a ActivatePhase) Reset(realisedBy string) string {
	switch {
	case slices.Contains(a.Resets, realisedBy):
		return realisedBy
	case realisedBy == hostReset && slices.Contains(a.Resets, dcCycle):
		return dcCycle
	}
	return ""
}

func (a ActivatePhase) check() error {
	return cmp.Or(refuse(a.Resets != nil && len(a.Resets) == 0, "/resets", "empty"),
		fault.Each("resets", a.Resets, func(r string) error { return word("", r, activateResets) }), once("resets", a.Resets),
		word("/state", a.State, activateStates))
}

// checkResets holds the resets that the set of controller has it do by itself to those that would be done: each of a computer
// it powers or its own, and for some firmware that it flashes.
func (h *Hardware) checkResets(controller string, a ActivatePhase) error {
	w := h.Wiring[controller]
	done := map[string]bool{}
	for id, c := range h.Components {
		if !slices.ContainsFunc(w.Flash, func(p string) bool { ok, _ := path.Match(p, id); return ok }) {
			continue
		}
		for _, fw := range c.Firmware {
			r, _ := h.FirmwareRule(id, fw)
			done[a.Reset(r.RealisedBy)] = true
		}
	}
	return fault.Each("resets", a.Resets, func(r string) error {
		return cmp.Or(refuse(r != controllerReset && w.Power == "", "",
			"a reset of a computer that the controller does not power"),
			refuse(!done[r], "", "a reset that it would do for no firmware that it flashes"))
	})
}

// checkRequires holds what an update requires to what h can hold.
func (h *Hardware) checkRequires(u *FirmwareUpdate) error {
	return fault.Each("requires", u.Requires, func(r UpdateRequirement) error {
		_, err := h.Guard(r.That)
		return fault.Under(err, "that")
	})
}

// checkTargets holds the firmware that the targets of an update stand for to that which controller flashes.
func (h *Hardware) checkTargets(controller string, u *FirmwareUpdate) error {
	return fault.Values("targetFirmware", u.TargetFirmware, func(_ string, names FirmwareNames) error {
		for i, name := range names {
			part, fw, _ := strings.Cut(name, ".")
			if !h.Wiring[controller].flashes(part) || !slices.Contains(h.Components[part].Firmware, fw) {
				return &fault.Error{Kind: ErrReference, At: "/" + strconv.Itoa(i), Why: "no firmware that the controller flashes"}
			}
		}
		return nil
	})
}

func (p *PhaseSet) check() error {
	if p == nil {
		return nil
	}
	all := slices.Concat(p.Transfer.Messages, p.Verify.Messages, p.Apply.Messages, p.Activate.Messages)
	const time = "outside 0s to an hour"
	// Phases that state nothing would switch phases on to no visible end.
	says := len(all) > 0 || p.Verify.For != 0 || p.Apply.For != 0 || p.Activate.State != "" || p.Activate.Resets != nil
	return cmp.Or(refuse(!says, "", "phases of no message, no time, and no state or resets"),
		refuse(p.Verify.For < 0 || p.Verify.For > MaxApply, "/verify/for", time),
		refuse(p.Apply.For < 0 || p.Apply.For > MaxApply, "/apply/for", time),
		refuse(len(all) > maxTaskMessages, "", tooManyMessages),
		messages("transfer/messages", p.Transfer.Messages), messages("verify/messages", p.Verify.Messages),
		messages("apply/messages", p.Apply.Messages), messages("activate/messages", p.Activate.Messages),
		fault.Under(p.Activate.check(), "activate"))
}

// tooManyMessages is why phases that show more messages than a task holds are refused.
var tooManyMessages = fmt.Sprintf("more than %d messages in all", maxTaskMessages)

// UpdateFetch says which transfer protocols a SimpleUpdate may name and how long fetching its image may take.
type UpdateFetch struct {
	Protocols []string `yaml:"protocols"`
	// MaxImage is the most bytes of an image that is fetched, at most 4 GiB; the `maxImage` of the update where not given, which
	// a push is held to in any case. An image over it is a fetch that failed.
	MaxImage int64         `yaml:"maxImage,omitempty"`
	Limit    time.Duration `yaml:"limit,omitempty"`
	// Background, where true, has the update answered with its task as soon as what the request says is found good, and the
	// image fetched after that, the task running meanwhile. What is wrong with the fetch or the image then ends the task in
	// an exception in the transfer, which holds no message where the refusal is one that answers `now`. An image that the
	// machine refuses, in a set of no phases, ends it with the message of the family's answer to a write refused so.
	Background bool `yaml:"background,omitempty"`
}

// UpdateTask says where a controller creates the Tasks of its updates, what type they are, and when they are done.
type UpdateTask struct {
	Collection string `yaml:"collection,omitempty"`
	Type       string `yaml:"type,omitempty"`
	// Completes is when the task of an update that runs in `phases` is `Completed`, at 100 %, and is stated only with them.
	// With `activated` it is running until the reset that realises the image; with `applied` it is done once the image is
	// applied, and that reset is left to the client; with `transferred` it is done once the image has arrived and none of the
	// refusals is for it, and shows nothing of what the machine does with it after, so no refusal's task ends in the `apply`
	// or `activate` phase. `applied` shows what some update clients expect, and not what every BMC does.
	Completes string `yaml:"completes,omitempty"`
	// Messages are what the messages the tasks show say, each by an id that a phase or a refusal gives, or by
	// `Update.1.0.TransferFailed` where a failed fetch ends in it. What is not given here is taken from the message registry
	// of that name and version in the capture, or for a `Base` message from the DMTF's own. A task's message has its
	// `Message` where the text is known and an argument is given for each place in it, and its `MessageArgs` where they are
	// given or a known text has no place; what is not known is left out.
	Messages map[string]TaskMessage `yaml:"messages,omitempty"`
	// Payload is what the tasks say of the request that made them, in the property of that name: `shown` gives it, beside a
	// `HidePayload` of false; `hidden` gives a `HidePayload` of true alone; and neither property is there where it is not
	// given. Shown are the method, the path without its query, the headers that say nothing of who asked, and, of a
	// `SimpleUpdate`, what the controller read of its body. A login, a password, a token, a cookie and the query of the
	// image's address never are. It needs a `type` of v1_3_0 or later.
	Payload string `yaml:"payload,omitempty"`
	// Monitors is the path that the task monitors are below, each by the id of its task and shown as the task's `TaskMonitor`.
	// Where a monitor's path does not end in that id, it is the path of one, with `{id}` as the segment that is the id: so
	// `/redfish/v1/TaskService/Tasks/{id}/Monitor` is a monitor below its own task. A GET of one answers 202 with the task
	// while it runs; then the family's answer to a write done, or the general error where the task ended in an exception.
	// None is shown or served where not given. It needs a `type` of v1_2_0 or later, and but for a monitor below its own
	// task is neither above nor below the tasks.
	Monitors string `yaml:"monitors,omitempty"`
}

// The words of Payload; one not given shows nothing of the request.
const (
	PayloadShown  = "shown"
	PayloadHidden = "hidden"
)

var taskPayloads = []string{PayloadShown, PayloadHidden}

// before says whether the version that t's type names, v1_4_3 where it names none, is before major 1's minor.
func (t UpdateTask) before(minor int) bool {
	v := taskVersion.FindStringSubmatch(t.Type)
	if v == nil {
		return false
	}
	major, _ := strconv.Atoi(v[1]) // the largest int where it is past one
	n, _ := strconv.Atoi(v[2])
	return major < 2 && n < minor
}

// Monitor is what the path of a monitor has before the id of its task and after it, both empty where there is none.
func (t UpdateTask) Monitor() (before, after string) {
	before, after, one := strings.Cut(t.Monitors, "{id}")
	if !one && before != "" {
		before += "/"
	}
	return before, after
}

// checkRequest holds what the tasks say of their requests and monitors to the properties that their type has.
func (t UpdateTask) checkRequest() error {
	before, after := t.Monitor()
	tasks := cmp.Or(t.Collection, "/redfish/v1/TaskService/Tasks") + "/"
	apart := !strings.HasPrefix(before, tasks) && !strings.HasPrefix(tasks, before)
	return cmp.Or(word("/task/payload", cmp.Or(t.Payload, PayloadShown), taskPayloads),
		refuse(t.Payload != "" && t.before(3), "/task/payload", "given of a type before v1_3_0"),
		refuse(t.Monitors != "" && !strings.HasSuffix(before, "/") || after != "" && after[0] != '/', "/task/monitors",
			"an {id} that is no whole segment"),
		pathAt("/task/monitors", strings.TrimSuffix(before, "/")+after, false),
		refuse(t.Monitors != "" && !strings.HasPrefix(before, "/redfish/v1/"), "/task/monitors", "no path below /redfish/v1/"),
		refuse(t.Monitors != "" && !apart && (before != tasks || after == ""), "/task/monitors",
			"the path of the tasks, or one above or below it that is of no task"),
		refuse(t.Monitors != "" && t.before(2), "/task/monitors", "given of a type before v1_2_0"))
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
	completesActivated   = "activated"
	CompletesApplied     = "applied"
	CompletesTransferred = "transferred"
)

var taskCompletes = []string{"", completesActivated, CompletesApplied, CompletesTransferred}

// UpdateRefusal is one form an update is refused in: an immediate answer in the family's forms, or a Task that ends
// in an exception in a phase, with the messages it holds. Exactly one is given.
type UpdateRefusal struct {
	Now  *UpdateAnswer `yaml:"now,omitempty"`
	Task *TaskRefusal  `yaml:"task,omitempty"`
}

// UpdateAnswer is an answer in the family's forms.
type UpdateAnswer struct {
	// Status is its HTTP status.
	Status int `yaml:"status,omitempty"`
	// Form is that of its body: `redfish`, an error object, or `empty`, none.
	Form profile.Form `yaml:"form,omitempty"`
	// Message is the id of a Redfish body's message, without its registry prefix.
	Message string `yaml:"messageId,omitempty"`
	// MessageArgs are the arguments of the message as they are written, one for each of its places and at most 8, each cut
	// to 256 bytes in the answer. Where not given the message shows its places as `%1` and on.
	MessageArgs []string `yaml:"messageArgs,omitempty"`
}

// checkArgs holds the arguments of a, where it gives any, to texts of a body's message, within their bound.
func (a UpdateAnswer) checkArgs() error {
	return cmp.Or(refuse(a.MessageArgs != nil && a.Form != profile.Redfish, "/messageArgs", "given with no message to fill"),
		refuse(len(a.MessageArgs) > maxMessageArgs, "/messageArgs", "more than 8 items"), texts("messageArgs", a.MessageArgs))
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
		t.checkRequest(),
		refuse(len(f.Refusals) > maxCapEntries, "/refusals", "more than 64 entries"),
		fault.Values("refusals", f.Refusals, func(n string, r UpdateRefusal) error {
			return cmp.Or(refuse(!IsName(n) || len(n) > maxCapValue, "", noID), r.check(),
				refuse(t.Completes == CompletesTransferred && r.Task != nil && slices.Contains(updatePhases[2:], r.Task.Phase),
					"/task/phase", "after the image has arrived, where the task is done"))
		}),
		stated("/mismatch", f.Mismatch), stated("/busy", f.Busy), stated("/tooLarge", f.TooLarge),
		stated("/fetchFailed", f.FetchFailed), stated("/targets", f.Targets),
		refuse(f.FetchFailed != "" && f.Fetch == nil, "/fetchFailed", "given with no fetch"), f.checkTargetFirmware(),
		fault.Under(f.Fetch.check(), "fetch"),
		fault.Under(f.Phases.check(), "phases"), word("/task/completes", t.Completes, taskCompletes),
		refuse(t.Completes != "" && f.Phases == nil, "/task/completes", "given with no phases"),
		refuse((t.Completes == CompletesApplied || t.Completes == CompletesTransferred) && f.Phases != nil &&
			f.Phases.Activate.State != "", "/phases/activate/state", "given, where the task is done before its image waits"),
		fault.Values("task/messages", t.Messages, func(id string, m TaskMessage) error {
			return cmp.Or(refuse(!slices.Contains(shown, id), "", "a message that no update shows"), m.check())
		}), f.checkLock(),
		refuse(f.Requires != nil && len(f.Requires) == 0 || len(f.Requires) > maxCapEntries, "/requires",
			"empty, or more than 64 entries"),
		fault.Each("requires", f.Requires, func(r UpdateRequirement) error {
			return refuse(f.Refusals[r.Refusal] == (UpdateRefusal{}), "/refusal", "no refusal that refusals states")
		}))
}

func (f *FirmwareUpdate) checkTargetFirmware() error {
	if f.TargetFirmware == nil {
		return nil
	}
	n := len(f.TargetFirmware)
	return cmp.Or(refuse(n == 0 || n > maxCapEntries, "/targetFirmware", "empty, or more than 64 entries"),
		refuse(f.Targets == "", "/targetFirmware", "given with no targets"),
		fault.Values("targetFirmware", f.TargetFirmware, func(target string, names FirmwareNames) error {
			for i, n := range names {
				if slices.Contains(names[:i], n) {
					return refuse(true, "/"+strconv.Itoa(i), repeated)
				}
			}
			return cmp.Or(pathAt("", target, true),
				refuse(len(names) == 0 || len(names) > maxCapEntries, "", "no firmware, or more than 64"))
		}))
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
		refuse(f.MaxImage < 0 || f.MaxImage > maxImage, "/maxImage", "outside 0 to 4 GiB"),
		refuse(f.Limit < 0 || f.Limit > maxFetchLimit, "/limit", "below zero, or over "+maxFetchLimit.String()))
}

func (r UpdateRefusal) check() error {
	if (r.Now == nil) == (r.Task == nil) {
		return refuse(true, "", "not one of now and task")
	}
	if n := r.Now; n != nil {
		return fault.Under(cmp.Or(refuse(n.Status < 100 || n.Status > 599, "/status", "outside 100 to 599"),
			refuse(n.Form != profile.Empty && n.Form != profile.Redfish, "/form", "neither empty nor redfish"),
			refuse(len(n.Message) > maxCapValue, "/messageId", "over 512 bytes"),
			n.checkArgs()), "now")
	}
	return fault.Under(cmp.Or(word("/phase", r.Task.Phase, updatePhases), messages("messages", r.Task.Messages)), "task")
}
