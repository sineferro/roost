// SPDX-License-Identifier: BSD-3-Clause

package commands

import (
	"context"
	"errors"
	"fmt"
	"os"
	"regexp"
	"strings"

	"github.com/sineferro/roost/format/roostdir"
	"github.com/sineferro/roost/pci"
	"github.com/sineferro/roost/platform"
	"github.com/sineferro/roost/program/cli"
	"github.com/sineferro/roost/program/config"
	"github.com/sineferro/roost/program/exit"
)

const pciLong = `Write the PCI layout of a computer of a platform tree from listings of its functions, as its operating system
gives them: platforms/<platform>/pci/<computer>/<name>.yaml.

Each LISTING is a file in one of three forms, known by its first line:

  functions  a line for each function, as "0000:01:00.0 vendor=0x1234 device=0xabcd class=0x060400 numa_node=0", a key for
             each file that sysfs has of it and the value as it is there. Read besides are subsystem_vendor and
             subsystem_device, revision, secondary_bus_number, current_link_speed and current_link_width, max_link_speed
             and max_link_width, and root, as root=pci0000:00, the root's directory. All but the first three may be left
             out or, root aside, be empty; numa is another name of numa_node, and any other key is passed over
  paths      the path of each function below /sys/devices, one to a line, or all that find /sys/devices prints
  lspci      the output of lspci -nn -vv, or with more v

All are of one computer, and are read together: each gives the facts it has, and two that disagree are refused. At least
one gives the ids and class of every function. A function's parent is written only where a listing proves it: a path, or the
bus that a bridge is said to have on its far side. What lspci read as all ones, of a function that had dropped off the bus,
is not known: another listing has to give its class. What no listing says is named in the function's unsaid. No serial number,
network address or other mark of one unit is read or written, but --from is written as given: name no site and no host.

The layout is for the firmware that --firmware names, or, without it, for every bundle, and is then the computer's only one.
A layout that roost check would refuse is not written, and one that is there is replaced only with --replace.`

var pciExits = []exit.Row{
	{Kind: exit.OK, Words: "done"},
	{Kind: exit.Usage, Words: "usage error: a bad flag or argument, or a directory or listing that is not there or\n" +
		"cannot be used"},
	{Kind: exit.Policy, Words: "a listing, the layout or the roost is refused, or the layout is there already"},
	{Kind: exit.Internal, Words: "internal error"},
}

var pciFlags = []config.Flag{
	RoostFlag,
	{Name: "platform", Help: "the platform tree to write into; required"},
	{Name: "computer", Help: "the computer of its hardware that was listed; required"},
	{Name: "name", Help: "the name of the layout, as that of the firmware level; required"},
	{Name: "from", Help: "where the listings were taken, in words that the file keeps; required"},
	{Name: "firmware", Help: "the firmware the listings were taken at, as <kind>[/<class>].<firmware>=<version>, with " +
		"commas between"},
	{Name: "parts", Help: "the components that functions are of, as <address>=<component>, with commas between"},
	{Name: "replace", Kind: config.Bool, Help: "write in place of a layout of that name"},
}

// PCI is the command that writes a platform's PCI layout.
func PCI() cli.Tool {
	return cli.Tool{Use: "pci LISTING...", Short: "Write a platform's PCI layout from listings of its functions", Long: pciLong,
		Exits: pciExits, Flags: pciFlags, Args: cli.AnyArgs,
		Run: func(_ context.Context, env config.Env, set map[string]string, args []string) error {
			eff, err := RoostSettings(env, pciFlags, set, nil)
			if err != nil {
				return err
			}
			for _, name := range []string{"platform", "computer", "name", "from"} {
				if eff[name].Val == "" {
					return exit.Usagef("--platform, --computer, --name and --from are required")
				}
			}
			if len(args) == 0 {
				return exit.Usagef("a listing is required")
			}
			firmware, parts, err := pciGiven(eff["firmware"].Val, eff["parts"].Val)
			if err != nil {
				return err
			}
			listings, err := pciListings(args)
			if err != nil {
				return err
			}
			l, err := platform.NewPCILayout(eff["from"].Val, firmware, parts, listings...)
			if err != nil {
				return &exit.Error{Kind: exit.Policy, Err: errors.New(strings.TrimPrefix(err.Error(), "platform: "))}
			}
			r, err := roostdir.Open(eff["roost"].Val)
			if err != nil {
				return RoostExit(err)
			}
			defer r.Close()
			file, err := r.WritePCILayout(eff["platform"].Val, eff["computer"].Val, eff["name"].Val, l,
				eff["replace"].Val == "true")
			if errors.Is(err, roostdir.ErrExists) {
				err = fmt.Errorf("%w; --replace writes it anew", err)
			}
			if err != nil {
				return RoostExit(err)
			}
			if _, err := fmt.Fprintf(env.Stdout, "%s\n%s\n", file, pciSummary(l)); err != nil {
				return &exit.Error{Kind: exit.Internal, Err: err}
			}
			return nil
		}}
}

// pciFirmware is one firmware of --firmware and its version.
var pciFirmware = regexp.MustCompile(`^([^\s,=.]+\.[^\s,=]+)=(.+)$`)

// pciGiven reads what --firmware and --parts say.
func pciGiven(firmware, parts string) (map[string]string, map[pci.Address]string, error) {
	var versions map[string]string
	if firmware != "" {
		versions = map[string]string{}
		last := ""
		for item := range strings.SplitSeq(firmware, ",") {
			switch m := pciFirmware.FindStringSubmatch(item); {
			case m != nil && versions[m[1]] == "":
				last = m[1]
				versions[last] = m[2]
			case m == nil && last != "":
				versions[last] += "," + item // a comma of the version's own
			default:
				return nil, nil, exit.Usagef("--firmware is <kind>[/<class>].<firmware>=<version>, with commas between, " +
					"and none twice")
			}
		}
	}
	of := map[pci.Address]string{}
	if parts == "" {
		return versions, of, nil
	}
	for item := range strings.SplitSeq(parts, ",") {
		where, component, _ := strings.Cut(item, "=")
		var a pci.Address
		if a.UnmarshalText([]byte(where)) != nil || component == "" || of[a] != "" {
			return nil, nil, exit.Usagef("--parts is <address>=<component>, with commas between, and no address twice")
		}
		of[a] = component
	}
	return versions, of, nil
}

// pciListings reads the files, and says of one it cannot take which it is by its place on the command line.
func pciListings(files []string) ([]*pci.Listing, error) {
	var out []*pci.Listing
	for i, name := range files {
		f, err := os.Open(name)
		if err != nil {
			return nil, exit.Usagef("listing %d cannot be opened", i+1)
		}
		l, err := pci.Read(f)
		f.Close()
		if err != nil {
			kind := exit.Policy
			if errors.Is(err, pci.ErrRead) {
				kind = exit.Usage
			}
			return nil, &exit.Error{Kind: kind, Err: fmt.Errorf("listing %d: %w", i+1, err)}
		}
		out = append(out, l)
	}
	return out, nil
}

// pciSummary is how many functions a layout holds, and of how many each fact is unsaid.
func pciSummary(l *platform.PCILayout) string {
	count := map[string]int{}
	for _, f := range l.Functions {
		for _, fact := range f.Unsaid {
			count[fact]++
		}
	}
	out := fmt.Sprintf("%d functions", len(l.Functions))
	before := "; unsaid: "
	for _, fact := range platform.PCIFacts {
		if count[fact] > 0 {
			out += fmt.Sprintf("%s%s of %d", before, fact, count[fact])
			before = ", "
		}
	}
	return out
}
