// SPDX-License-Identifier: BSD-3-Clause

package platform_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/sineferro/roost/platform"
	"github.com/sineferro/roost/testing/testkit"
)

const (
	sumA   = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	sumB   = "fedcba9876543210fedcba9876543210fedcba9876543210fedcba9876543210"
	header = "apiVersion: roost/v1\nkind: Images\nimages:\n"
)

func TestFirmwareRuleOutcomes(t *testing.T) {
	const rule = "  gpu.fw: {realisedBy: ac-cycle}"
	t.Run("T-MODEL-362", func(t *testing.T) {
		for _, c := range []struct {
			name, rule string
			loads      bool
		}{
			{"no outcome keys", "{realisedBy: ac-cycle}", true},
			{"an apply time", "{realisedBy: ac-cycle, applyFor: 90s}", true},
			{"an apply time of an hour", "{realisedBy: ac-cycle, applyFor: 1h}", true},
			{"fallback", "{realisedBy: ac-cycle, interrupted: fallback}", true},
			{"dark", "{realisedBy: ac-cycle, interrupted: dark}", true},
			{"recovery with its text", "{realisedBy: ac-cycle, interrupted: recovery, recovery: BOOT-1}", true},
			{"all three", "{realisedBy: ac-cycle, applyFor: 5s, interrupted: recovery, recovery: BOOT-1}", true},
			{"an apply time under the phase's key", "{realisedBy: ac-cycle, apply: 90s}", false},
			{"a text with a control character", "{realisedBy: ac-cycle, interrupted: recovery, recovery: \"BOOT\\t1\"}", false},
			{"an apply time past an hour", "{realisedBy: ac-cycle, applyFor: 61m}", false},
			{"an apply time below none", "{realisedBy: ac-cycle, applyFor: -1s}", false},
			{"an outcome that is none", "{realisedBy: ac-cycle, interrupted: brick}", false},
			{"recovery with no text", "{realisedBy: ac-cycle, interrupted: recovery}", false},
			{"recovery with an empty text", "{realisedBy: ac-cycle, interrupted: recovery, recovery: ''}", false},
			{"a text with no recovery", "{realisedBy: ac-cycle, recovery: BOOT-1}", false},
			{"a text with fallback", "{realisedBy: ac-cycle, interrupted: fallback, recovery: BOOT-1}", false},
			{"a text with dark", "{realisedBy: ac-cycle, interrupted: dark, recovery: BOOT-1}", false},
			{"a text past its bound", "{realisedBy: ac-cycle, interrupted: recovery, recovery: " +
				strings.Repeat("x", 257) + "}", false},
		} {
			t.Run(c.name, func(t *testing.T) {
				hw := with("hardware.yaml", rule, "  gpu.fw: "+c.rule)
				p, err := platform.Load(tree(map[string]string{"hardware.yaml": hw}), b1)
				if c.loads != (err == nil) {
					t.Fatalf("Load = %v; want it to load: %v", err, c.loads)
				}
				if err != nil && !errors.Is(err, platform.ErrMalformed) {
					t.Errorf("refused as %v, want malformed", err)
				}
				if c.loads && p.Hardware.FirmwareRules["gpu.fw"].RealisedBy != "ac-cycle" {
					t.Errorf("rule read as %+v", p.Hardware.FirmwareRules["gpu.fw"])
				}
			})
		}
		t.Run("the keys are read as written", func(t *testing.T) {
			hw := with("hardware.yaml", rule,
				"  gpu.fw: {realisedBy: ac-cycle, applyFor: 90s, interrupted: recovery, recovery: BOOT-1}")
			p, err := platform.Load(tree(map[string]string{"hardware.yaml": hw}), b1)
			if err != nil {
				t.Fatal(err)
			}
			want := platform.FirmwareRule{RealisedBy: "ac-cycle", ApplyFor: 90 * time.Second, Interrupted: "recovery",
				Recovery: "BOOT-1"}
			if got := p.Hardware.FirmwareRules["gpu.fw"]; got != want {
				t.Errorf("read %+v, want %+v", got, want)
			}
		})
	})
}

func TestImages(t *testing.T) {
	update := bmcWith("{firmware-update: {refusals: {bad: {now: {status: 400, form: empty}}}}}")
	load := func(images string) (*platform.Platform, error) {
		files := map[string]string{bmcSet: update}
		if images != "" {
			files["images.yaml"] = header + images
		}
		return platform.Load(tree(files), b1)
	}
	t.Run("the images of a tree", func(t *testing.T) {
		for _, c := range []struct {
			name, images string
			err          error
		}{
			{"a tree with no images", "", nil},
			{"an image that sets a version", "  - {sha256: " + sumA + ", sets: {gpu.fw: '2.0'}}\n", nil},
			{"an image that is refused by a form the set states", "  - {sha256: " + sumA + ", refuse: bad}\n", nil},
			{"two images", "  - {sha256: " + sumA + ", sets: {gpu.fw: '2.0'}}\n  - {sha256: " + sumB + ", refuse: bad}\n", nil},
			{"no images", "  []\n", nil},
			{"a digest in upper case", "  - {sha256: " + strings.ToUpper(sumA) + ", refuse: bad}\n", platform.ErrMalformed},
			{"a short digest", "  - {sha256: abc, refuse: bad}\n", platform.ErrMalformed},
			{"a digest of 65 digits", "  - {sha256: " + sumA + "0, refuse: bad}\n", platform.ErrMalformed},
			{"a digest with a prefix", "  - {sha256: x" + sumA + ", refuse: bad}\n", platform.ErrMalformed},
			{"a digest twice", "  - {sha256: " + sumA + ", refuse: bad}\n  - {sha256: " + sumA + ", refuse: bad}\n",
				platform.ErrMalformed},
			{"an image that sets nothing and is not refused", "  - {sha256: " + sumA + "}\n", platform.ErrMalformed},
			{"an image that sets and is refused", "  - {sha256: " + sumA + ", sets: {gpu.fw: '2.0'}, refuse: bad}\n",
				platform.ErrMalformed},
			{"a refusal that is no name", "  - {sha256: " + sumA + ", refuse: 'a b'}\n", platform.ErrMalformed},
			{"a version for no firmware", "  - {sha256: " + sumA + ", sets: {gpu.nothing: '2.0'}}\n", platform.ErrReference},
			{"a version that is empty", "  - {sha256: " + sumA + ", sets: {gpu.fw: ''}}\n", platform.ErrMalformed},
			{"a refusal the set does not state", "  - {sha256: " + sumA + ", refuse: elsewhere}\n", platform.ErrReference},
			{"an unknown member", "  - {sha256: " + sumA + ", refuse: bad, length: 1}\n", platform.ErrMalformed},
			{"an image of one byte that text may follow", "  - {sha256: " + sumA + ", size: 1, refuse: bad}\n", nil},
			{"an image of the most bytes a set may take", "  - {sha256: " + sumA + ", size: 4294967296, refuse: bad}\n", nil},
			{"an image past the most bytes a set may take", "  - {sha256: " + sumA + ", size: 4294967297, refuse: bad}\n",
				platform.ErrMalformed},
			{"an image of no bytes", "  - {sha256: " + sumA + ", size: 0, refuse: bad}\n", platform.ErrMalformed},
			{"a size below none", "  - {sha256: " + sumA + ", size: -1, refuse: bad}\n", platform.ErrMalformed},
			{"a size with no digest", "  - {size: 1, refuse: bad}\n", platform.ErrMalformed},
			{"a digest with a size and without", "  - {sha256: " + sumA + ", size: 1, refuse: bad}\n  - {sha256: " + sumA +
				", refuse: bad}\n", platform.ErrMalformed},
		} {
			t.Run(c.name, func(t *testing.T) {
				p, err := load(c.images)
				if c.err == nil && err != nil || c.err != nil && !errors.Is(err, c.err) {
					t.Fatalf("Load = %v, want %v", err, c.err)
				}
				if err != nil && strings.Contains(testkit.Unplaced(err.Error()), "elsewhere") {
					t.Errorf("refused as %v, want fixed words", err)
				}
				if err == nil && c.images != "" && c.images != "  []\n" && len(p.Images.Entries) == 0 {
					t.Error("loaded with no images")
				}
			})
		}
		t.Run("more images than a tree holds", func(t *testing.T) {
			images := func(n int) string {
				var b strings.Builder
				for i := range n {
					fmt.Fprintf(&b, "  - {sha256: %064x, refuse: bad}\n", i+1)
				}
				return b.String()
			}
			if _, err := load(images(64)); err != nil {
				t.Errorf("Load of 64 = %v, want it loaded", err)
			}
			if _, err := load(images(65)); !errors.Is(err, platform.ErrMalformed) {
				t.Errorf("Load of 65 = %v, want malformed", err)
			}
		})
		t.Run("the images are read as written", func(t *testing.T) {
			p, err := load("  - {sha256: " + sumA + ", sets: {gpu.fw: '2.0'}}\n" +
				"  - {sha256: " + sumB + ", size: 7, refuse: bad}\n")
			if err != nil {
				t.Fatal(err)
			}
			if e := p.Images.Entries; len(e) != 2 || e[0].SHA256 != sumA || e[0].Sets["gpu.fw"] != "2.0" || e[0].Refuse != "" ||
				e[0].Size != nil || e[1].Size == nil || *e[1].Size != 7 {
				t.Errorf("read %+v", e)
			}
		})
	})
}

// FuzzImages holds the images file to its word: whatever it holds, the tree loads with at most 64 images, each of a
// digest, a size if any that a set may take, and exactly one of versions and a refusal the set states, or is refused.
func FuzzImages(f *testing.F) {
	for _, seed := range []string{"  - {sha256: " + sumA + ", sets: {gpu.fw: '2.0'}}\n",
		"  - {sha256: " + sumA + ", refuse: bad}\n",
		"  - {sha256: x, refuse: bad}\n", "  - {sha256: " + sumA + "}\n", "  []\n", "  - {sha256: " + sumA + ", refuse: nope}\n",
		"  - {sha256: " + sumA + ", sets: {nothing: 1}}\n", "",
		"  - {sha256: " + sumA + ", size: 7, refuse: bad}\n", "  - {sha256: " + sumA + ", size: 0, refuse: bad}\n"} {
		f.Add(seed)
	}
	update := bmcWith("{firmware-update: {refusals: {bad: {now: {status: 400, form: empty}}}}}")
	f.Fuzz(func(t *testing.T, images string) {
		p, err := platform.Load(tree(map[string]string{bmcSet: update, "images.yaml": header + images}), b1)
		if err != nil {
			if !errors.Is(err, platform.ErrMalformed) && !errors.Is(err, platform.ErrReference) &&
				!errors.Is(err, platform.ErrTooLarge) {
				t.Fatalf("refused as %v, want malformed, a reference or too large", err)
			}
			return
		}
		seen := map[string]bool{}
		for _, e := range p.Images.Entries {
			if seen[e.SHA256] || len(e.SHA256) != 64 || (len(e.Sets) == 0) == (e.Refuse == "") || len(p.Images.Entries) > 64 ||
				e.Refuse != "" && e.Refuse != "bad" || e.Size != nil && (*e.Size <= 0 || *e.Size > 4<<30) {
				t.Fatalf("loaded the image %+v of %d", e, len(p.Images.Entries))
			}
			seen[e.SHA256] = true
		}
	})
}
