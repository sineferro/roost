// SPDX-License-Identifier: BSD-3-Clause

package heard

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/sineferro/roost/format/seriesfile"
)

// Result is what a series shows.
type Result struct {
	Rest Rest `json:"rest"`
	// Irregular are the places of the sensors that were calm at rest, and of which an entry or a change came in some rounds of a
	// trouble only, that they did not follow. They swing by themselves too, if seldom: in a trouble that one does not follow, all
	// that tells of it is held for noise.
	Irregular []string  `json:"irregular"`
	Troubles  []Trouble `json:"troubles"`
	// To names what the series is held to, "" for nothing, and Untried are the troubles that only the other of two series has.
	To      string   `json:"to,omitempty"`
	Untried []string `json:"untried,omitempty"`
}

// Rest is what the BMC did by itself, between two captures at rest that follow each other.
type Rest struct {
	Captures int `json:"captures"`
	Entries  int `json:"entries"` // that came
	Shapes   int `json:"shapes"`  // that they have, numbers aside
	// Restless are the places of the sensors that crossed a limit of their own or were named by an entry. Whatever names one of
	// them is held for noise, so that a trouble of such a sensor's own is not seen.
	Restless []string `json:"restless"`
	// Why says, in the words of a trouble's, what is wrong with the captures at rest.
	Why []string `json:"why,omitempty"`
}

// Verdict is what became of a trouble.
type Verdict string

const (
	Said      Verdict = "said"      // something came of it, in every round
	Silent    Verdict = "silent"    // a sensor followed it, and nothing was said
	Unreached Verdict = "unreached" // no sign that the BMC got it
	Void      Verdict = "void"      // the series does not tell
)

// Trouble is one trouble of a series, over its rounds.
type Trouble struct {
	ID      string  `json:"trouble"`
	Fault   string  `json:"fault,omitempty"`
	Of      string  `json:"of,omitempty"`
	Signal  string  `json:"signal,omitempty"`
	Rounds  int     `json:"rounds"`
	Steps   []Step  `json:"steps"`
	Verdict Verdict `json:"verdict"`
	// Why says of a void one what is wrong, in fixed words.
	Why      []string  `json:"why,omitempty"`
	Followed []Reading `json:"followed"` // the sensors that went with it
	Entries  []Heard   `json:"entries"`  // the log entries that came of it
	Changes  []Changed `json:"changes"`  // what else changed with it
	Aside    Aside     `json:"aside"`
	// Held is how it compares to what the series is held to, where that is anything.
	Held []Finding `json:"held,omitempty"`
}

// Step is what was done at one step, with the value that each round set.
type Step struct {
	Act    string   `json:"act,omitempty"`
	Values []string `json:"values,omitempty"`
}

// Reading is a sensor that followed a trouble, and the limits that it publishes.
type Reading struct {
	At     string             `json:"at"`
	Limits map[string]float64 `json:"limits,omitempty"`
}

// Heard is an entry that came at Step of every round. A number in its texts that was the reading set at that step in every round
// is {value}, one that is a limit of the sensor's has the limit's name, as {upper-critical}, and any other that is not always the
// same is {?}. A colon and a count after the name are its decimals.
type Heard struct {
	Step int    `json:"step"`
	Log  string `json:"log"`
	Entry
	sensors []string // those that it tells of
}

// Changed is a place that changed at Step of every round, from Was to Is. Either is empty where the place was not there.
type Changed struct {
	Step int    `json:"step"`
	At   string `json:"at"`
	Was  string `json:"was,omitempty"`
	Is   string `json:"is,omitempty"`
}

// Aside counts the entries that came during a trouble and are not its own.
type Aside struct {
	Chatter int `json:"chatter"` // of a shape that came at rest too, or that names a restless sensor
	Once    int `json:"once"`    // not at the same steps in every round
}

// The words of Why.
const (
	whyFirst   = "a log was not read before, so that nothing tells what is new in it"
	whyReused  = "a log gave an entry's id to another entry"
	whyRest    = "no two captures at rest, one right after the other, tell what comes in a log by itself"
	whyCut     = "a log was not read to its end"
	whyUnread  = "a log gave no answer"
	whyLost    = "a log lost entries between two captures"
	whyOne     = "one round alone does not tell an answer from chance"
	whyEnd     = "no round has a capture after the trouble was ended"
	whyMend    = "a change of the first round was not undone by its end"
	whyUnequal = "what names or shows a sensor of this trouble came at other steps in other rounds"
)

// Judge is what a series shows, where shots are of its captures, in order.
func Judge(series []seriesfile.Capture, shots []Shot) Result {
	j := newJudge(series, shots)
	r := Result{Rest: j.atRest(), Irregular: []string{}, Troubles: []Trouble{}}
	tried := troubles(series)
	irregular := map[string]bool{}
	for _, t := range tried {
		_, once := j.judge(t)
		for at := range once {
			irregular[at] = true
		}
	}
	j.irregular = irregular
	r.Irregular = append(r.Irregular, sortedKeys(irregular)...)
	for _, t := range tried {
		judged, _ := j.judge(t)
		r.Troubles = append(r.Troubles, judged)
	}
	return r
}

// judge is a series laid out: what is new in each capture, and what the BMC does by itself.
type judge struct {
	series   []seriesfile.Capture
	shots    []Shot
	names    map[string][]string // the places of the sensors of a name, in words
	came     [][]arrival
	trouble  []map[string]bool // of each capture, why its logs do not tell what came
	quiet    map[string]bool   // the logs that two captures at rest tell what comes in by itself
	chatter  map[string]bool   // the keys of what came at rest
	restless map[string]bool   // sensors
	// irregular are more of them, which a trouble that they follow does not leave out.
	irregular map[string]bool
	moving    map[string]bool // places whose state changed at rest
	spread    map[string]float64
}

// arrival is an entry that a capture is the first to show.
type arrival struct {
	log     string
	entry   Entry
	key     string // the same for all that differ only in their numbers
	sensors []string
	numbers [][]string // of the message, and of each argument
	pieces  [][]string // what stands around those numbers
}

func newJudge(series []seriesfile.Capture, shots []Shot) *judge {
	j := &judge{series: series, shots: shots, names: map[string][]string{}, quiet: map[string]bool{},
		chatter: map[string]bool{}, restless: map[string]bool{}, moving: map[string]bool{}, spread: map[string]float64{}}
	for _, s := range shots {
		for at, sensor := range s.Sensors {
			name := words(sensor.Name)
			if telling(name) && !slices.Contains(j.names[name], at) {
				j.names[name] = append(j.names[name], at)
			}
		}
	}
	logs := map[string]bool{}
	for _, s := range shots {
		for at := range s.Logs {
			logs[at] = true
		}
	}
	last := map[string]reading{}
	for i := range shots {
		j.came, j.trouble = append(j.came, nil), append(j.trouble, map[string]bool{})
		for _, at := range sortedKeys(logs) {
			j.read(i, at, last)
		}
	}
	return j
}

// telling says whether a name tells one sensor from the words that any text may hold.
func telling(name string) bool {
	return strings.Count(name, "_") > 2 || strings.ContainsAny(name, "0123456789")
}

// reading is a log as a capture showed it.
type reading struct {
	capture int
	cut     bool
	entries map[string]Entry // by id
}

// read adds to capture i what came in the log at since the capture before it, and why that is not known where it is not. Last
// has the last reading of each log.
func (j *judge) read(i int, at string, last map[string]reading) {
	s, why := j.shots[i], map[string]bool{}
	defer func() { maps.Copy(j.trouble[i], why) }()
	before, known := last[at]
	log, ok := s.Logs[at]
	if !ok {
		if known || s.unread(at) {
			why[whyUnread] = true
		}
		return
	}
	now := reading{i, log.Cut, make(map[string]Entry, len(log.Entries))}
	last[at] = now
	switch {
	case i == 0:
	case !known:
		why[whyFirst] = true
	case before.capture < i-1:
		why[whyUnread] = true
	case before.cut:
		why[whyCut] = true
	}
	var came []arrival
	kept := false
	for _, e := range log.Entries {
		was, old := before.entries[e.ID]
		twin, twice := now.entries[e.ID]
		if old && !was.Is(e) || twice && !twin.Is(e) {
			why[whyReused] = true
		}
		now.entries[e.ID] = e
		if kept = kept || old; !old {
			came = append(came, j.arrival(at, e))
		}
	}
	if i > 0 && len(why) == 0 {
		j.came[i] = append(j.came[i], came...)
	}
	if len(before.entries) > 0 && !kept {
		why[whyLost] = true
	}
	if log.Cut {
		why[whyCut] = true
	}
	if i > 0 && len(why) == 0 && j.series[i].Rest() && j.series[i-1].Rest() {
		j.quiet[at] = true
	}
}

func (j *judge) arrival(log string, e Entry) arrival {
	a := arrival{log: log, entry: e, sensors: j.named(e)}
	key := []string{log, e.Type, e.Severity, e.MessageID, e.Origin}
	for _, text := range append([]string{e.Message}, e.Args...) {
		pieces, numbers := shape(text)
		a.pieces, a.numbers = append(a.pieces, pieces), append(a.numbers, numbers)
	}
	a.key = fmt.Sprintf("%q %q %q", key, a.sensors, a.pieces)
	return a
}

// named are the sensors that an entry tells of: the origin that it gives, else those whose names stand in its texts, but for a
// name that is a part of a longer one there.
func (j *judge) named(e Entry) []string {
	if at := strings.TrimSuffix(e.Origin, "/"); at != "" {
		for _, places := range j.names {
			if slices.Contains(places, at) {
				return []string{at}
			}
		}
	}
	text := words(e.Message + " " + strings.Join(e.Args, " "))
	var found []string
	for name := range j.names {
		if strings.Contains(text, name) {
			found = append(found, name)
		}
	}
	var out []string
	for _, name := range found {
		if !slices.ContainsFunc(found, func(o string) bool { return o != name && strings.Contains(o, name) }) {
			out = append(out, j.names[name]...)
		}
	}
	slices.Sort(out)
	return out
}

// atRest learns what the BMC does by itself from each two captures at rest that follow each other.
func (j *judge) atRest() Rest {
	r, why := Rest{Restless: []string{}}, map[string]bool{}
	for i, c := range j.series {
		if !c.Rest() {
			continue
		}
		r.Captures++
		maps.Copy(why, j.trouble[i])
		if i == 0 || !j.series[i-1].Rest() {
			continue
		}
		for _, a := range j.came[i] {
			r.Entries++
			j.chatter[a.key] = true
			for _, at := range a.sensors {
				j.restless[at] = true
			}
		}
		for _, c := range j.changes(i) {
			j.moving[c.At] = true
		}
		for at, now := range j.shots[i].Sensors {
			was, ok := j.shots[i-1].Sensors[at]
			if !ok || was.Reading == nil || now.Reading == nil {
				continue
			}
			j.spread[at] = max(j.spread[at], abs(*now.Reading-*was.Reading))
			if was.side() != now.side() {
				j.restless[at] = true
			}
		}
	}
	r.Shapes, r.Why = len(j.chatter), sortedKeys(why)
	for _, s := range j.shots {
		for at := range s.Sensors {
			for state := range j.moving {
				if Of(state, at) {
					j.restless[at] = true
				}
			}
		}
	}
	r.Restless = append(r.Restless, sortedKeys(j.restless)...)
	return r
}

func abs(v float64) float64 { return max(v, -v) }

// side is which of its limits a reading is past.
func (s Sensor) side() string {
	var past []string
	for _, name := range sortedKeys(s.Limits) {
		lower, by := strings.HasPrefix(name, "lower-"), *s.Reading-s.Limits[name]
		if lower && by <= 0 || !lower && by >= 0 {
			past = append(past, name)
		}
	}
	return strings.Join(past, " ")
}

// Of says whether a place of state is the sensor's at.
func Of(state, at string) bool {
	rest, ok := strings.CutPrefix(state, at)
	return ok && (rest == "" || rest[0] == '#' || strings.Contains(at, "#") && rest[0] == '/')
}

// changes are the places whose state differs in capture i from the one before it. Of a resource that came or went it is the
// resource alone, and nothing is said of one that gave no answer in either.
func (j *judge) changes(i int) []Changed {
	was, is := j.shots[i-1], j.shots[i]
	places := maps.Clone(was.State)
	maps.Copy(places, is.State)
	var out []Changed
	for _, at := range sortedKeys(places) {
		resource, _, inside := strings.Cut(at, "#")
		if was.State[at] == is.State[at] || was.unread(resource) || is.unread(resource) ||
			inside && was.State[resource] != is.State[resource] {
			continue
		}
		out = append(out, Changed{At: at, Was: was.State[at], Is: is.State[at]})
	}
	return out
}

// unread says whether a resource, or one above it that leads to it, gave no answer.
func (s Shot) unread(resource string) bool {
	for at := resource; at != ""; at = at[:strings.LastIndexByte(at, '/')] {
		if s.Unread[at] {
			return true
		}
		if !strings.Contains(at, "/") {
			break
		}
	}
	return false
}

// calm says whether a place of state tells of a trouble that the sensors followed go with: it is still at rest, and no noisy
// sensor's.
func (j *judge) calm(at string, followed []string) bool {
	for sensor := range j.restless {
		if Of(at, sensor) {
			return false
		}
	}
	for sensor := range j.irregular {
		if Of(at, sensor) && !slices.Contains(followed, sensor) {
			return false
		}
	}
	return !j.moving[at]
}

// noisy says whether an entry is no answer to a trouble that the sensors followed go with.
func (j *judge) noisy(a arrival, followed []string) bool {
	return j.chatter[a.key] || slices.ContainsFunc(a.sensors, func(at string) bool {
		return j.restless[at] || j.irregular[at] && !slices.Contains(followed, at)
	})
}

// troubles are the captures of each trouble, by round and step, in the order that the troubles began. A last round that was
// broken off is left out.
func troubles(series []seriesfile.Capture) [][][]int {
	var out [][][]int
	index := map[string]int{}
	for i, c := range series {
		if c.Rest() {
			continue
		}
		n, ok := index[c.Trouble]
		if !ok {
			n = len(out)
			index[c.Trouble] = n
			out = append(out, nil)
		}
		if c.Step == 1 {
			out[n] = append(out[n], nil)
		}
		last := len(out[n]) - 1
		out[n][last] = append(out[n][last], i)
	}
	for n, rounds := range out {
		if last := len(rounds) - 1; len(rounds[last]) < len(rounds[0]) {
			out[n] = rounds[:last]
		}
	}
	return out
}

// judge judges a trouble by its rounds, and gives the sensors besides of which something came in some of them only.
func (j *judge) judge(rounds [][]int) (Trouble, map[string]bool) {
	first := j.series[rounds[0][0]]
	t := Trouble{ID: first.Trouble, Fault: first.Fault, Of: first.Of, Signal: first.Signal, Rounds: len(rounds),
		Followed: []Reading{}, Entries: []Heard{}, Changes: []Changed{}}
	for step := range rounds[0] {
		s := Step{Act: j.series[rounds[0][step]].Act}
		for _, round := range rounds {
			if c := j.series[round[step]]; c.Signal != "" {
				s.Values = append(s.Values, c.Value)
			}
		}
		t.Steps = append(t.Steps, s)
	}
	followed := j.followed(rounds)
	last := j.shots[rounds[0][0]]
	for _, at := range followed {
		t.Followed = append(t.Followed, Reading{At: at, Limits: last.Sensors[at].Limits})
	}
	why := map[string]bool{}
	for _, round := range rounds {
		for _, i := range round {
			maps.Copy(why, j.trouble[i])
			why[whyRest] = why[whyRest] || !j.rested(j.shots[i])
		}
	}
	why[whyOne] = len(rounds) == 1
	why[whyEnd] = len(rounds[0]) == 1
	why[whyMend] = why[whyMend] || !j.mended(rounds[0], followed)
	once := j.entries(&t, rounds, followed)
	maps.Copy(once, j.changed(&t, rounds, followed))
	for _, at := range followed {
		why[whyUnequal] = why[whyUnequal] || once[at]
		delete(once, at)
	}
	for _, words := range sortedKeys(why) {
		if why[words] {
			t.Why = append(t.Why, words)
		}
	}
	switch {
	case len(t.Why) > 0:
		t.Verdict = Void
	case len(t.Entries)+len(t.Changes) > 0:
		t.Verdict = Said
	case len(t.Followed) > 0:
		t.Verdict = Silent
	default:
		t.Verdict = Unreached
	}
	return t, once
}

// rested says whether captures at rest tell what comes by itself in each log that s shows.
func (j *judge) rested(s Shot) bool {
	for at := range s.Logs {
		if !j.quiet[at] {
			return false
		}
	}
	return true
}

// mended says whether all that changed in a round was as before by its end.
func (j *judge) mended(round []int, followed []string) bool {
	before, end := j.shots[round[0]-1], j.shots[round[len(round)-1]]
	for _, i := range round {
		for _, c := range j.changes(i) {
			resource, _, _ := strings.Cut(c.At, "#")
			if j.calm(c.At, followed) && !end.unread(resource) && !before.unread(resource) &&
				before.State[c.At] != end.State[c.At] {
				return false
			}
		}
	}
	return true
}

// everyRound sorts what came in the rounds of a trouble: what has the same steps in every one of them, and what does not.
func everyRound[T any](rounds []map[string]map[int]T) (always, once []string) {
	all := map[string]bool{}
	for _, r := range rounds {
		for key := range r {
			all[key] = true
		}
	}
	for _, key := range sortedKeys(all) {
		steps := sortedInts(rounds[0][key])
		if slices.ContainsFunc(rounds, func(r map[string]map[int]T) bool { return !slices.Equal(sortedInts(r[key]), steps) }) {
			once = append(once, key)
		} else {
			always = append(always, key)
		}
	}
	return always, once
}

func put[T any](r map[string]map[int]T, key string, step int, v T) {
	if r[key] == nil {
		r[key] = map[int]T{}
	}
	if _, ok := r[key][step]; !ok {
		r[key][step] = v
	}
}

// entries gives t the entries that are its own, and says which sensors those name that did not come in every round. Where a
// capture does not tell what came, that says nothing of a sensor.
func (j *judge) entries(t *Trouble, rounds [][]int, followed []string) map[string]bool {
	came, counts := make([]map[string]map[int]arrival, len(rounds)), map[string]int{}
	for r, round := range rounds {
		came[r] = map[string]map[int]arrival{}
		for step, i := range round {
			for _, a := range j.came[i] {
				if j.noisy(a, followed) {
					t.Aside.Chatter++
					continue
				}
				counts[a.key]++
				put(came[r], a.key, step, a)
			}
		}
	}
	always, once := everyRound(came)
	for _, key := range always {
		for _, step := range sortedInts(came[0][key]) {
			of := make([]arrival, len(rounds))
			for r := range rounds {
				of[r] = came[r][key][step]
			}
			t.Entries = append(t.Entries, Heard{Step: step + 1, Log: of[0].log,
				Entry: j.template(of, rounds, step, followed), sensors: of[0].sensors})
		}
	}
	slices.SortStableFunc(t.Entries, func(a, b Heard) int { return cmp.Compare(a.Step, b.Step) })
	named := map[string]bool{}
	untold := slices.ContainsFunc(slices.Concat(rounds...), func(i int) bool { return len(j.trouble[i]) > 0 })
	for _, key := range once {
		t.Aside.Once += counts[key]
		if untold {
			continue
		}
		for _, r := range came {
			for _, a := range r[key] {
				for _, at := range a.sensors {
					named[at] = true
				}
			}
		}
	}
	return named
}

// changed gives t the changes that are its own, and says which sensors those are of that did not come in every round.
func (j *judge) changed(t *Trouble, rounds [][]int, followed []string) map[string]bool {
	came := make([]map[string]map[int]Changed, len(rounds))
	for r, round := range rounds {
		came[r] = map[string]map[int]Changed{}
		for step, i := range round {
			for _, c := range j.changes(i) {
				if j.calm(c.At, followed) {
					put(came[r], strings.Join([]string{c.At, c.Was, c.Is}, "\x00"), step, c)
				}
			}
		}
	}
	always, once := everyRound(came)
	for _, key := range always {
		for _, step := range sortedInts(came[0][key]) {
			c := came[0][key][step]
			c.Step = step + 1
			t.Changes = append(t.Changes, c)
		}
	}
	slices.SortStableFunc(t.Changes, func(a, b Changed) int { return cmp.Compare(a.Step, b.Step) })
	named := map[string]bool{}
	for _, key := range once {
		at, _, _ := strings.Cut(key, "\x00")
		for sensor := range j.shots[rounds[0][0]-1].Sensors {
			if Of(at, sensor) {
				named[sensor] = true
			}
		}
	}
	return named
}

// followed are the sensors that went with a trouble: those that show each value that its signal was set to, or, where none
// does, those that rose and fell at the same steps of every round, by more than they move at rest.
func (j *judge) followed(rounds [][]int) []string {
	var show, move []string
	for _, at := range sortedKeys(j.shots[rounds[0][0]-1].Sensors) {
		if j.shows(at, rounds) {
			show = append(show, at)
		} else if !j.restless[at] && j.moves(at, rounds) {
			move = append(move, at)
		}
	}
	if len(show) > 0 {
		return show
	}
	return move
}

func (j *judge) shows(at string, rounds [][]int) bool {
	values := map[float64]bool{}
	for _, i := range slices.Concat(rounds...) {
		v, err := strconv.ParseFloat(j.series[i].Value, 64)
		if err != nil {
			continue
		}
		if s := j.shots[i].Sensors[at]; s.Reading == nil || !near(*s.Reading, v) {
			return false
		}
		values[v] = true
	}
	return len(values) > 1
}

func (j *judge) moves(at string, rounds [][]int) bool {
	up, down := false, false
	for step := range rounds[0] {
		least, most := 0.0, 0.0
		for r, round := range rounds {
			i := round[step]
			was, is := j.shots[i-1].Sensors[at].Reading, j.shots[i].Sensors[at].Reading
			if was == nil || is == nil {
				return false
			}
			by := *is - *was
			if r == 0 {
				least, most = by, by
			}
			least, most = min(least, by), max(most, by)
		}
		up, down = up || least > 2*j.spread[at], down || most < -2*j.spread[at]
	}
	return up && down
}

// template is the entry that of, the same one in each round, has in common, with its numbers named.
func (j *judge) template(of []arrival, rounds [][]int, step int, followed []string) Entry {
	e := of[0].entry
	e.ID, e.Created = "", ""
	e.Args = nil
	for text, pieces := range of[0].pieces {
		names := make([]string, len(of[0].numbers[text]))
		for n := range names {
			written := make([]string, len(of))
			for r := range of {
				written[r] = of[r].numbers[text][n]
			}
			names[n] = j.name(written, cmp.Or(strings.Join(of[0].sensors, "\x00"), strings.Join(followed, "\x00")), rounds, step)
		}
		filled := fill(pieces, names)
		if text == 0 {
			e.Message = filled
		} else {
			e.Args = append(e.Args, filled)
		}
	}
	return e
}

// name is what a number is, by how each round wrote it at a step. Sensors are the places whose limits it may be, a zero byte
// between them.
func (j *judge) name(written []string, sensors string, rounds [][]int, step int) string {
	value, limit := true, ""
	for r, text := range written {
		n, err := strconv.ParseFloat(text, 64)
		v, unset := strconv.ParseFloat(j.series[rounds[r][step]].Value, 64)
		value = value && err == nil && unset == nil && near(n, v)
	}
	for at := range strings.SplitSeq(sensors, "\x00") {
		for _, name := range sortedKeys(j.shots[rounds[0][step]].Sensors[at].Limits) {
			if limit == "" && !slices.ContainsFunc(written, func(text string) bool {
				n, err := strconv.ParseFloat(text, 64)
				return err != nil || n != j.shots[rounds[0][step]].Sensors[at].Limits[name]
			}) {
				limit = name
			}
		}
	}
	same := !slices.ContainsFunc(written, func(text string) bool { return text != written[0] })
	switch {
	case value && limit == "":
		return "{value" + decimals(written[0]) + "}"
	case limit != "" && !value:
		return "{" + limit + decimals(written[0]) + "}"
	case !same || value:
		return "{?}"
	}
	return written[0]
}

func sortedKeys[V any](m map[string]V) []string { return slices.Sorted(maps.Keys(m)) }

func sortedInts[V any](m map[int]V) []int { return slices.Sorted(maps.Keys(m)) }
