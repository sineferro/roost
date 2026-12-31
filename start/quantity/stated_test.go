// SPDX-License-Identifier: BSD-3-Clause

package quantity_test

import (
	"errors"
	"fmt"
	"maps"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/sineferro/roost/platform"
	"github.com/sineferro/roost/platform/binding"
	"github.com/sineferro/roost/start/quantity"
)

const (
	thermal  = c1 + "/Thermal"
	gpu2Temp = "/redfish/v1/Chassis/RELAY_ACC_2/Sensors/RELAY_ACC_2_TEMP_0"
	// gpuDetails is the place the family's own copies of the GPU temperatures sit at, under the GPU rollup.
	gpuDetails = `/redfish/v1/Chassis/1/Thermal#/Temperatures/{i:Name="GPU Temp"}/Oem/Vendor/Details/GPU {n} Temp`
)

// details is a capture whose BMC writes its own copies of the relayed controller's GPU temperatures beside their rollup.
var details = map[string]string{
	thermal: `{"@odata.type":"#Thermal.v1_6_2.Thermal","Temperatures":[{"Name":"CPU1 Temp","ReadingCelsius":52},` +
		`{"Name":"GPU Temp","ReadingCelsius":41,"Oem":{"Vendor":{"Details":{"GPU 1 Temp":"38","GPU 2 Temp":"41",` +
		`"HBM 1 Temp":"30","Spare  Temp":"0"}}}},{"Name":"System Temp","ReadingCelsius":28,"Count":"2"}],` +
		`"Oem":{"Labels":{"Name":"GPU Temp","Value":1}}}`,
	report: `{"@odata.type":"#MetricReport.v1_5_2.MetricReport","MetricValues":[` + entry(gpuTemp, "38.375000", stampA) +
		"," + entry(gpu2Temp, "41.500000", stampA) + "]}",
	"/redfish/v1/Chassis/x~y/Thermal": `{"x~y":1}`,
	gpuTemp:                           sensor("RELAY_ACC_1_TEMP_0", "Temperature", "Cel", "38.375", 0),
	gpu2Temp:                          sensor("RELAY_ACC_2_TEMP_0", "Temperature", "Cel", "41.5", 0),
}

func stated(at, source string) platform.StatedRow {
	return platform.StatedRow{At: at, Stated: true, Source: source}
}

// placed are the rows expanded as place and source.
func placed(rows map[string]quantity.StatedRow) map[string]string {
	out := map[string]string{}
	for at, r := range rows {
		out[at] = string(r.Source)
	}
	return out
}

func TestStated(t *testing.T) {
	rs := resources(details, nil)
	t.Run("a template expands to every captured place it matches, its source to each match", func(t *testing.T) {
		for _, c := range []struct {
			name string
			rows []platform.StatedRow
			want map[string]string
		}{
			{"a selected member and a hole in a name", []platform.StatedRow{stated(gpuDetails, "q:gpu{n}.temp0")},
				map[string]string{
					thermal + "#/Temperatures/1/Oem/Vendor/Details/GPU 1 Temp": "q:gpu1.temp0",
					thermal + "#/Temperatures/1/Oem/Vendor/Details/GPU 2 Temp": "q:gpu2.temp0"}},
			{"a hole in the path and a selected index", []platform.StatedRow{stated(
				`/redfish/v1/Chassis/{c}/Thermal#/Temperatures/{i:Name="CPU1 Temp"}/ReadingCelsius`, "q:cpu.{c}.{i}")},
				map[string]string{thermal + "#/Temperatures/0/ReadingCelsius": "q:cpu.1.0"}},
			{"a hole named twice binds one text", []platform.StatedRow{stated(
				`/redfish/v1/Chassis/{n}/Thermal#/Temperatures/{n}/ReadingCelsius`, "q:x{n}")},
				map[string]string{thermal + "#/Temperatures/1/ReadingCelsius": "q:x1"}},
			{"a report entry selected by the property it names, slashes and all", []platform.StatedRow{stated(
				report+`#/MetricValues/{i:MetricProperty="`+gpu2Temp+`"}/MetricValue`, "q:r{i}")},
				map[string]string{report + "#/MetricValues/1/MetricValue": "q:r1"}},
			{"a hole binds a pointer's text unescaped", []platform.StatedRow{stated(
				"/redfish/v1/Chassis/{k*}/Thermal#/{k*}", "q:k")},
				map[string]string{"/redfish/v1/Chassis/x~y/Thermal#/x~0y": "q:k"}},
			{"a literal place", []platform.StatedRow{stated(gpuTemp+"#/Reading", "q:gpu1.temp0")},
				map[string]string{gpuTemp + "#/Reading": "q:gpu1.temp0"}},
			{"holes across sensors", []platform.StatedRow{stated(
				"/redfish/v1/Chassis/RELAY_ACC_{g}/Sensors/RELAY_ACC_{g}_TEMP_0#/Reading", "q:gpu{g}.temp0")},
				map[string]string{gpuTemp + "#/Reading": "q:gpu1.temp0", gpu2Temp + "#/Reading": "q:gpu2.temp0"}},
		} {
			b, err := quantity.Expand(rs, c.rows)
			if got := placed(b); err != nil || !maps.Equal(got, c.want) {
				t.Errorf("%s: %v, %v; want %v", c.name, got, err, c.want)
			}
		}
	})
	t.Run("a template matches only what it names", func(t *testing.T) {
		for name, at := range map[string]string{
			"a selector compares a string member, not a number": `/redfish/v1/Chassis/1/Thermal#/Temperatures/` +
				`{i:ReadingCelsius="52"}/Name`,
			"a selector takes an array index, not a member's name": `/redfish/v1/Chassis/1/Thermal#/Oem/` +
				`{i:Name="GPU Temp"}/Value`,
			"a hole binds no empty text":       thermal + "#/Temperatures/1/Oem/Vendor/Details/Spare {n} Temp",
			"a place that is not a scalar":     thermal + "#/Temperatures/1/Oem",
			"a path nothing was captured at":   "/redfish/v1/Chassis/9/Thermal#/Temperatures/0/ReadingCelsius",
			"a template longer than any place": thermal + "#/Temperatures/{i}/ReadingCelsius/More",
			"a selector on a member it lacks":  `/redfish/v1/Chassis/1/Thermal#/Temperatures/{i:Label="GPU Temp"}/Name`,
		} {
			_, err := quantity.Expand(rs, []platform.StatedRow{stated(at, "q:x")})
			if !errors.Is(err, quantity.ErrUnplaced) {
				t.Errorf("%s: %v, want it to match no place", name, err)
			}
		}
	})
	t.Run("a row out of the grammar is refused, its index named and no text of it", func(t *testing.T) {
		const canary = "Zq9canary"
		ok := thermal + "#/Temperatures/{i}/Name" + canary
		for name, r := range map[string]platform.StatedRow{
			"no pointer":                    stated(thermal+canary, "q:x"),
			"a relative path":               stated("redfish"+canary+"#/a", "q:x"),
			"a relative pointer":            stated(thermal+"#a"+canary, "q:x"),
			"an unclosed hole":              stated(thermal+"#/Temperatures/{i"+canary, "q:x"),
			"two holes in a segment":        stated(thermal+"#/{i}{j}/"+canary, "q:x"),
			"an upper-case hole":            stated(thermal+"#/{I}/"+canary, "q:x"),
			"a selector value unquoted":     stated(thermal+"#/{i:Name=GPU}/"+canary, "q:x"),
			"a selector with no member":     stated(thermal+`#/{i:="GPU"}/`+canary, "q:x"),
			"a selector in the path":        stated(`/redfish/v1/{i:Name="x"}#/`+canary, "q:x"),
			"a stray brace":                 stated(thermal+"#/x}y/"+canary, "q:x"),
			"a source not a quantity":       stated(ok, "gpu1"+canary),
			"a source hole the place lacks": stated(ok, "q:gpu{m}"+canary),
			"an unclosed source hole":       stated(ok, "q:gpu{i"+canary),
			"an unknown transform":          {At: ok, Stated: true, Source: "q:x", Transform: "ceil" + canary},
			"an unknown form":               {At: ok, Stated: true, Source: "q:x", Form: "hex" + canary},
			"a row not marked stated":       {At: ok, Source: "q:x"},
			"a selector value with a quote": stated(thermal+`#/Temperatures/{i:Name="a"b"}`, "q:x"+canary),
			"a selector value unclosed":     stated(thermal+`#/Temperatures/{i:Name="x/y}/`+canary, "q:x"),
		} {
			_, err := quantity.Expand(rs, []platform.StatedRow{stated(thermal+"#/Temperatures/0/Name", "q:a"), r})
			if !errors.Is(err, binding.ErrRow) || !strings.Contains(err.Error(), "row 1 ") ||
				strings.Contains(err.Error(), canary) {
				t.Errorf("%s: %v; want row 1 refused in the grammar, quoting none of it", name, err)
			}
		}
	})
	t.Run("a source hole that binds more than a name's characters is refused", func(t *testing.T) {
		at := `/redfish/v1/Chassis/1/Thermal#/Temperatures/{i:Name="GPU Temp"}/Oem/Vendor/Details/{d*}`
		_, err := quantity.Expand(rs, []platform.StatedRow{stated(at, "q:{d}")})
		if !errors.Is(err, binding.ErrRow) || !strings.Contains(err.Error(), "row 0 ") {
			t.Errorf("a source bound to text with a space: %v, want row 0 refused", err)
		}
		if _, err := quantity.Expand(rs, []platform.StatedRow{stated(at, "q:x")}); err != nil {
			t.Errorf("the same place with a source of no hole: %v", err)
		}
	})
	t.Run("a source of a character no name holds is refused", func(t *testing.T) {
		at := thermal + "#/Temperatures/0/Name"
		if _, err := quantity.Expand(rs, []platform.StatedRow{stated(at, "host.setting.a b")}); !errors.Is(err,
			binding.ErrRow) {
			t.Errorf("a setting named with a space: %v, want %v", err, binding.ErrRow)
		}
		if _, err := quantity.Expand(rs, []platform.StatedRow{stated(at, "host.setting.a_b")}); err != nil {
			t.Errorf("a setting named in a name's characters: %v", err)
		}
	})
	t.Run("two rows that bind one place are refused", func(t *testing.T) {
		_, err := quantity.Expand(rs, []platform.StatedRow{stated(thermal+"#/Temperatures/0/ReadingCelsius", "q:a"),
			stated(`/redfish/v1/Chassis/1/Thermal#/Temperatures/{i:Name="CPU1 Temp"}/ReadingCelsius`, "q:b")})
		if !errors.Is(err, quantity.ErrConflict) {
			t.Errorf("%v, want the second row refused", err)
		}
	})
	t.Run("rows past their bounds are refused", func(t *testing.T) {
		long := thermal + "#/Temperatures/0/" + strings.Repeat("n", 1<<10)
		name0 := stated(thermal+"#/Temperatures/0/Name", "q:a")
		for name, rows := range map[string][]platform.StatedRow{
			"a place over 1 KiB":       {stated(long, "q:x")},
			"more rows than the bound": slices.Repeat([]platform.StatedRow{name0}, 1<<15+1),
		} {
			if _, err := quantity.Expand(rs, rows); !errors.Is(err, binding.ErrTooLarge) {
				t.Errorf("%s: %v, want it over the bound", name, err)
			}
		}
		_, err := quantity.Expand(rs, slices.Repeat([]platform.StatedRow{name0}, 1<<15+1))
		if !errors.Is(err, quantity.ErrManyRows) {
			t.Errorf("more rows than the bound: %v, want them more than the bound on rows", err)
		}
		if _, err := quantity.Expand(rs, slices.Repeat([]platform.StatedRow{name0}, 1<<15)); errors.Is(err,
			quantity.ErrManyRows) || !errors.Is(err, quantity.ErrConflict) {
			t.Errorf("as many rows as the bound: %v, want them read, the second binding the first's place", err)
		}
		// A source that expands past 1 KiB is over it too, however short as written.
		wide := map[string]string{thermal: `{"` + strings.Repeat("k", 900) + `":1}`}
		_, err = quantity.Expand(resources(wide, nil), []platform.StatedRow{stated(thermal+"#/{k*}", "q:{k}{k}")})
		if !errors.Is(err, binding.ErrTooLarge) {
			t.Errorf("a source expanded past 1 KiB: %v, want it over the bound", err)
		}
		at := "q:{k}" + strings.Repeat("s", binding.MaxText-len("q:")-900)
		if _, err := quantity.Expand(resources(wide, nil), []platform.StatedRow{stated(thermal+"#/{k*}", at)}); err != nil {
			t.Errorf("a source expanded to 1 KiB: %v, want it taken", err)
		}
	})
}

// A body that is a bare scalar or not JSON binds nothing; one over its bounds, or built to cost what its size does
// not, refuses the first row that matches its path. Either is read once however many rows match it.
func TestStatedBodies(t *testing.T) {
	name := strings.Repeat("n", 1000)
	deep := strings.Repeat(`{"`+name+`":`, 60) + "[" + strings.Repeat("0,", 30000) + "0]" + strings.Repeat("}", 60)
	wide := `{"Pad":[` + strings.Repeat("0,", 1<<16) + "0]}"
	key := strings.Repeat("k", 990)
	for what, body := range map[string]string{"a number": "1", "not JSON": "{",
		"deep": deep, "wide": wide, "a pointer over 1 KiB": `{"` + strings.Repeat("k", 1<<10) + `":1}`,
		"pointers over 16 MiB in all": `{"` + key + `":[` + strings.Repeat("0,", 20000) + "0]}"} {
		rs := resources(map[string]string{thermal: body, gpuTemp: details[gpuTemp]}, nil)
		rows := []platform.StatedRow{stated(gpuTemp+"#/Reading", "q:a")}
		for i := range 64 {
			rows = append(rows, stated(fmt.Sprintf("/redfish/v1/Chassis/{c%d}/Thermal#/{p*}", i), "q:x"),
				stated(fmt.Sprintf("/redfish/v1/Chassis/{c%d}/Thermal#/{p*}/{i}", i), "q:x"))
		}
		var before, after runtime.MemStats
		runtime.GC()
		runtime.ReadMemStats(&before)
		_, err := quantity.Expand(rs, rows)
		runtime.ReadMemStats(&after)
		want := binding.ErrTooLarge
		if len(body) < 8 {
			want = quantity.ErrUnplaced
		}
		if !errors.Is(err, want) || !strings.Contains(err.Error(), "row 1 ") ||
			after.TotalAlloc-before.TotalAlloc > 256<<20 {
			t.Errorf("%s: %v after allocating %d bytes; want row 1 refused (%v), under 256 MiB", what, err,
				after.TotalAlloc-before.TotalAlloc, want)
		}
	}
}

// indexed is an error that names a row.
var indexed = regexp.MustCompile(`row [0-9]`)

// The pointers a stated row may bind are a body's scalars as a row reads them, and none of a body it binds nothing in.
func TestPointers(t *testing.T) {
	if got := quantity.Pointers([]byte(`{"Reading":1,"Status":{"State":"Enabled"},"Links":[]}`)); !slices.Equal(got,
		[]string{"/Reading", "/Status/State"}) {
		t.Errorf("Pointers = %q, want the two scalars", got)
	}
	for _, body := range []string{"{", "1", `{"Pad":[` + strings.Repeat("0,", 1<<16) + "0]}"} {
		if got := quantity.Pointers([]byte(body)); len(got) != 0 {
			t.Errorf("Pointers of %.8q... = %q, want none", body, got)
		}
	}
}
