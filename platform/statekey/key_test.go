// SPDX-License-Identifier: BSD-3-Clause

package statekey_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/sineferro/roost/platform"
	"github.com/sineferro/roost/platform/statekey"
)

// names are identifiers in the platform's grammar, at the edges of it.
var names = []string{"a", "A", "0", "host", "gpu1", "psu-2", "nic_1", "Z9-z_0", strings.Repeat("n", 128)}

// every is a key of each class, its owner and names built from n and m.
func every(n, m string) []statekey.Key {
	return []statekey.Key{
		statekey.Quantity(n), statekey.Quantity(n + "." + m), statekey.Serial(n), statekey.PartNumber(n),
		statekey.UUID(n), statekey.NodeGUID(n), statekey.MAC(n, m), statekey.GUID(n, m), statekey.Held(n), statekey.Biased(n),
		statekey.Faulted(n, statekey.FaultAbsent), statekey.Faulted(n, statekey.FaultPostHang),
		statekey.Faulted(n, statekey.FaultMisseat), statekey.Region(n, statekey.LinkWidth),
		statekey.Region(n, statekey.HealthRegion), statekey.Region(n, statekey.KeptHealth),
		statekey.Region(n, statekey.PowerRegion), statekey.Region(n, statekey.BootProgress),
		statekey.Region(n, statekey.BootProgressSince), statekey.Region(n, statekey.OSResponse),
		statekey.Region(n, statekey.Resets),
		statekey.Region(n, statekey.BootTarget), statekey.Region(n, statekey.BootConsumedNext),
		statekey.Slot(n, m, statekey.Active), statekey.Slot(n, m, statekey.Pending),
		statekey.Staged(n, m), statekey.Setting(n, m+".x.y"), statekey.Attached(n, m),
		statekey.Unplugged(n, m), statekey.LinkDown(n, m),
		statekey.Limit(n+"."+m, statekey.UpperCritical), statekey.Region(n, statekey.HealthRollup),
		statekey.LimitHysteresis(n+"."+m, statekey.LowerHysteresis), statekey.MetalLimit(n+"."+m, statekey.UpperCritical),
		statekey.AlarmSet(n), statekey.Alarm(n, statekey.Limit(m+".x", statekey.UpperCritical)),
	}
}

// rebuilt is k made again from its parts, as its class says.
func rebuilt(k statekey.Key) statekey.Key {
	switch k.Class() {
	case statekey.QuantityKey:
		return statekey.Quantity(k.Name())
	case statekey.InputKey:
		return statekey.Input(k.Name())
	case statekey.FaultKey:
		return statekey.Faulted(k.Owner(), k.Name())
	case statekey.RegionKey:
		return statekey.Region(k.Owner(), k.Name())
	case statekey.SlotKey:
		return statekey.Slot(k.Owner(), k.Name(), k.Slot())
	case statekey.StagedKey:
		return statekey.Staged(k.Owner(), k.Name())
	case statekey.SettingKey:
		return statekey.Setting(k.Owner(), k.Name())
	case statekey.MediaKey:
		return statekey.Attached(k.Owner(), k.Name())
	case statekey.CableKey:
		return statekey.Unplugged(k.Owner(), k.Name())
	case statekey.LinkDownKey:
		return statekey.LinkDown(k.Owner(), k.Name())
	case statekey.LimitKey:
		return statekey.Limit(k.Owner(), k.Name())
	case statekey.MetalLimitKey:
		return statekey.MetalLimit(k.Owner(), k.Name())
	case statekey.AlarmSetKey:
		return statekey.AlarmSet(k.Owner())
	case statekey.AlarmKey:
		return statekey.Alarm(k.Owner(), statekey.Key(k.Name()))
	}
	return ""
}

func TestParseKey(t *testing.T) {
	t.Run("every class's constructor output parses, prints the same bytes and takes apart to itself", func(t *testing.T) {
		n := 0
		for _, owner := range names {
			for _, name := range names {
				for _, k := range every(owner, name) {
					n++
					got, err := statekey.Parse(k.String())
					if err != nil || got != k || rebuilt(got) != k || k.Class() == 0 {
						t.Errorf("ParseKey(%q) = %q, %v; rebuilt %q", k, got, err, rebuilt(got))
					}
				}
			}
		}
		if n < 1000 {
			t.Errorf("%d keys tried", n)
		}
	})
	t.Run("a key says its class, owner and names", func(t *testing.T) {
		for _, c := range []struct {
			key               statekey.Key
			class             statekey.KeyClass
			owner, name, slot string
		}{
			{"q:gpu1.temp0", statekey.QuantityKey, "", "gpu1.temp0", ""},
			{"i:psu1.load0", statekey.InputKey, "", "psu1.load0", ""},
			{"f:psu1.out.hold", statekey.FaultKey, "psu1.out", "hold", ""},
			{"f:host.absent", statekey.FaultKey, "host", "absent", ""},
			{"node.power", statekey.RegionKey, "node", "power", ""},
			{"host.boot-order", statekey.RegionKey, "host", "boot-order", ""},
			{"gpu1.fw.pending", statekey.SlotKey, "gpu1", "fw", "pending"},
			{"card.mode.passed", statekey.SlotKey, "card", "mode", "passed"},
			{"host.halted", statekey.RegionKey, "host", "halted", ""},
			{"host.setting.a.b.c", statekey.SettingKey, "host", "a.b.c", ""},
			{"host.staged.Boot Mode", statekey.StagedKey, "host", "Boot Mode", ""},
			{"host.media.Slot1", statekey.MediaKey, "host", "Slot1", ""},
			{"host.cable.NIC.Slot.1", statekey.CableKey, "host", "NIC.Slot.1", ""},
			{"host.link-down.NIC.Slot.1", statekey.LinkDownKey, "host", "NIC.Slot.1", ""},
			{"a:gpu-hot", statekey.AlarmSetKey, "gpu-hot", "", ""},
			{"a:gpu-hot:l:gpu1.temp0.upper-critical", statekey.AlarmKey, "gpu-hot", "l:gpu1.temp0.upper-critical", ""},
		} {
			got, err := statekey.Parse(c.key.String())
			if err != nil || got.Class() != c.class || got.Owner() != c.owner || got.Name() != c.name ||
				got.Slot() != c.slot {
				t.Errorf("%q: class %d, owner %q, name %q, slot %q (%v); want %d, %q, %q, %q", c.key, got.Class(),
					got.Owner(), got.Name(), got.Slot(), err, c.class, c.owner, c.name, c.slot)
			}
		}
	})
	t.Run("a setting name holding dots parses whole", func(t *testing.T) {
		k, err := statekey.Parse("host.setting.Order/Order.0.x")
		if err != nil || k.Name() != "Order/Order.0.x" || k.Owner() != "host" {
			t.Errorf("%q, %v; want the whole name under host", k.Name(), err)
		}
	})
	t.Run("text outside the grammar is refused, quoting none of it", func(t *testing.T) {
		const canary = "zq9canary"
		for name, s := range map[string]string{
			"nothing":                     "",
			"an empty owner":              ".power",
			"an empty owner of a slot":    ".fw.active",
			"a bare quantity":             "q:",
			"a bare input":                "i:",
			"a bare fault":                "f:",
			"a bare alarm":                "a:",
			"an alarm by no key":          "a:hot:",
			"an alarm by an alarm":        "a:hot:a:cold",
			"an alarm of no name":         "a:h t",
			"a prefix of no class":        "x:host.power",
			"a trailing dot":              "host.power.",
			"a region and a dot":          "host.",
			"an owner alone":              "host",
			"a word that is no region":    "host." + canary,
			"a word of the wrong case":    "host.Power",
			"a slot that is neither":      "gpu1.fw.old",
			"a slot with a dot":           "gpu1.fw.active.x",
			"a setting with no name":      "host.setting.",
			"a staged with no name":       "host.staged.",
			"a media with no slot":        "host.media.",
			"an owner that is no name":    "a b.power",
			"an owner with a dot":         "a.b.power",
			"a fault with no target":      "f:.hold",
			"a fault that is none":        "f:host.melted",
			"a fault with no fault":       "f:host",
			"a fault of a target no name": "f:a b.absent",
			"text that is no UTF-8":       "host.setting.\xff",
			"a key over the bound":        "q:" + strings.Repeat("x", 1<<20),
		} {
			k, err := statekey.Parse(s)
			if !errors.Is(err, statekey.ErrKey) || k != "" || strings.Contains(err.Error(), canary) {
				t.Errorf("%s: %q, %v; want ErrKey, quoting nothing", name, k, err)
			}
		}
	})
	t.Run("the names of the grammar are the platform's identifiers", func(t *testing.T) {
		for _, n := range []string{"", "-a", "_a", "a.b", "a b", "a/b", "a:b", "é"} {
			if platform.IsName(n) {
				t.Errorf("%q is taken for a name", n)
			}
			if k, err := statekey.Parse(n + ".power"); err == nil {
				t.Errorf("the owner %q parsed as %q", n, k)
			}
		}
	})
}

// A part's identity is known by the names kept for it alone, and by no signal's that is close to one.
func TestIdentity(t *testing.T) {
	type told struct {
		key  statekey.Key
		kind statekey.NumberKind
		port string
	}
	for k, want := range map[statekey.Key]told{
		statekey.Serial("card1"):         {"q:card1.serial", statekey.SerialKind, ""},
		statekey.PartNumber("card1"):     {"q:card1.part-number", statekey.PartNumberKind, ""},
		statekey.UUID("card1"):           {"q:card1.uuid", statekey.UUIDKind, ""},
		statekey.MAC("card1", "NIC.1-1"): {"q:card1.mac.NIC.1-1", statekey.MACKind, "NIC.1-1"},
		statekey.GUID("card1", "1"):      {"q:card1.guid.1", statekey.PortGUIDKind, "1"},
		statekey.NodeGUID("card1"):       {"q:card1.guid", statekey.NodeGUIDKind, ""},
	} {
		if part, f, port := k.Identity(); (told{k, f, port}) != want || part != "card1" {
			t.Errorf("%q tells kind %d of %q, port %q; want %+v of card1", k, f, part, port, want)
		}
	}
	for _, k := range []statekey.Key{
		"q:card1.mac", "q:card1.guid.", "q:card1.mac.", "q:card1.mac.P 1", "q:card1.mac.P/1", "q:card1.guid.P{1}",
		"q:card1.guid.\n",
		"q:card1.mac.\u00e9", "q:card1.uuid.1", "q:card1.serial.", "q:card1.temp0", "q:card1.a.serial", "q:card1",
		"q:.uuid", "q:/redfish/v1/Chassis/1#/SerialNumber", "q:a b.uuid", "card1.uuid", "i:card1.uuid", "f:card1.uuid.hold",
		"q:", "",
	} {
		if part, f, port := k.Identity(); f != statekey.NoNumber || part+port != "" {
			t.Errorf("%q tells kind %d of %q, port %q; want of none", k, f, part, port)
		}
	}
}

func FuzzParseKey(f *testing.F) {
	for _, k := range every("host", "name") {
		f.Add(k.String())
	}
	for _, s := range []string{"", "q:", "f:", "i:", "i:a.b", "node.power", "a.b.c.d", "x.setting.", ".", "..", "q:\xff",
		"f:a.b.hold", "f:a.b.offset", "f:.offset", "f:a.b.misseat", "a.health-kept.x", "a.cable.", "a.cable.b.c", "a.link-down.",
		"a.link-down.b.c"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		k, err := statekey.Parse(s)
		if err != nil {
			if k != "" || k.Class() != 0 || !errors.Is(err, statekey.ErrKey) {
				t.Fatalf("a refusal gave %q, class %d, %v", k, k.Class(), err)
			}
			return
		}
		again, err := statekey.Parse(k.String())
		if err != nil || again != k || k.String() != s || rebuilt(k) != k {
			t.Fatalf("%q parsed to %q, then %q (%v), rebuilt %q", s, k, again, err, rebuilt(k))
		}
		if part, f, port := k.Identity(); (f != statekey.NoNumber) != (part != "") ||
			part != "" && (!strings.HasPrefix(s, "q:"+part+".") || !strings.HasSuffix(s, port)) {
			t.Fatalf("%q tells kind %d of %q, port %q", s, f, part, port)
		}
	})
}

// The platform reads a computer's boot progress by the region word machine keys it by, which it cannot import.
func TestBootProgressIsTheWordPlatformReads(t *testing.T) {
	p := &platform.Platform{Hardware: platform.Hardware{
		Wiring:     map[string]platform.Wiring{"bmc": {Power: "host"}},
		Statechart: map[string]platform.Chart{"host": {Regions: []string{statekey.PowerRegion, statekey.BootProgress}}}}}
	if !p.Booting("bmc") {
		t.Error("a computer with the machine's boot progress region does not boot")
	}
}

func TestAlarmText(t *testing.T) {
	at := time.Date(2026, 3, 4, 12, 0, 5, 5e8, time.UTC)
	for _, value := range []string{"95.0", "", "two words"} {
		since, got, ok := statekey.Since(statekey.SinceText(at, value))
		if !ok || !since.Equal(at) || got != value {
			t.Errorf("%q since %s reads back as %q since %s", value, at, got, since)
		}
	}
	if _, _, ok := statekey.Since("95.0"); ok {
		t.Error("a text with no time is read")
	}
}

// A limit's key ends in one of the six limits after a signal, and its number is a quantity of the same name.
func TestLimit(t *testing.T) {
	k, err := statekey.Parse("l:gpu1.temp0.upper-critical")
	if err != nil || k.Class() != statekey.LimitKey || k.Owner() != "gpu1.temp0" || k.Name() != statekey.UpperCritical {
		t.Errorf("the key is %+v, %v", k.Parts(), err)
	}
	for _, text := range []string{"l:gpu1.temp0", "l:upper-critical", "l:.upper-critical", "l:gpu1.temp0.upper", "l:",
		"m:gpu1.temp0", "m:gpu1.temp0.upper-hysteresis"} {
		if _, err := statekey.Parse(text); err == nil {
			t.Errorf("%q is a key", text)
		}
	}
	if n := statekey.LimitNumber("gpu1.temp0", statekey.UpperCritical); n != "q:gpu1.temp0.upper-critical" {
		t.Errorf("its number is at %s", n)
	}
	h := statekey.LimitHysteresis("gpu1.temp0", statekey.HysteresisOf(statekey.LowerFatal))
	if h != "q:gpu1.temp0.lower-hysteresis" ||
		statekey.HysteresisOf(statekey.UpperCaution) != statekey.UpperHysteresis {
		t.Errorf("the hysteresis of a lower limit is at %s", h)
	}
	for _, past := range []bool{false, true} {
		if number, is := statekey.Metal(statekey.MetalText("90", past)); number != "90" || is != past {
			t.Errorf("the metal's number is read as %q, past %v, want 90 and %v", number, is, past)
		}
	}
	if statekey.LimitHealth(statekey.LowerCaution) != statekey.HealthWarning ||
		statekey.LimitHealth(statekey.LowerFatal) != statekey.HealthCritical {
		t.Error("a caution is no warning, or a fatal limit not critical")
	}
}
