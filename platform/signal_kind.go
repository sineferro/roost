// SPDX-License-Identifier: BSD-3-Clause

package platform

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"

	"github.com/sineferro/libhootl/ipmi/records"
	"github.com/sineferro/roost/internal/fault"
)

// SignalKind is what a signal is, in the one unit that the kind has. How the signal moves its expression says.
type SignalKind string

// The kinds. A temperature is in degrees Celsius, a power in watts, an energy in joules, a voltage in volts, a current in
// amperes and a rotation in revolutions per minute, each as it is now and no least, most or mean of a time. The others are
// numbers with no unit, which place a part: the number of a module on the board that carries it, that of the rack's slot that
// its tray is in, and the index of that tray among the trays of its sort in the rack.
const (
	SignalTemperature SignalKind = "temperature"
	SignalPower       SignalKind = "power"
	SignalEnergy      SignalKind = "energy"
	SignalVoltage     SignalKind = "voltage"
	SignalCurrent     SignalKind = "current"
	SignalRotation    SignalKind = "rotation"
	SignalModule      SignalKind = "module"
	SignalSlot        SignalKind = "slot"
	SignalTrayIndex   SignalKind = "tray-index"
)

var signalKinds = []SignalKind{SignalTemperature, SignalPower, SignalEnergy, SignalVoltage, SignalCurrent, SignalRotation,
	SignalModule, SignalSlot, SignalTrayIndex}

// A measure is how others write a kind that has a unit: Redfish's reading type and its units, and IPMI's code of the unit.
type measure struct {
	readingType string
	units       []string
	ipmi        uint8
}

var measures = map[SignalKind]measure{
	SignalTemperature: {"Temperature", []string{"Cel"}, 1},
	SignalVoltage:     {"Voltage", []string{"V"}, 4},
	SignalCurrent:     {"Current", []string{"A"}, 5},
	SignalPower:       {"Power", []string{"W"}, 6},
	SignalEnergy:      {"EnergyJoules", []string{"J"}, 7},
	SignalRotation:    {"Rotational", []string{"RPM", "{rev}/min"}, 18},
}

// KindOfReading is the kind of a signal that holds a reading of the type and the units that Redfish gives it, either "" where
// it gives none, and "" where the two do not show one: no unit, one that no kind has, or a type of another kind.
func KindOfReading(readingType, units string) SignalKind {
	for k, m := range measures {
		if slices.Contains(m.units, units) && (readingType == "" || readingType == m.readingType) {
			return k
		}
	}
	return ""
}

// unitNamed are the properties of Redfish whose names have the unit of a reading.
var unitNamed = map[SignalKind]*regexp.Regexp{
	SignalTemperature: regexp.MustCompile(
		`/(ReadingCelsius|TemperatureCelsius(/Reading)?|TemperatureReadingsCelsius/[^/]+/Reading)$`),
	SignalPower: regexp.MustCompile(
		`/(PowerInputWatts|PowerOutputWatts|PowerConsumedWatts|ConsumedPowerWatt|PowerWatts/Reading)$`),
	SignalVoltage: regexp.MustCompile(`/(ReadingVolts|LineInputVoltage)$`),
}

// KindOfPointer is the kind of a signal that the property at pointer shows, where its name alone says it, else "". A
// vendor's extension names its properties as it likes.
func KindOfPointer(pointer string) SignalKind {
	if strings.Contains(pointer, "/Oem/") {
		return ""
	}
	for k, named := range unitNamed {
		if named.MatchString(pointer) {
			return k
		}
	}
	return ""
}

// counterForm is how a definition that counts begins.
var counterForm = regexp.MustCompile(`^\s*counter\s*\(`)

// ReadingKinds are the kinds of the readings that a PMBus part takes, by the reading's name.
var ReadingKinds = map[string]SignalKind{"vin": SignalVoltage, "vout": SignalVoltage, "iout": SignalCurrent,
	"pin": SignalPower, "temp": SignalTemperature}

// kindDoubts are the counts of p that are of a kind which no count is, and the places that show a signal in another unit than
// its kind has. A kind changes nothing of how a machine runs, and which of the two is wrong is not known, so none is a refusal.
func (p *Platform) kindDoubts() (doubts []string) {
	h := &p.Hardware
	tell := func(file, at, as string, k SignalKind) {
		doubts = append(doubts, file+": "+at+": shows the signal "+as+", and hardware.yaml has "+string(k))
	}
	// shows tells of the place at that shows the signal id as one of the kind shown, "" for one that is not known.
	shows := func(file, at, id string, shown SignalKind) {
		if k := h.Signals[id].Kind; k != "" && shown != "" && k != shown {
			tell(file, at, "as of the kind "+string(shown), k)
		}
	}
	for _, id := range slices.Sorted(maps.Keys(h.Signals)) {
		if s := h.Signals[id]; s.Kind != "" && s.Kind != SignalEnergy && counterForm.MatchString(s.From) {
			doubts = append(doubts, hardwareFile+": /signals/"+fault.Key(id)+"/kind: is "+string(s.Kind)+", which no count is")
		}
	}
	if e := h.Enclosure; e != nil {
		shows(hardwareFile, "/enclosure/load", e.Load, SignalPower)
		shows(hardwareFile, "/enclosure/share", e.Share, SignalPower)
	}
	for _, c := range slices.Sorted(maps.Keys(p.Sets)) {
		s := p.Sets[c]
		for i, r := range s.Stated {
			_, pointer := PlaceOf(&r.At)
			shows(setPath(s.ID), fmt.Sprintf("/stated/%d/at", i), strings.TrimPrefix(r.Source, quantityPrefix),
				KindOfPointer(pointer))
		}
		if s.IPMI == nil {
			continue
		}
		for i, r := range s.IPMI.SDR {
			if r.Full == nil || r.Reading == nil {
				continue
			}
			k := h.Signals[strings.TrimPrefix(r.Reading.Source, quantityPrefix)].Kind
			if k == "" {
				continue
			}
			for _, d := range unitDoubts(k, r.Full.Units) {
				tell(setPath(s.ID), fmt.Sprintf("/ipmi/sdr/%d/full/units/%s", i, d.key), d.as, k)
			}
		}
	}
	for _, c := range slices.Sorted(maps.Keys(p.Emulation)) {
		file := "emulation/" + c + ".yaml"
		for i, r := range p.Emulation[c].Recipes {
			for j, x := range r.I2C {
				at := fmt.Sprintf("/recipes/%d/i2c/%d/signal", i, j)
				shows(file, at, x.Signal, SignalTemperature) // only a sensor has one
				for _, reading := range slices.Sorted(maps.Keys(x.Signals)) {
					shows(file, at+"s/"+reading, x.Signals[reading], ReadingKinds[reading])
				}
			}
			for j, x := range r.ADC {
				for k, in := range x.Channels {
					shows(file, fmt.Sprintf("/recipes/%d/adc/%d/channels/%d/signal", i, j, k), in.Signal, SignalVoltage)
				}
			}
		}
	}
	return doubts
}

// unitDoubt is what a key of a record's units makes of a signal, which its kind is not.
type unitDoubt struct{ key, as string }

// unitDoubts are what u says of a signal of the kind k that is not in its one unit. A base of 0 is one not stated, and a
// modifier without a relation to the base is none.
func unitDoubts(k SignalKind, u records.Units) (doubts []unitDoubt) {
	if u.Base != 0 && u.Base != measures[k].ipmi {
		as := "in a unit that no kind has"
		if shown := kindOfUnit(u.Base); shown != "" {
			as = "as of the kind " + string(shown)
		}
		doubts = append(doubts, unitDoubt{"base", as})
	}
	if u.Percentage {
		doubts = append(doubts, unitDoubt{"percentage", "as a percentage"})
	}
	if u.Rate != 0 {
		doubts = append(doubts, unitDoubt{"rate", "as a rate"})
	}
	if u.Relation != 0 {
		doubts = append(doubts, unitDoubt{"modifier", "in a unit made of two"})
	}
	return doubts
}

// kindOfUnit is the kind whose unit has the code of IPMI, "" for none.
func kindOfUnit(code uint8) SignalKind {
	for k, m := range measures {
		if m.ipmi == code {
			return k
		}
	}
	return ""
}
