// SPDX-License-Identifier: BSD-3-Clause

package take

import (
	"fmt"

	"github.com/sineferro/roost/internal/fault"
)

// Filled is a number that a file leaves out: its place below the block that it is in, and what it is taken to be.
type Filled struct {
	Place string  `json:"place"`
	Is    float64 `json:"is"`
}

// Taker takes the numbers of the block at At, and keeps the first that is refused.
type Taker struct {
	Invalid error
	At      string
	Filled  []Filled
	Err     error
}

// Fail refuses the key.
func (t *Taker) Fail(key, why string) {
	if t.Err == nil {
		t.Err = &fault.Error{Kind: t.Invalid, At: t.At + "/" + key, Why: why}
	}
}

// Fill lists the key as left out, and taken to be is.
func (t *Taker) Fill(key string, is float64) { t.Filled = append(t.Filled, Filled{key, is}) }

// Must is a number that the file has to state, from lo to hi.
func (t *Taker) Must(key string, v *float64, lo, hi float64) float64 {
	switch {
	case v == nil:
		t.Fail(key, "left out, and no other number can stand for it")
	case !(*v >= lo && *v <= hi):
		t.Fail(key, fmt.Sprintf("not from %g to %g", lo, hi))
	default:
		return *v
	}
	return lo
}

// May is a number from lo to hi that is otherwise where the file leaves it out.
func (t *Taker) May(key string, v *float64, otherwise, lo, hi float64) float64 {
	if v == nil {
		t.Fill(key, otherwise)
		return otherwise
	}
	return t.Must(key, v, lo, hi)
}

// Above is a number that the file has to state, above 0 and at most hi.
func (t *Taker) Above(key string, v *float64, hi float64) float64 {
	n := t.Must(key, v, 0, hi)
	if v != nil && *v == 0 {
		t.Fail(key, "not above 0")
	}
	return n
}

// The largest amount of anything, and what is taken where a file leaves a number of a coil out.
const (
	MostAmount = 1e9

	coilExponent, coilWaterPart = 0.7, 0.5
)

// CoilForm is an exchanger as a file writes it.
type CoilForm struct {
	UA            *float64 `yaml:"ua"`
	Watts         *float64 `yaml:"watts"`
	Difference    *float64 `yaml:"difference"`
	Flow          *float64 `yaml:"flow"`
	Water         *float64 `yaml:"water"`
	Exponent      *float64 `yaml:"exponent"`
	WaterExponent *float64 `yaml:"waterExponent"`
	WaterPart     *float64 `yaml:"waterPart"`
}

// Coil is what a CoilForm comes to, with the fields of layoutfile.Exchanger.
type Coil struct {
	UA, Watts, Difference, Flow, Water, Exponent, WaterExponent, WaterPart float64
}

// Coil reads the exchanger under key, whose flow of what is cooled is at most hi.
func (t *Taker) Coil(key string, f *CoilForm, hi float64) (x Coil) {
	if f == nil {
		t.Fail(key, "left out, and no other number can stand for it")
		return x
	}
	key += "/"
	switch {
	case f.UA != nil && (f.Watts != nil || f.Difference != nil) || f.UA == nil && f.Watts == nil && f.Difference == nil:
		t.Fail(key+"ua", "it has either ua, or watts and difference")
	case f.UA != nil:
		x.UA = t.Above(key+"ua", f.UA, MostAmount)
	default:
		x.Watts = t.Above(key+"watts", f.Watts, MostAmount)
		x.Difference = t.Above(key+"difference", f.Difference, MostAmount)
	}
	x.Flow = t.Above(key+"flow", f.Flow, hi)
	x.Water = t.Above(key+"water", f.Water, MostAmount)
	x.Exponent = t.May(key+"exponent", f.Exponent, coilExponent, 0, 1)
	x.WaterExponent = t.May(key+"waterExponent", f.WaterExponent, coilExponent, 0, 1)
	x.WaterPart = t.May(key+"waterPart", f.WaterPart, coilWaterPart, 0, 1)
	if x.WaterPart == 1 {
		t.Fail(key+"waterPart", "not below 1")
	}
	return x
}

// DropForm is one point of what coolant loses on a way, as a file writes it.
type DropForm struct {
	Flow *float64 `yaml:"flow"`
	Drop *float64 `yaml:"drop"`
}

// Drop is what a DropForm comes to, with the fields of layoutfile.Drop.
type Drop struct{ Flow, Drop float64 }

// Drop reads the point, whose keys are below key, which is "" for the block itself.
func (t *Taker) Drop(key string, f *DropForm) Drop {
	return Drop{Flow: t.Above(key+"flow", f.Flow, MostAmount), Drop: t.Above(key+"drop", f.Drop, MostAmount)}
}
