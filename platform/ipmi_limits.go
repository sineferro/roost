// SPDX-License-Identifier: BSD-3-Clause

package platform

import (
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/sineferro/libhootl/ipmi/records"
	"github.com/sineferro/roost/internal/fault"
	"github.com/sineferro/roost/platform/signal"
	"github.com/sineferro/roost/platform/statekey"
)

// byThreshold are the limits by the bits of records.Full.Compared, as thresholdKeys are their keys in a record.
var byThreshold = []string{statekey.LowerCaution, statekey.LowerCritical, statekey.LowerFatal, statekey.UpperCaution,
	statekey.UpperCritical, statekey.UpperFatal}

// ThresholdBit is the bit that a limit has among those of records.Full.Compared, and in the comparison status that IPMI gives.
func ThresholdBit(limit string) int { return slices.Index(byThreshold, limit) }

// thresholdOf is the byte of a threshold in t, by its bit.
func thresholdOf(t *records.Thresholds, bit int) *uint8 {
	return []*uint8{&t.LowerNonCritical, &t.LowerCritical, &t.LowerNonRecoverable, &t.UpperNonCritical, &t.UpperCritical,
		&t.UpperNonRecoverable}[bit]
}

// limitThresholds gives each full record that reads a signal with limits the thresholds and the hysteresis that it leaves out,
// and refuses one that states others than the limits have, or compares its reading with a threshold that they lack. Those of a
// captured limit are left for RecordsAt.
func (h *Hardware) limitThresholds(i *IPMI) error {
	if i == nil || len(h.Limits) == 0 {
		return nil
	}
	for n := range i.SDR {
		if err := h.limitThresholdsOf(&i.SDR[n]); err != nil {
			return fault.Under(err, "ipmi/sdr", n)
		}
	}
	return nil
}

// limitThresholdsOf does it for the record r.
func (h *Hardware) limitThresholdsOf(r *IPMIRecord) error {
	full := r.full()
	if r.Reading == nil || full == nil || !full.HasThresholds() {
		return nil
	}
	id, _ := strings.CutPrefix(r.Reading.Source, quantityPrefix)
	rule, ok := h.LimitsOf(id)
	if !ok {
		return nil
	}
	at := "/full"
	if r.Raw != nil {
		at = "/raw"
	}
	inverse, err := full.Inverse()
	if err != nil {
		return nil // the reading's own check refuses it
	}
	if falls(full) {
		return refuse(true, at, "a record whose raw values fall as the reading rises, of a signal that has limits")
	}
	for bit, limit := range byThreshold {
		key, compared := thresholdKeys[bit], full.Compared()>>bit&1 != 0
		number := rule.Number(limit)
		where := at
		if r.Raw == nil {
			where += "/thresholds/" + key
		}
		switch {
		case !number.given() && compared:
			return refuse(true, where, "a threshold that the limits of the signal lack")
		case !number.given():
		case !compared:
			r.silent = append(r.silent, bit)
		case number.Captured():
			if r.Raw == nil && !r.stated[key] {
				r.captured = append(r.captured, bit)
			}
		default:
			raw, _ := inverse.Raw(float64(number.Value()) / signal.Unit)
			was := thresholdOf(&full.Thresholds, bit)
			if (r.Raw != nil && compared || r.stated[key]) && *was != raw {
				return refuse(true, where, "another threshold than the limit of the signal has")
			}
			*was, r.settled = raw, append(r.settled, bit)
		}
	}
	if full.Capabilities.HysteresisSupport == 0 {
		return nil
	}
	raw, ok := RawHysteresis(full, rule.Hysteresis.Value())
	for key, was := range map[string]*uint8{positiveHysteresis: &full.PositiveHysteresis,
		negativeHysteresis: &full.NegativeHysteresis} {
		switch {
		case !ok:
		case (r.Raw != nil || r.stated[key]) && *was != raw:
			if r.Raw == nil {
				at += "/" + key
			}
			return refuse(true, at, "another hysteresis than the limits of the signal have")
		default:
			*was = raw
		}
	}
	return nil
}

// falls says whether a greater raw value is a lesser reading.
func falls(f *records.Full) bool {
	low, high := uint8(1), uint8(2)
	a, err := f.Reading(low)
	b, other := f.Reading(high)
	return err == nil && other == nil && b < a
}

// rawStep is how far each raw value of f is from the next, and whether that is the same for all.
func rawStep(f *records.Full) (float64, bool) {
	none, err := f.Reading(0)
	one, other := f.Reading(1)
	return math.Abs(one - none), f.Linearization == 0 && err == nil && other == nil && one != none
}

// RawHysteresis is a hysteresis, in millionths, in the raw values of f, the nearest, and whether f has one: only where each raw
// value is as far from the next.
func RawHysteresis(f *records.Full, hysteresis int64) (uint8, bool) {
	step, ok := rawStep(f)
	if !ok {
		return 0, false
	}
	return uint8(min(math.Round(float64(hysteresis)/signal.Unit/step), math.MaxUint8)), true
}

// HysteresisText is the hysteresis that a raw value of f is, as a hardware file writes one, and whether f has one.
func HysteresisText(f *records.Full, raw uint8) (string, bool) {
	step, ok := rawStep(f)
	if !ok {
		return "", false
	}
	return numberText(float64(raw) * step)
}

// ThresholdText is the number that a raw value of f stands for, as a hardware file writes one, and whether there is one.
func ThresholdText(f *records.Full, raw uint8) (string, bool) {
	v, err := f.Reading(raw)
	if err != nil {
		return "", false
	}
	return numberText(v)
}

// numberText is v rounded to the decimals that a limit may have, and whether it has no more digits than one may.
func numberText(v float64) (string, bool) {
	text := strconv.FormatFloat(v, 'f', 6, 64)
	text = strings.TrimSuffix(strings.TrimRight(text, "0"), ".")
	if text == "-0" {
		text = "0"
	}
	_, _, ok := signal.Number(text)
	return text, ok
}

// RecordsAt are Records with the thresholds of captured limits, whose numbers the machine holds: number gives the text that it
// has at a key of statekey.LimitNumber.
func (i *IPMI) RecordsAt(number func(statekey.Key) string) ([]StoredRecord, error) {
	at := *i
	at.SDR = append([]IPMIRecord(nil), i.SDR...)
	for n := range at.SDR {
		r := &at.SDR[n]
		if len(r.captured) == 0 {
			continue
		}
		full := *r.Full
		id := strings.TrimPrefix(r.Reading.Source, quantityPrefix)
		for _, bit := range r.captured {
			v, _, ok := signal.Number(number(statekey.LimitNumber(id, byThreshold[bit])))
			if !ok {
				return nil, fmt.Errorf("/ipmi/sdr/%d/full/thresholds/%s: a captured limit with no number", n, thresholdKeys[bit])
			}
			raw, err := full.Raw(float64(v) / signal.Unit)
			if err != nil {
				return nil, fmt.Errorf("/ipmi/sdr/%d/full: %w", n, err)
			}
			*thresholdOf(&full.Thresholds, bit) = raw
		}
		r.Full = &full
	}
	return at.Records()
}

// inexact is where the record tells of its signal's limits otherwise than they are, and how: a limit that no raw value has the
// number of or that its masks leave out, and a hysteresis that has no place in a byte.
func (h *Hardware) inexact(r IPMIRecord) (out []doubt) {
	full := r.full()
	if full == nil || r.Reading == nil {
		return nil
	}
	rule, _ := h.LimitsOf(strings.TrimPrefix(r.Reading.Source, quantityPrefix))
	for _, bit := range r.settled {
		raw := *thresholdOf(&full.Thresholds, bit)
		reading, err := full.Reading(raw)
		off := math.Abs(reading*signal.Unit - float64(rule.Number(byThreshold[bit]).Value()))
		if err != nil || off < 0.5 {
			continue
		}
		why := "rounds the limit of its signal, which no raw value of the record is"
		if off > stepAt(full, raw) {
			why = "is the last that the record can hold, and the limit of its signal is past it"
		}
		out = append(out, doubt{"/full/thresholds/" + thresholdKeys[bit], why})
	}
	for _, bit := range r.silent {
		out = append(out, doubt{"/full/thresholds/" + thresholdKeys[bit],
			"is compared by none of the masks of the record, so that IPMI never tells of the limit"})
	}
	if full.HasThresholds() && full.Capabilities.HysteresisSupport != 0 && rule.Hysteresis.Value() > 0 {
		switch raw, _ := RawHysteresis(full, rule.Hysteresis.Value()); {
		case full.Linearization != 0:
		case raw == 0:
			out = append(out, doubt{"/full", "has a step so wide that the hysteresis of the limits is 0 in it"})
		case raw == math.MaxUint8:
			out = append(out, doubt{"/full", "has a step so small that the hysteresis of the limits is not to be told in a byte"})
		}
	}
	return out
}

// doubt is a place and what is probably wrong there.
type doubt struct{ at, why string }

// stepAt is how far, in millionths, the raw value beside raw is from it.
func stepAt(f *records.Full, raw uint8) float64 {
	is, _ := f.Reading(raw)
	next, err := f.Reading(raw + 1)
	if before, other := f.Reading(raw - 1); err != nil || other == nil && math.Abs(before-is) < math.Abs(next-is) {
		next = before
	}
	return math.Abs(next-is) * signal.Unit
}
