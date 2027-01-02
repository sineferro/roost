// SPDX-License-Identifier: BSD-3-Clause

package plantfile

import "github.com/sineferro/roost/internal/take"

// plantForm is a file of the kind Plant.
type plantForm struct {
	APIVersion string                 `yaml:"apiVersion"`
	Kind       string                 `yaml:"kind"`
	Kinds      kindsForm              `yaml:"kinds"`
	Feeds      map[string]feedForm    `yaml:"feeds"`
	PDUs       map[string]pduForm     `yaml:"pdus"`
	Loops      map[string]loopForm    `yaml:"loops"`
	Halls      map[string]hallForm    `yaml:"halls"`
	Capping    map[string]cappingForm `yaml:"capping"`
	Jobs       map[string]jobForm     `yaml:"jobs"`
	Probes     map[string]probeForm   `yaml:"probes"`
	// Stands is nil for a plant that only runs where a caller says what stands.
	Stands *standsForm `yaml:"stands" json:"-"`
}

type kindsForm struct {
	Breakers    map[string]breakerForm        `yaml:"breakers"`
	PDUs        map[string]pduKindForm        `yaml:"pdus"`
	AirHandlers map[string]airHandlerKindForm `yaml:"airHandlers"`
	Loops       map[string]loopKindForm       `yaml:"loops"`
	UPS         map[string]upsForm            `yaml:"ups"`
	Capping     map[string]cappingKindForm    `yaml:"capping"`
}

type breakerForm struct {
	From       string      `yaml:"from"`
	Points     [][]float64 `yaml:"points"`
	TestedFrom []float64   `yaml:"testedFrom"`
	RunsOn     string      `yaml:"runsOn"`
}

type pduKindForm struct {
	From    string      `yaml:"from"`
	Breaker string      `yaml:"breaker"`
	Rating  *float64    `yaml:"rating"`
	Volts   *float64    `yaml:"volts"`
	Outlets *int        `yaml:"outlets"`
	Banks   []bankForm  `yaml:"banks"`
	Manage  *manageForm `yaml:"manage"`
}

type manageForm struct {
	Maker        string   `yaml:"maker"`
	Model        string   `yaml:"model"`
	PartNumber   string   `yaml:"partNumber"`
	Firmware     string   `yaml:"firmware"`
	OutletType   string   `yaml:"outletType"`
	Switched     bool     `yaml:"switched"`
	CycleSeconds *float64 `yaml:"cycleSeconds"`
	SNMP         string   `yaml:"snmp"`
}

type bankForm struct {
	Breaker string   `yaml:"breaker"`
	Rating  *float64 `yaml:"rating"`
	Outlets int      `yaml:"outlets"`
	Line    string   `yaml:"line"`
}

type airHandlerKindForm struct {
	From     string         `yaml:"from"`
	Flow     *float64       `yaml:"flow"`
	Standing *float64       `yaml:"standing"`
	Fan      *float64       `yaml:"fan"`
	Coil     *take.CoilForm `yaml:"coil"`
	Passes   *float64       `yaml:"passes"`
	Stores   *float64       `yaml:"stores"`
	Ramp     *float64       `yaml:"ramp"`
	Draws    *float64       `yaml:"draws"`
	Blows    *float64       `yaml:"blows"`
}

type loopKindForm struct {
	From      string         `yaml:"from"`
	Coolant   string         `yaml:"coolant"`
	Volume    *float64       `yaml:"volume"`
	Exponent  *float64       `yaml:"exponent"`
	Pumps     int            `yaml:"pumps"`
	InSeries  bool           `yaml:"inSeries"`
	Pump      *pumpForm      `yaml:"pump"`
	Unit      *take.DropForm `yaml:"unit"`
	Common    *take.DropForm `yaml:"common"`
	Exchanger *take.CoilForm `yaml:"exchanger"`
	Passes    *float64       `yaml:"passes"`
	Chillers  *chillersForm  `yaml:"chillers"`
}

type pumpForm struct {
	Head  *float64 `yaml:"head"`
	Falls *float64 `yaml:"falls"`
	At    *float64 `yaml:"at"`
	Watts *float64 `yaml:"watts"`
}

type chillersForm struct {
	Number  int      `yaml:"number"`
	Watts   *float64 `yaml:"watts"`
	COP     *float64 `yaml:"cop"`
	Restart *float64 `yaml:"restart"`
	Ramp    *float64 `yaml:"ramp"`
}

type upsForm struct {
	From          string      `yaml:"from"`
	Rated         *float64    `yaml:"rated"`
	Efficiency    [][]float64 `yaml:"efficiency"`
	Runtimes      [][]float64 `yaml:"runtimes"`
	Exponent      *float64    `yaml:"exponent"`
	Transfer      *float64    `yaml:"transfer"`
	Charge        *chargeForm `yaml:"charge"`
	Limits        [][]float64 `yaml:"limits"`
	BatteryLimits [][]float64 `yaml:"batteryLimits"`
}

type chargeForm struct {
	Watts   *float64 `yaml:"watts"`
	Seconds *float64 `yaml:"seconds"`
	Knee    *float64 `yaml:"knee"`
}

type cappingKindForm struct {
	From    string   `yaml:"from"`
	Cut     *float64 `yaml:"cut"`
	Target  *float64 `yaml:"target"`
	Release *float64 `yaml:"release"`
	Window  *float64 `yaml:"window"`
	Delay   *float64 `yaml:"delay"`
	Hold    *float64 `yaml:"hold"`
	Raise   *float64 `yaml:"raise"`
}

type feedForm struct {
	From      string         `yaml:"from"`
	On        string         `yaml:"on"`
	Breaker   string         `yaml:"breaker"`
	Rating    *float64       `yaml:"rating"`
	Line      string         `yaml:"line"`
	Loss      *lossForm      `yaml:"loss"`
	UPS       string         `yaml:"ups"`
	Transfer  *transferForm  `yaml:"transfer"`
	Generator *generatorForm `yaml:"generator"`
}

type lossForm struct {
	Rated      *float64    `yaml:"rated"`
	Efficiency [][]float64 `yaml:"efficiency"`
}

type transferForm struct {
	Other   string   `yaml:"other"`
	Waits   *float64 `yaml:"waits"`
	Gap     *float64 `yaml:"gap"`
	Returns *float64 `yaml:"returns"`
}

type generatorForm struct {
	Starts *float64 `yaml:"starts"`
}

type pduForm struct {
	Kind   string `yaml:"kind"`
	On     string `yaml:"on"`
	Line   string `yaml:"line"`
	Serial string `yaml:"serial"`
	Label  string `yaml:"label"`
}

type loopForm struct {
	Kind         string     `yaml:"kind"`
	Water        *waterForm `yaml:"water"`
	Loop         string     `yaml:"loop"`
	Set          *float64   `yaml:"set"`
	Hold         string     `yaml:"hold"`
	Held         *float64   `yaml:"held"`
	Running      *int       `yaml:"running"`
	Feeds        []string   `yaml:"feeds"`
	ChillerFeeds []string   `yaml:"chillerFeeds"`
}

type waterForm struct {
	Temperature *float64 `yaml:"temperature"`
	Flow        *float64 `yaml:"flow"`
}

type hallForm struct {
	Layout      string                    `yaml:"layout"`
	Push        *float64                  `yaml:"push"`
	DewPoint    *float64                  `yaml:"dewPoint"`
	AirHandlers map[string]airHandlerForm `yaml:"airHandlers"`
}

type airHandlerForm struct {
	Kind  string     `yaml:"kind"`
	Set   *float64   `yaml:"set"`
	Speed *float64   `yaml:"speed"`
	Feed  string     `yaml:"feed"`
	Loop  string     `yaml:"loop"`
	Water *waterForm `yaml:"water"`
}

type cappingForm struct {
	From  string   `yaml:"from"`
	Kind  string   `yaml:"kind"`
	Feed  string   `yaml:"feed"`
	Limit *float64 `yaml:"limit"`
	Of    []string `yaml:"of"`
	Floor *float64 `yaml:"floor"`
	Most  *float64 `yaml:"most"`
}

type jobForm struct {
	From   string   `yaml:"from"`
	Of     []string `yaml:"of"`
	High   *float64 `yaml:"high"`
	Low    *float64 `yaml:"low"`
	Period *float64 `yaml:"period"`
	Share  *float64 `yaml:"share"`
}

type probeForm struct {
	Rack       string    `yaml:"rack"`
	Unit       *int      `yaml:"unit"`
	Offset     []float64 `yaml:"offset"`
	Hall       string    `yaml:"hall"`
	Aisle      string    `yaml:"aisle"`
	AirHandler string    `yaml:"airHandler"`
	Loop       string    `yaml:"loop"`
	Device     string    `yaml:"device"`
	Side       string    `yaml:"side"`
	Feed       string    `yaml:"feed"`
	Reads      string    `yaml:"reads"`
	Lag        *float64  `yaml:"lag"`
	Error      *float64  `yaml:"error"`
}
