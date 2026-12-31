// SPDX-License-Identifier: BSD-3-Clause

package characterize

import (
	"cmp"
	"fmt"
	"maps"
	"path"
	"slices"
	"strconv"
	"strings"

	"github.com/sineferro/libhootl/encoding/jsondoc"
	"github.com/sineferro/roost/internal/heard"
	"github.com/sineferro/roost/platform"
	rowform "github.com/sineferro/roost/platform/binding"
	"github.com/sineferro/roost/platform/statekey"
	"github.com/sineferro/roost/start/admission"
	"github.com/sineferro/roost/start/quantity"
)

// The classes of what a series has a roost state.
const (
	classLimit  = "limit"      // the number of a limit, or the hysteresis
	classRow    = "row"        // what a sensor or a resource shows
	classAlarm  = "alarm"      // what a log says, or a health becomes, at something of the machine
	classHealth = "health"     // the health of a part or a computer, where nothing can state it
	classWords  = "log-entry"  // an entry of a log
	classStand  = "stand-in"   // the words of DMTF's that are not the firmware's
	classOther  = "unassigned" // what came and is of nothing that a roost can state
)

const whyBrace = "a text of the entry has a brace, which a roost reads as the start of a placeholder: write the entry by hand"

// whyStray is what is to know of an entry that tells of another sensor.
const whyStray = "it tells of a sensor that did not follow the trouble, so it may have come by chance in each round: take more " +
	"rounds, or leave it out"

// whyUnreached is why what a roost states is left as it is where a BMC did not say it.
const whyUnreached = "nothing shows that the BMC got the trouble, so what the roost states of it is neither right nor wrong " +
	"here: tell why no sensor followed"

// Propose is the fragments that would have the set, and its hardware file, state what the series shows of each trouble that
// differs from what they state. Each reads the roost as those before it leave it. The fragments of a trouble go together. They
// hold the texts of the log entries, which are as private as the captures.
func (s SeriesRead) Propose(req Request, set string) ([]Proposals, error) {
	h, err := s.holding(req, set)
	if err != nil {
		return nil, err
	}
	defer h.p.o.close()
	var out []Proposals
	for _, t := range s.Troubles {
		if err := h.load(); err != nil || h.set == nil {
			return nil, ErrSet
		}
		t.Held = h.held(t)
		if (heard.Result{Troubles: []heard.Trouble{t}}).Differences() == 0 {
			continue
		}
		w := &writer{holding: h, t: t}
		w.trouble()
		h.p.out = nil
		h.p.putAll(w.admitted()...)
		if h.p.err != nil {
			return nil, h.p.err
		}
		if t.Verdict != heard.Unreached {
			if err := h.left(t); err != nil {
				return nil, err
			}
		}
		out = append(out, Proposals{Capture: t.ID, Fragments: h.p.out})
	}
	return out, nil
}

// left adds a judgement of what the fragments of t do not close.
func (h *holding) left(t heard.Trouble) error {
	if err := h.load(); err != nil || h.set == nil {
		return ErrSet
	}
	t.Held = h.held(t)
	n := heard.Result{Troubles: []heard.Trouble{t}}.Differences()
	if n == 0 {
		return nil
	}
	f := Fragment{Class: classOther, Count: n, File: h.file}
	for _, d := range t.Held {
		if slices.Contains([]heard.Class{heard.Unheard, heard.Unstated, heard.Otherwise}, d.Class) {
			f.Judgements = append(f.Judgements, fmt.Sprintf("this is left to state by hand: %s at step %d, %s", d.Class, d.Step,
				shown(d.At)))
		}
	}
	h.p.out = append(h.p.out, f)
	return nil
}

// writer makes the fragments of one trouble.
type writer struct {
	*holding
	t     heard.Trouble
	out   []Fragment
	rows  List
	ruled []string            // names given to rules and alarms by the trouble
	logs  []platform.AlarmLog // what the entries proposed of the alarm at hand are named by
	need  []string            // the places that the capture of the set has to show
}

func (w *writer) hardware() string { return "platforms/" + w.tree + "/hardware.yaml" }

func (w *writer) add(f Fragment) { w.out = append(w.out, f) }

// judge adds a judgement of n findings that nothing is proposed for.
func (w *writer) judge(class string, n int, file, why string) {
	w.add(Fragment{Class: class, Count: n, File: file, Judgements: []string{why}})
}

// trouble makes the fragments of all that differs.
func (w *writer) trouble() {
	if w.t.Verdict == heard.Unreached {
		w.judge(classOther, len(w.t.Held), w.file, whyUnreached)
		return
	}
	if w.t.Signal != "" {
		w.followed()
		passings, other := w.t.Passings()
		names := w.limits(passings)
		for _, p := range passings {
			name := names[p.Limit] + "-" + p.Limit
			k := statekey.Limit(w.t.Signal, p.Limit)
			w.logs = nil
			w.entries(name, turn{step: p.Step, LogChange: platform.LogChange{Key: k}}, p.On, w.near(p))
			if p.Back > 0 {
				w.entries(name+cleared, turn{step: p.Back, LogChange: platform.LogChange{Key: k, Gone: true}}, p.Off, w.back(p))
			}
			w.alarm(name, Map{{"past", w.t.Signal + "." + p.Limit}}, w.healths(p, k))
		}
		w.others(other)
		w.silent(passings)
	} else {
		k := statekey.Faulted(w.t.Of, statekey.FaultAbsent)
		last := len(w.t.Steps)
		at := func(step int) (out []heard.Heard) {
			for _, e := range w.t.Entries {
				if e.Step == step {
					out = append(out, e)
				}
			}
			return out
		}
		w.entries(w.t.ID, turn{step: 1, LogChange: platform.LogChange{Key: k}}, at(1), w.t.Steps[0].Act)
		w.entries(w.t.ID+cleared, turn{step: last, LogChange: platform.LogChange{Key: k, Gone: true}}, at(last),
			w.t.Steps[last-1].Act)
		w.alarm(w.t.ID, Map{{"key", k.String()}}, w.healths(heard.Passing{Step: 1}, k))
	}
	if len(w.rows) > 0 {
		w.add(Fragment{Class: classRow, Count: len(w.rows), File: w.file, At: "/stated", Value: w.rows})
	}
}

// alarm has what waits for when say the entries that were just proposed, and worsen healths, by the owner of each.
func (w *writer) alarm(name string, when Map, healths map[string]string) {
	var logs List
	for _, l := range w.logs {
		logs = append(logs, logMap(l))
	}
	add := func(name string, v Map) {
		w.add(Fragment{Class: classAlarm, Count: 1, File: w.hardware(), At: alarmsAt + jsondoc.Escape(w.free(name)), Value: v})
	}
	owners := slices.Sorted(maps.Keys(healths))
	health := func(owner string) Member { return Member{"health", Map{{"of", owner}, {"is", healths[owner]}}} }
	if len(logs) > 0 {
		v := Map{{"when", when}}
		if len(owners) == 1 {
			v, owners = append(v, health(owners[0])), nil
		}
		add(name, append(v, Member{"log", logs}))
	}
	for _, owner := range owners {
		add(name+"-"+owner, Map{{"when", when}, health(owner)})
	}
}

const alarmsAt = "/alarms/"

func logMap(l platform.AlarmLog) Map {
	m := Map{{"in", l.In}}
	if l.Entry != "" {
		m = append(m, Member{"entry", l.Entry})
	}
	if l.Clear != "" {
		m = append(m, Member{"clear", l.Clear})
	}
	if l.Standing {
		m = append(m, Member{"standing", true})
	}
	return m
}

// says has the alarm at hand name an entry of a log, beside the one that tells of its other end.
func (w *writer) says(log, id string, gone bool) {
	for i := range w.logs {
		l := &w.logs[i]
		if end := map[bool]*string{false: &l.Entry, true: &l.Clear}[gone]; l.In == log && *end == "" {
			*end = id
			return
		}
	}
	l := platform.AlarmLog{In: log, Entry: id}
	if gone {
		l.Entry, l.Clear = "", id
	}
	w.logs = append(w.logs, l)
}

// cleared ends the name of an entry that says that something is over.
const cleared = "-clear"

// row has a place show a source, where no row does yet.
func (w *writer) row(at, source, form string) {
	if r, bound := w.bound[at]; bound {
		if string(r.Source) != source {
			w.judge(classRow, 1, w.file, fmt.Sprintf("row %d of stated has %s show %s, and the series shows it to be %s: "+
				"settle it by hand", r.Index, shown(at), shown(string(r.Source)), source))
		}
		return
	}
	if shown(at) != at || strings.ContainsAny(at, "{}[]") {
		w.judge(classRow, 1, w.file, unprinted)
		return
	}
	m := Map{{"at", at}, {"source", source}}
	if form != "" {
		m = append(m, Member{"form", form})
	}
	if !slices.ContainsFunc(w.rows, func(v any) bool { return memberOf(v.(Map), "at") == at }) {
		w.rows, w.need = append(w.rows, m), append(w.need, at)
	}
}

// followed has each sensor that followed the signal show it.
func (w *writer) followed() {
	for _, f := range w.t.Followed {
		w.row(w.s.calm.Sensors[f.At].Reads, "q:"+w.t.Signal, string(rowform.AsCaptured))
	}
}

// near says where a limit is, and back where it is over, by the nearest readings.
func (w *writer) near(p heard.Passing) string {
	return fmt.Sprintf("past it at %s and not at %s", plainNumber(p.Passed), plainNumber(p.Short))
}

func (w *writer) back(p heard.Passing) string {
	if p.Stood == nil {
		return "over at " + plainNumber(*p.Over)
	}
	return fmt.Sprintf("over at %s and not at %s", plainNumber(*p.Over), plainNumber(*p.Stood))
}

// ruleOf is the name of the rule of limits of the signal, "" for none.
func (w *writer) ruleOf() string { return w.hw.Limited()[w.t.Signal] }

// free is a name that no rule or alarm of the hardware file has, made of name.
func (w *writer) free(name string) string {
	out := name
	for n := 2; ; n++ {
		_, limit := w.hw.Limits[out]
		_, alarm := w.hw.Alarms[out]
		if !limit && !alarm && !slices.Contains(w.ruled, out) {
			w.ruled = append(w.ruled, out)
			return out
		}
		out = name + "-" + strconv.Itoa(n)
	}
}

// limits has the hardware file state the limits that were passed, and gives the name of the rule of each.
func (w *writer) limits(passings []heard.Passing) map[string]string {
	names := map[string]string{}
	if len(passings) == 0 {
		return names
	}
	name := w.ruleOf()
	rule := w.hw.Limits[name]
	why := map[string][]string{}
	for _, p := range passings {
		says := p.Limit + ": " + w.near(p)
		if p.Published {
			says += ", and the sensor publishes " + plainNumber(p.Number)
		} else {
			says += ". The sensor publishes no number, so the nearest reading that passed is given"
		}
		why[p.Limit] = []string{says}
	}
	hysteresis, whyBack := w.hysteresis(passings)
	at := "/limits/" + jsondoc.Escape(name)
	if name == "" {
		name = w.free(w.t.ID)
		f := Fragment{Class: classLimit, Count: len(passings), File: w.hardware(), At: "/limits/" + jsondoc.Escape(name)}
		v := Map{{"of", w.t.Signal}, {"from", platform.Captured}}
		for _, word := range statekey.Limits {
			for _, p := range passings {
				if p.Limit == word {
					v = append(v, Member{word, Raw(plainNumber(p.Number))})
					f.Judgements = append(f.Judgements, why[word]...)
				}
			}
		}
		if hysteresis > 0 {
			v = append(v, Member{"hysteresis", Raw(plainNumber(hysteresis))})
		}
		f.Value, f.Judgements = v, append(f.Judgements, whyBack...)
		if more := w.untried(passings); more != "" {
			f.Judgements = append(f.Judgements, more)
		}
		w.add(f)
	} else {
		holed := ""
		if strings.Contains(rule.Of, "{") {
			holed = "the rule is of every signal that " + rule.Of + " fits, and the series is of " + w.t.Signal
		}
		set := func(key string, had bool, number int64, why ...string) {
			if holed != "" {
				why = append(why, holed)
			}
			w.add(Fragment{Class: classLimit, Count: 1, File: w.hardware(), At: at + "/" + key, Replace: had,
				Value: Raw(plainNumber(number)), Judgements: why})
		}
		for _, p := range passings {
			n := rule.Number(p.Limit)
			had := n != (platform.LimitNumber{})
			v, ok := int64(0), false
			if had {
				v, ok = w.number(w.t.Signal, platform.StatedLimit{Limit: p.Limit, Number: n})
			}
			if !ok || !p.Fits(v) {
				set(p.Limit, had, p.Number, why[p.Limit]...)
			}
		}
		for _, l := range w.otherNumbers(w.t, passings) {
			v, _, _ := w.shows(w.t, l)
			set(l, true, v, "the sensor publishes "+plainNumber(v)+". The series did not pass it")
		}
		if h := rule.Hysteresis.Value(); !w.holds(passings, h) {
			set("hysteresis", rule.Hysteresis != (platform.LimitNumber{}), hysteresis, whyBack...)
		}
	}
	for _, p := range passings {
		names[p.Limit] = name
		for _, f := range w.t.Followed {
			if at := w.s.calm.Sensors[f.At].Shows[p.Limit]; at != "" {
				w.row(at, statekey.LimitNumber(w.t.Signal, p.Limit).String(), string(rowform.AsCaptured))
			}
			if slices.ContainsFunc(w.t.Changes, func(c heard.Changed) bool { return c.At == heard.HealthOf(f.At) }) {
				w.row(heard.HealthOf(f.At), string(rowform.LimitPrefix)+w.t.Signal, "")
			}
		}
	}
	return names
}

// untried says which limits the sensor publishes that the series did not pass.
func (w *writer) untried(passings []heard.Passing) string {
	var more []string
	for _, word := range statekey.Limits {
		if v, _, ok := w.shows(w.t, word); ok &&
			!slices.ContainsFunc(passings, func(p heard.Passing) bool { return p.Limit == word }) {
			more = append(more, word+" "+plainNumber(v))
		}
	}
	if len(more) == 0 {
		return ""
	}
	return "the sensor publishes " + strings.Join(more, ", ") + " too, which this trouble did not pass, so it is left out"
}

// holds says whether a hysteresis is what the rounds show of each limit.
func (w *writer) holds(passings []heard.Passing, hysteresis int64) bool {
	for _, p := range passings {
		if least, under, ok := p.Hysteresis(); ok && (hysteresis < least || hysteresis >= under) {
			return false
		}
	}
	return true
}

// hysteresis is the least that all limits passed allow, and what is known of it.
func (w *writer) hysteresis(passings []heard.Passing) (int64, []string) {
	var why []string
	most := int64(0)
	for _, p := range passings {
		least, under, ok := p.Hysteresis()
		if !ok {
			why = append(why, p.Limit+": nothing tells how far back it is over, so no hysteresis is given for it")
			continue
		}
		most = max(most, least)
		says := fmt.Sprintf("%s: %s, so the hysteresis is from %s to under %s, and the least is given", p.Limit, w.back(p),
			plainNumber(least), plainNumber(under))
		if p.Stood == nil {
			says = fmt.Sprintf("%s: %s, and nothing between was tried, so the hysteresis is anything under %s, and none is given",
				p.Limit, w.back(p), plainNumber(under))
		}
		why = append(why, says)
	}
	if !w.holds(passings, most) {
		why = append(why, "no one hysteresis is that of every limit here, and a rule has one: settle it by hand")
	}
	return most, why
}

// others judges the entries that came at no limit.
func (w *writer) others(entries []heard.Heard) {
	if len(entries) > 0 {
		w.judge(classOther, len(entries), w.file, "entries that came at a reading which passes no limit that the sensor "+
			"publishes: tell by hand what they are of")
	}
}

// logOf is the name and the model of the log whose entries are at a path.
func (w *writer) logOf(at string) (string, platform.LogModel, bool) {
	if l := w.set.Capabilities.EventLog; l != nil {
		for _, name := range slices.Sorted(maps.Keys(l.Logs)) {
			if w.entriesAt(name) == at {
				return name, l.Logs[name], true
			}
		}
	}
	return "", platform.LogModel{}, false
}

const logsAt = "/capabilities/event-log/logs/"

// at the change c the logs say what the set has them say; entries has them say what was heard. From tells where.
func (w *writer) entries(name string, c turn, said []heard.Heard, from string) {
	var states []told
	for r := range w.t.Rounds {
		if len(w.t.Steps[c.step-1].Values) > r {
			c.Text = w.t.Steps[c.step-1].Values[r]
		}
		if rule, ok := w.hw.LimitsOf(c.Key.Owner()); ok && c.Key.Class() == statekey.LimitKey {
			n, _ := w.number(c.Key.Owner(), platform.StatedLimit{Limit: c.Key.Name(), Number: rule.Number(c.Key.Name())})
			c.Limit = plainNumber(n)
		}
		here := w.takes(c)
		if r == 0 {
			states = here
			continue
		}
		for i := range states {
			states[i].rounds = append(states[i].rounds, here[i].rounds...)
		}
	}
	said = slices.DeleteFunc(slices.Clone(said), func(e heard.Heard) bool {
		i := slices.IndexFunc(states, func(s told) bool { return w.entriesAt(s.log) == e.Log && same(w.t, e, s.rounds) })
		if i >= 0 {
			states = slices.Delete(states, i, i+1)
		}
		return i >= 0
	})
	limit := ""
	if c.Key.Class() == statekey.LimitKey {
		limit = c.Key.Name()
	}
	used := map[string]bool{}
	for _, e := range said {
		w.entry(name, limit, c, e, &states, used, from)
	}
	for _, s := range states {
		w.unsaid(s)
	}
}

// entry has a log say e at the change c, in place of one of states that says otherwise, or beside them.
func (w *writer) entry(name, limit string, c turn, e heard.Heard, states *[]told, used map[string]bool, from string) {
	log, model, modelled := w.logOf(e.Log)
	if !modelled {
		// The fragments before it may have made the log.
		for _, f := range w.out {
			if made := strings.TrimPrefix(f.At, logsAt); f.Class == classWords && made != f.At && !strings.Contains(made, "/") {
				if v, ok := f.Value.(Map); ok && memberOf(v, "service") == strings.TrimSuffix(e.Log, entriesOf) {
					log = made
				}
			}
		}
	}
	value, why := w.words(e, limit, from)
	if w.t.Stray(e) {
		why = append(why, whyStray)
	}
	f := Fragment{Class: classWords, Count: 1, File: w.file, Judgements: why}
	id := name
	taken := func(id string) bool {
		_, there := model.Entries[id]
		return used[e.Log+id] || there
	}
	for i, s := range *states {
		if s.log == log && !s.stands && w.alone(s) {
			f.Replace, id = true, s.name
			*states = slices.Delete(slices.Clone(*states), i, i+1)
			break
		}
	}
	for n := 2; !f.Replace && taken(id); n++ {
		id = name + "-" + strconv.Itoa(n)
	}
	used[e.Log+id] = true
	replaced := f.Replace
	f.Value = value
	if value == nil {
		f.Value, f.Replace = nil, false
	}
	service, plain := strings.CutSuffix(e.Log, entriesOf)
	switch {
	case !plain || shown(service) != service:
		f.Value, f.Judgements = nil, append(f.Judgements, "the entries lie at "+shown(e.Log)+", which is under no log service "+
			"that "+
			"can be named: state the log by hand")
	case log == "" && f.Value != nil:
		log = w.logName(path.Base(service))
		f.At = logsAt + log
		f.Value = Map{{"service", service}, {"capacity", 512}, {"full", "wrap"}, {"entries", Map{{id, value}}}}
		f.Judgements = append(f.Judgements, "the series does not tell how many entries the log holds, nor what it does when it "+
			"is "+
			"full: 512 and wrap are guesses")
		w.need = append(w.need, service)
		w.add(f)
		w.says(log, id, c.Gone)
		return
	}
	if f.Value != nil && !replaced {
		w.says(log, id, c.Gone)
	}
	f.At = logsAt + log + "/entries/" + jsondoc.Escape(id)
	w.add(f)
}

// alone says whether nothing but the one key of the series has the log say the entry s, which can so be written anew.
func (w *writer) alone(s told) bool {
	names := 0
	for _, a := range w.hw.Alarms {
		for _, l := range a.Log {
			if l.In == s.log && (l.Entry == s.name || l.Clear == s.name) {
				names++
			}
		}
	}
	return names == 1 && w.hw.Alarms[s.alarm].Pattern() == s.key.String() &&
		len(w.set.Capabilities.EventLog.Logs[s.log].Entries[s.name].On) == 0
}

// logName is a name for a log that no log of the set has, of the last part of its path.
func (w *writer) logName(last string) string {
	name := strings.ToLower(last)
	if !platform.IsName(name) {
		name = "log"
	}
	out := name
	for n := 2; ; n++ {
		held := false
		if l := w.set.Capabilities.EventLog; l != nil {
			_, held = l.Logs[out]
		}
		if !held && !slices.ContainsFunc(w.out, func(f Fragment) bool { return f.At == logsAt+out }) {
			return out
		}
		out = name + "-" + strconv.Itoa(n)
	}
}

// words is the entry e as a set states it, nil where it cannot.
func (w *writer) words(e heard.Heard, limit string, from string) (any, []string) {
	var why []string
	braced := false
	put := func(text string) string {
		if strings.ContainsAny(named.ReplaceAllString(text, ""), "{}") {
			braced = true
		}
		return named.ReplaceAllStringFunc(text, func(at string) string {
			m := named.FindStringSubmatch(at)
			decimals, _ := strconv.Atoi(m[2])
			switch {
			case m[1] == "?":
				why = append(why, "a number of the text is another each time, and none that was set: 0 stands for it")
				return "0"
			case (m[1] == "value" || m[1] == limit) && decimals <= 6:
				if m[1] == limit {
					m[1] = "limit"
				}
				return fmt.Sprintf("{%s:%d}", m[1], decimals)
			case m[1] == "value":
				why = append(why, "the firmware writes the reading with more decimals than a roost can: it has 6 here")
				return "{value:6}"
			}
			return writtenIn(w.t, e, at, 0)
		})
	}
	v := Map{{"entryType", cmp.Or(e.Type, "Event")}}
	if e.Severity == "" {
		why = append(why, "the firmware gives the entry no severity, and a roost has to: OK is a guess")
	}
	v = append(v, Member{"severity", cmp.Or(e.Severity, "OK")}, Member{"message", put(e.Message)})
	if e.MessageID != "" {
		v = append(v, Member{"messageId", e.MessageID})
	}
	if len(e.Args) > 0 {
		var args List
		for _, a := range e.Args {
			args = append(args, put(a))
		}
		v = append(v, Member{"messageArgs", args})
	}
	if e.Origin != "" {
		v = append(v, Member{"origin", strings.TrimSuffix(e.Origin, "/")})
	}
	if braced {
		return nil, []string{whyBrace}
	}
	return append(v, Member{"from", "series, " + w.t.ID + ": " + from}), why
}

// unsaid is an entry that the set has a log say at something at which the firmware did not. A stand-in goes; what a file states
// by hand is for a hand to take out.
func (w *writer) unsaid(s told) {
	if !s.stands {
		w.judge(classWords, 1, w.file, "the log "+s.log+" says "+s.name+" there, and the firmware did not: take the "+
			"entry out by hand, or tell why it was not heard")
		return
	}
	a, at := w.hw.Alarms[s.alarm], alarmsAt+jsondoc.Escape(s.alarm)+"/log"
	if i := slices.IndexFunc(w.out, func(f Fragment) bool { return f.At == at }); i >= 0 {
		w.out[i].Count++
		return
	}
	left := List{}
	for _, l := range a.Log {
		if l.In != s.log || !l.StandsIn() {
			left = append(left, logMap(l))
		}
	}
	f := Fragment{Class: classStand, Count: 1, File: w.hardware(), At: at, Replace: true, Value: left,
		Judgements: []string{"the firmware does not say what stands in for it at " + s.alarm}}
	if a.OfLimit() && strings.Contains(a.Pattern(), "{") {
		f.Judgements = append(f.Judgements, "it spoke for every signal that "+a.When.Past+" fits, and the series is of "+
			w.t.Signal)
	}
	w.out = append([]Fragment{f}, w.out...)
}

// silent takes out the stand-ins of what the set states at limits of which the BMC told nothing.
func (w *writer) silent(passings []heard.Passing) {
	for _, s := range w.tells(w.t) {
		told := slices.ContainsFunc(passings, func(p heard.Passing) bool {
			return s.key == statekey.Limit(w.t.Signal, p.Limit) && (!s.gone || p.Back > 0)
		})
		if !told {
			w.unsaid(s)
		}
	}
}

// healths are the parts and computers whose health changed, beside the sensor, while k is there, each with how bad it is, but for
// those that the hardware file has an alarm for.
func (w *writer) healths(p heard.Passing, k statekey.Key) map[string]string {
	owners := map[string]string{} // by the owner of a rule, how bad it is
	var after []heard.Changed
	for _, c := range w.t.Changes {
		if c.Step != p.Step || slices.ContainsFunc(w.t.Followed,
			func(f heard.Reading) bool { return heard.HealthOf(f.At) == c.At }) {
			continue
		}
		resource, pointer, _ := strings.Cut(c.At, "#")
		if pointer == "/Status/HealthRollup" {
			after = append(after, c)
			continue
		}
		is := strings.ToLower(c.Is)
		owner := w.ownerOf(c.At, resource)
		if pointer != "/Status/Health" || owner == "" || is != statekey.HealthWarning && is != statekey.HealthCritical {
			if w.differs(c) {
				w.judge(classHealth, 1, w.file, "at step "+strconv.Itoa(c.Step)+" "+shown(c.At)+" changed, and nothing tells "+
					"which part's "+
					"state it shows, or no alarm can say it: bind the place by hand")
			}
			continue
		}
		owners[owner] = worse(cmp.Or(owners[owner], statekey.HealthOK), is)
		w.row(c.At, owner+"."+statekey.HealthRegion, "")
	}
	for _, c := range after {
		resource, _, _ := strings.Cut(c.At, "#")
		owner := w.ownerOf(heard.HealthOf(resource), resource)
		carried := owner != "" && strings.ToLower(c.Is) == w.rollup(stand{k: ""}, owner)
		for of := range owners {
			carried = carried || owner != "" && w.carries(owner, of) && owners[of] == strings.ToLower(c.Is)
		}
		if carried {
			w.row(c.At, owner+"."+statekey.HealthRollup, "")
		} else if w.differs(c) {
			w.judge(classHealth, 1, w.file, "at step "+strconv.Itoa(c.Step)+" "+shown(c.At)+" changed, and no part below it "+
				"has a health "+
				"that does: state the alarm of the part by hand")
		}
	}
	maps.DeleteFunc(owners, func(owner, is string) bool { return w.health(stand{k: ""}, owner) == is })
	return owners
}

// differs says whether c is one of the differences of the trouble.
func (w *writer) differs(c heard.Changed) bool {
	return slices.ContainsFunc(w.t.Held, func(f heard.Finding) bool {
		return f.Step == c.Step && f.At == c.At && (f.Class == heard.Unstated || f.Class == heard.Otherwise)
	})
}

// ownerOf is the part or computer whose health a place shows: that of its row, the part of the trouble or another whose name the
// resource has, or the only computer for a system. It is "" where nothing tells.
func (w *writer) ownerOf(at, resource string) string {
	if r, bound := w.bound[at]; bound {
		if k, ok := r.Source.Key(); ok && k.Class() == statekey.RegionKey && k.Name() == statekey.HealthRegion {
			return k.Owner()
		}
		return ""
	}
	last := path.Base(resource)
	for _, part := range slices.Sorted(maps.Keys(w.hw.Components)) {
		if strings.EqualFold(part, last) {
			return part
		}
	}
	if path.Dir(resource) == "/redfish/v1/Systems" && len(w.hw.Computers) == 1 {
		for id := range w.hw.Computers {
			return id
		}
	}
	return ""
}

// admitted are the fragments, with none of their values where the tree would be refused with them, or a start of it. That of a
// capture which lacks a place that they name is refused until it has it, which they say.
func (w *writer) admitted() []Fragment {
	if !slices.ContainsFunc(w.out, func(f Fragment) bool { return f.Value != nil }) {
		return w.out
	}
	fsys, err := w.p.treeFS(w.tree, w.out...)
	if err == nil {
		_, _, err = loaded(fsys)
	}
	if err != nil {
		w.refuse("with what the series shows the tree would be refused, " + err.Error() + ": state it by hand")
		return w.out
	}
	start := func(req admission.Request) (*admission.Resolved, error) { return admission.Resolve(w.p.o.roost, req) }
	for _, b := range w.bundles {
		before := admission.Request{Platform: w.tree, Bundle: b}
		res, err := start(before)
		if err != nil {
			continue
		}
		if lacks := w.lacks(res); len(lacks) > 0 {
			why := fmt.Sprintf("the capture that the set starts from does not show %s: a node starts only once it does",
				strings.Join(lacks, ", "))
			for i := range w.out {
				if w.out[i].Class == classRow || w.out[i].Class == classWords && w.out[i].At == logsAt+path.Base(w.out[i].At) {
					w.out[i].Judgements = append(w.out[i].Judgements, why)
				}
			}
			return w.out
		}
		starts := w.p.o.req.starts()
		after := before
		after.Tree = fsys
		if starts(w.p.o.roost, before) == nil {
			if err := starts(w.p.o.roost, after); err != nil {
				w.refuse("with what the series shows a start at the bundle " + b + " would be refused: " + err.Error())
				return w.out
			}
		}
	}
	return w.out
}

// lacks are the places needed that the capture of a start does not show.
func (w *writer) lacks(res *admission.Resolved) []string {
	rs := quantity.Of(res.Store().Lent())
	var rows []platform.StatedRow
	for _, r := range w.rows {
		m := r.(Map)
		rows = append(rows, platform.StatedRow{At: memberOf(m, "at").(string), Source: memberOf(m, "source").(string)})
	}
	bound := quantity.Bound(rs, rows)
	var out []string
	for _, at := range w.need {
		if strings.Contains(at, "#") && !bound[at] ||
			!strings.Contains(at, "#") && !slices.ContainsFunc(rs, func(r quantity.Resource) bool { return r.Path == at }) {
			out = append(out, at)
		}
	}
	return out
}

func (w *writer) refuse(why string) {
	for i := range w.out {
		if w.out[i].Value != nil {
			w.out[i].Value, w.out[i].Replace = nil, false
			w.out[i].Judgements = append(w.out[i].Judgements, why)
		}
	}
}
