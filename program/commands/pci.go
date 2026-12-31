// SPDX-License-Identifier: BSD-3-Clause

package commands

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"strings"

	"github.com/sineferro/libhootl/pcie/pci"
	"github.com/sineferro/roost/format/roostdir"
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
A layout that roost check would refuse is not written, and one that is there is replaced only with --replace.

With --against nothing is written: the listings are compared with the layout of that name. They are of the computer itself at
another time, where everything counts, or with --guest of a guest that is shown the layout. What counts is where a function is,
not its address, as buses are numbered anew when another card is in, or in a guest. Root buses are matched first: each with
the one of its own number where the two agree in some function, and the others in their order, or all in their order where
more functions agree so. Of roots in their order as many functions as can be agree, and the first of several that are alike
are taken. On a root that matches none, every function of the layout is missing and every one listed is extra. Below two that
match, a function is the one that the same device and function numbers lead to, and, for virtual functions past the bus of
their card, that is as many buses past it. The listings have to say where each bridge is, but for one with the address and the
id of a bridge in the layout.

The file is named, then how many functions the layout has and how many of them were found, and "same" or the number of
differences in each class. Then each difference has a line, at most 20 of a class:

  missing    a function of the layout that is not there
  extra      one that is there and not in the layout
  moved      one that is missing at its place where one of its id is extra at another; not a bridge
  root       a root bus that has another number
  id, class, subsystem, revision, link, maxLink
             a number of a function that is found, moved or not

The last two have the layout's first, then what is there.

With --guest two things are told and are no difference. The guest's own devices have a line each that starts with "own", at most
20: what is on bus 0000:00 or below it and is not in the layout, or is there in place of a function of the layout, which is
missing then; and an empty port on another root bus that stands for a function 0. And one line counts, by their class, what
a guest shows otherwise whatever the layout has: the numbers of its root buses; the id, the subsystem, the revision and the
link of its bridges, which are its hypervisor's, though not their maxLink; and the link of a function that is down on either
side, as a guest has none that is, and shows none on bus 0000:00.
What a guest cannot be shown is missing, as what is lost is.

The last line counts what was not compared: a fact that one side alone says, and the place where a side does not say it, for
which a function is found by its address or its id. The NUMA node is never compared.`

// pciShown is the most lines of one kind of difference.
const pciShown = 20

// pciDiffers is the exit of a comparison that found a difference.
const pciDiffers exit.Kind = 10

var pciExits = []exit.Row{
	{Kind: exit.OK, Words: "done"},
	{Kind: exit.Usage, Words: "usage error: a bad flag or argument, or a directory or listing that is not there or\n" +
		"cannot be used"},
	{Kind: exit.Policy, Words: "a listing, the layout or the roost is refused, or the layout is there already"},
	{Kind: exit.Internal, Words: "internal error"},
	{Kind: pciDiffers, Words: "with --against, the listings differ from the layout"},
}

var pciFlags = []config.Flag{
	RoostFlag,
	{Name: "platform", Help: "the platform tree to write into, or that has the layout; required"},
	{Name: "computer", Help: "the computer of its hardware that was listed; required"},
	{Name: "name", Help: "the name of the layout, as that of the firmware level; required, but with --against"},
	{Name: "from", Help: "where the listings were taken, in words that the file keeps; required, but with --against"},
	{Name: "firmware", Help: "the firmware the listings were taken at, as <kind>[/<class>].<firmware>=<version>, with " +
		"commas between"},
	{Name: "parts", Help: "the components that functions are of, as <address>=<component>, with commas between"},
	{Name: "replace", Kind: config.Bool, Help: "write in place of a layout of that name"},
	{Name: "against", Help: "the name of a layout to compare the listings with, in place of writing one; with no flag but " +
		"--roost, --platform, --computer and --guest"},
	{Name: "guest", Kind: config.Bool, Help: "the listings to compare are of a guest that is shown the layout"},
}

// PCI is the command that writes a platform's PCI layout, or compares listings with one.
func PCI() cli.Tool {
	return cli.Tool{Use: "pci LISTING...", Short: "Write a platform's PCI layout from listings, or compare them with it",
		Long:  pciLong,
		Exits: pciExits, Flags: pciFlags, Args: cli.AnyArgs,
		Run: func(_ context.Context, env config.Env, set map[string]string, args []string) error {
			eff, err := RoostSettings(env, pciFlags, set, nil)
			if err != nil {
				return err
			}
			if _, ok := set["against"]; ok {
				return pciAgainst(env, eff, set, args)
			}
			if _, ok := set["guest"]; ok {
				return exit.Usagef("--guest is for --against alone")
			}
			for _, name := range []string{"platform", "computer", "name", "from"} {
				if eff[name].Val == "" {
					return exit.Usagef("--platform, --computer, --name and --from are required")
				}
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

// pciAgainst compares the listings in args with a layout of the roost.
func pciAgainst(env config.Env, eff config.Effective, set map[string]string, args []string) error {
	for _, name := range []string{"name", "from", "firmware", "parts", "replace"} {
		if _, ok := set[name]; ok {
			return exit.Usagef("--%s is not for --against, which writes nothing", name)
		}
	}
	if eff["platform"].Val == "" || eff["computer"].Val == "" || eff["against"].Val == "" {
		return exit.Usagef("--against names a layout, and --platform and --computer are required")
	}
	listings, err := pciListings(args)
	if err != nil {
		return err
	}
	there, err := pci.Join(listings...)
	if err != nil {
		return &exit.Error{Kind: exit.Policy, Err: err}
	}
	r, err := roostdir.Open(eff["roost"].Val)
	if err != nil {
		return RoostExit(err)
	}
	defer r.Close()
	l, file, err := r.PCILayout(eff["platform"].Val, eff["computer"].Val, eff["against"].Val)
	if err != nil {
		return RoostExit(err)
	}
	layout := make([]pci.Function, len(l.Functions))
	for i := range l.Functions {
		layout[i] = l.Functions[i].Function
	}
	compare := pci.Compare
	if eff["guest"].Val == "true" {
		compare = pci.CompareGuest
	}
	c, err := compare(layout, there)
	if err != nil {
		return &exit.Error{Kind: exit.Policy, Err: err}
	}
	out := cli.NewOutput(env.Stdout)
	fmt.Fprintln(out, file)
	pciReport(out, len(layout), c)
	if len(c.Differences) > 0 {
		return out.Or(&exit.Error{Kind: pciDiffers, Err: errors.New("the listings differ from the layout")})
	}
	return out.Or(nil)
}

// pciReport writes a comparison with a layout of so many functions.
func pciReport(w io.Writer, functions int, c *pci.Comparison) {
	count := map[string]int{}
	for _, d := range c.Differences {
		count[d.Kind]++
	}
	verdict := "same"
	if len(c.Differences) > 0 {
		verdict = pciCounts(count, " ")
	}
	fmt.Fprintf(w, "%d functions, %d found: %s\n", functions, c.Found, verdict)
	shown := map[string]int{}
	for _, d := range c.Differences {
		if shown[d.Kind]++; shown[d.Kind] <= pciShown {
			fmt.Fprintln(w, d)
		} else if shown[d.Kind] == count[d.Kind] {
			fmt.Fprintf(w, "%s: %d more\n", d.Kind, count[d.Kind]-pciShown)
		}
	}
	for i, a := range c.Own {
		if i == pciShown {
			fmt.Fprintf(w, "own: %d more\n", len(c.Own)-pciShown)
			break
		}
		fmt.Fprintf(w, "own %s\n", a)
	}
	if len(c.Guest) > 0 {
		fmt.Fprintf(w, "otherwise in any guest: %s\n", pciCounts(c.Guest, " "))
	}
	var not []string
	if c.Unplaced > 0 {
		not = append(not, fmt.Sprintf("place of %d", c.Unplaced))
	}
	if len(c.Unsaid) > 0 {
		not = append(not, pciCounts(c.Unsaid, " of "))
	}
	if len(not) > 0 {
		fmt.Fprintf(w, "not compared: %s\n", strings.Join(not, ", "))
	}
}

// pciCounts is each kind that there is any of and its count, with between between the two.
func pciCounts(count map[string]int, between string) string {
	var out []string
	for _, kind := range pci.DiffKinds {
		if count[kind] > 0 {
			out = append(out, fmt.Sprintf("%s%s%d", kind, between, count[kind]))
		}
	}
	return strings.Join(out, ", ")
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
	if len(files) == 0 || len(files) > platform.MaxPCIListings {
		return nil, exit.Usagef("a listing is required, and at most %d are taken", platform.MaxPCIListings)
	}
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
