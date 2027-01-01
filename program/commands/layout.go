// SPDX-License-Identifier: BSD-3-Clause

package commands

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"text/tabwriter"

	"github.com/sineferro/roost/format/layoutfile"
	"github.com/sineferro/roost/format/naming"
	"github.com/sineferro/roost/format/roostdir"
	"github.com/sineferro/roost/program/cli"
	"github.com/sineferro/roost/program/config"
	"github.com/sineferro/roost/program/exit"
)

const layoutLong = `Print where things are at PLACE of the roost, with every range of names written out:

  platforms/NAME  the parts of a machine as boxes, and what its air and its coolant pass in which order, from the
                  layout.yaml of the platform
  racks/NAME      what stands in which units of a rack, on which manifold, and whether there is a cooled door behind it
  halls/NAME      where the racks of a hall stand, which contained aisle each has in front of it and behind it, and
                  the pods of rows or racks that the hall names

All lengths are millimetres: across to the right, up, and away from who looks at the front, from the lower left front corner.
A hall is seen from its south side.

With --json a program gets the same as one JSON object. A hall names its racks and a rack its platforms: each has a call of
its own. The file is held to all that roost check holds it to.`

var layoutFlags = []config.Flag{
	RoostFlag,
	{Name: "json", Kind: config.Bool, Help: "print one JSON object"},
}

// Layout is the command that prints a machine's layout, a rack or a hall.
func Layout() cli.Tool {
	return cli.Tool{Use: "layout PLACE", Short: "Print where things are in a machine, a rack or a hall", Long: layoutLong,
		Exits: RoostExits(), Flags: layoutFlags, Args: 1,
		Run: func(_ context.Context, env config.Env, set map[string]string, args []string) error {
			eff, err := RoostSettings(env, layoutFlags, set, nil)
			if err != nil {
				return err
			}
			kind, name, _ := strings.Cut(strings.Join(args, ""), "/")
			if !slices.Contains([]string{"platforms", "racks", "halls"}, kind) || !naming.Valid(name) {
				return exit.Usagef("layout takes one place, as platforms/NAME, racks/NAME or halls/NAME")
			}
			r, err := roostdir.Open(eff["roost"].Val)
			if err != nil {
				return RoostExit(err)
			}
			defer r.Close()
			place, tell, err := layoutAt(r, kind, name)
			if err != nil {
				return RoostExit(err)
			}
			out := cli.NewOutput(env.Stdout)
			if eff["json"].Val != "true" {
				w := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
				tell(w)
				w.Flush()
				return out.Or(nil)
			}
			enc := json.NewEncoder(out)
			enc.SetIndent("", "  ")
			return out.Or(enc.Encode(place))
		}}
}

// layoutAt is what is at a place of the roost, and what writes it for a person.
func layoutAt(r *roostdir.Roost, kind, name string) (place any, tell func(io.Writer), err error) {
	switch kind {
	case "racks":
		k, err := r.Rack(name)
		return k, func(w io.Writer) { tellRack(w, k) }, err
	case "halls":
		h, err := r.Hall(name)
		return h, func(w io.Writer) { tellHall(w, h) }, err
	}
	m, err := r.Layout(name)
	if err == nil && m == nil {
		err = errors.New(kind + "/" + name + " has no layout.yaml")
	}
	return m, func(w io.Writer) { tellMachine(w, m) }, err
}

// by is a size as a person writes it.
func by(size [3]float64) string { return fmt.Sprintf("%g x %g x %g mm", size[0], size[1], size[2]) }

// cells are the columns of a box.
func cells(b layoutfile.Box) string {
	return fmt.Sprintf("%g\t%g\t%g\t%g\t%g\t%g", b.At[0], b.At[1], b.At[2], b.Size[0], b.Size[1], b.Size[2])
}

const boxColumns = "x\ty\tz\twide\thigh\tdeep"

func tellMachine(w io.Writer, m *layoutfile.Machine) {
	fmt.Fprintf(w, "%s, air %s, %s\n", by(m.Size), m.Airflow, m.From)
	for _, fluid := range []struct {
		name    string
		streams []layoutfile.Stream
	}{{"air", m.Air}, {"liquid", m.Liquid}} {
		for _, s := range fluid.streams {
			fmt.Fprintf(w, "\n%s %s", fluid.name, s.Name)
			if len(s.Movers) > 0 {
				fmt.Fprintf(w, ", moved by %s", strings.Join(s.Movers, ", "))
			}
			if s.CooledBy != "" {
				fmt.Fprintf(w, ", cooled by %s", s.CooledBy)
			}
			fmt.Fprintln(w)
			for i, parts := range s.Past {
				fmt.Fprintf(w, "%d\t%s\n", i+1, strings.Join(parts, ", "))
			}
		}
	}
	if len(m.Parts) > 0 {
		fmt.Fprintf(w, "\npart\ton\t%s\n", boxColumns)
	}
	for _, p := range m.Parts {
		fmt.Fprintf(w, "%s\t%s\t%s\n", p.Name, p.On, cells(p.Box))
	}
	if len(m.Unplaced) > 0 {
		fmt.Fprintf(w, "\nno place is given for %s\n", strings.Join(m.Unplaced, ", "))
	}
}

func tellRack(w io.Writer, k *layoutfile.Rack) {
	fmt.Fprintf(w, "%s, %d units of %g mm, %s\n", by(k.Size), k.Units, k.Pitch, k.From)
	if k.Door != nil {
		fmt.Fprint(w, "a cooled door behind it")
		if k.Door.Size[2] > 0 {
			fmt.Fprintf(w, ", %g mm deep", k.Door.Size[2])
		}
		fmt.Fprintln(w)
	}
	for _, m := range k.Manifolds {
		fed := "from outside of the rack"
		if m.FedBy != "" {
			fed = "by " + m.FedBy
		}
		fmt.Fprintf(w, "manifold %s, fed %s\n", m.Name, fed)
	}
	fmt.Fprintf(w, "\nunits\tslot\tplatform\tfaces\tair from\tmanifold\t%s\n", boxColumns)
	for _, s := range slices.Backward(k.Spots) {
		units := fmt.Sprint(s.Unit)
		if s.Units > 1 {
			units += fmt.Sprintf("-%d", s.Unit+s.Units-1)
		}
		what := s.Platform
		if s.Device != "" {
			what = "devices/" + s.Device
		}
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%s\t%s\n", units, s.Name, what, s.Faces, s.Breathes, s.Manifold, cells(s.Box))
	}
}

func tellHall(w io.Writer, h *layoutfile.Hall) {
	fmt.Fprintf(w, "%s, %s\n", by(h.Size), h.From)
	if len(h.Aisles) > 0 {
		fmt.Fprintf(w, "\naisle\tcontains\tbetween\t%s\n", boxColumns)
	}
	for _, a := range h.Aisles {
		fmt.Fprintf(w, "%s\t%s\t%s, %s\t%s\n", a.Name, a.Contains, a.Rows[0], a.Rows[1], cells(a.Box))
	}
	if len(h.Pods) > 0 {
		fmt.Fprint(w, "\npod\taisle\trows\tracks\n")
	}
	for _, p := range h.Pods {
		// A pod of racks has their places in the column of the rows.
		aisle, of := cmp.Or(p.Aisle.Name, "-"), slices.Concat(p.Rows, p.Racks)
		fmt.Fprintf(w, "%s\t%s\t%s\t%d\n", p.Name, aisle, strings.Join(of, ", "), len(p.Stands))
	}
	fmt.Fprintf(w, "\nstand\track\tfaces\tin front\tbehind\t%s\n", boxColumns)
	open := func(aisle string) string {
		if aisle == "" {
			return "open"
		}
		return aisle
	}
	for _, s := range h.Stands {
		fmt.Fprintf(w, "%s/%d\t%s\t%s\t%s\t%s\t%s\n", s.Row, s.Number, s.Rack, s.Faces, open(s.FrontAisle), open(s.RearAisle),
			cells(s.Box))
	}
}
