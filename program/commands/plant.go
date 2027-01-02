// SPDX-License-Identifier: BSD-3-Clause

package commands

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"
	"text/tabwriter"

	"github.com/sineferro/roost/format/naming"
	"github.com/sineferro/roost/format/plantfile"
	"github.com/sineferro/roost/format/roostdir"
	"github.com/sineferro/roost/program/cli"
	"github.com/sineferro/roost/program/config"
	"github.com/sineferro/roost/program/exit"
)

const plantLong = `Print the plant NAME of the roost as it resolves, from plants/NAME.yaml, with what its stands say is there:
its halls, the racks that stand in them, the units that draw power with their feeds and loops, and how many there are of
feeds, PDUs and loops.

With --json a program gets all of it as one JSON object, with the numbers of all that it names, as a simulator takes it.

A plant whose file has no stands is refused: only a program that says what stands can resolve it.`

var plantFlags = []config.Flag{
	RoostFlag,
	{Name: "json", Kind: config.Bool, Help: "print one JSON object"},
}

// maxPlantBytes is the most bytes that a plant is printed in: what Decode reads.
var maxPlantBytes = plantfile.MaxPlantBytes

// Plant is the command that prints a plant resolved.
func Plant() cli.Tool {
	return cli.Tool{Use: "plant NAME", Short: "Print a plant resolved", Long: plantLong,
		Exits: RoostExits(), Flags: plantFlags, Args: 1,
		Run: func(_ context.Context, env config.Env, set map[string]string, args []string) error {
			eff, err := RoostSettings(env, plantFlags, set, nil)
			if err != nil {
				return err
			}
			name := strings.Join(args, "")
			if !naming.Valid(name) {
				return exit.Usagef("plant takes one name, of a file of plants/")
			}
			r, err := roostdir.Open(eff["roost"].Val)
			if err != nil {
				return RoostExit(err)
			}
			defer r.Close()
			p, err := r.Plant(name, nil)
			if err != nil {
				return RoostExit(err)
			}
			var resolved []byte
			if eff["json"].Val == "true" {
				if resolved, err = json.Marshal(p); err != nil {
					return RoostExit(err)
				}
				// With its last line end, as it is read.
				if resolved = append(resolved, '\n'); len(resolved) > maxPlantBytes {
					return RoostExit(fmt.Errorf("roost: plants/%s.yaml %w: resolved, it is over the bytes a plant may take",
						name, plantfile.ErrInvalid))
				}
			}
			out := cli.NewOutput(env.Stdout)
			if eff["json"].Val != "true" {
				w := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
				tellPlant(w, p)
				w.Flush()
				return out.Or(nil)
			}
			_, err = out.Write(resolved)
			return out.Or(err)
		}}
}

func tellPlant(w io.Writer, p *plantfile.Plant) {
	fmt.Fprintf(w, "%d racks and %d units on %d feeds, %d PDUs and %d loops\n", len(p.Stands), len(p.Units), len(p.Feeds),
		len(p.PDUs), len(p.Loops))
	fmt.Fprint(w, "\nrack\tstand\tfile\tdoor on\n")
	for _, name := range slices.Sorted(maps.Keys(p.Stands)) {
		r := p.Stands[name]
		fmt.Fprintf(w, "%s\t%s/%s/%d\t%s\t%s\n", name, r.Hall, r.Row, r.Number, r.Rack, r.DoorLoop)
	}
	fmt.Fprint(w, "\nunit\tof\tfeeds\tloops\n")
	for _, name := range slices.Sorted(maps.Keys(p.Units)) {
		u := p.Units[name]
		of := u.Platform
		if u.Device != "" {
			of = "devices/" + u.Device
		}
		feeds := slices.Clone(u.Feeds)
		for i, f := range feeds {
			if f == "" {
				feeds[i] = "mains"
			}
		}
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\n", name, of, strings.Join(feeds, ", "), strings.Join(u.Loops, ", "))
	}
}
