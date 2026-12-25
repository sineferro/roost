// SPDX-License-Identifier: BSD-3-Clause

package inband

import (
	"regexp"
	"strings"

	"github.com/sineferro/roost/identity"
)

// sysWords are the words that the kernel's names below /sys/devices are made of, joined by the bytes of wordBreaks and
// each with a number after it or not. It is what tells of the machine's PCI layout, its nodes and its parts, and the names
// of common files; it need not be complete, for a name that is not known is only lost.
var sysWords = wordSet(`ablkcipher abort aborted above abs accessory acpi act active actor ad add addr
	address addresses adjustment adl adr aer affected affinity aggregator ahci ahead alarm alarms alias align alignment
	alive all allow allowed alt amp append ari asic aspm assign associativity async ata atomic attach attention attr
	attributes attrs authorized auto autonomous autoprobe autosuspend aux avail available average avg avoid
	bAlternateSetting bConfigurationValue bDeviceClass bDeviceProtocol bDeviceSubClass bEndpointAddress bInterfaceClass
	bInterfaceNumber bInterfaceProtocol bInterfaceSubClass bInterval bLength bMaxPacketSize bMaxPower bNumConfigurations
	bNumEndpoints bNumInterfaces bad bank banks base based batch bay bcdDevice bdi below bin bind bitmap bits blk block
	blocked bmAttributes board bonding boost boot boundary bridge brif brightness broadcast broken brport bsg btt burst
	bus busnum bustype busy byte bytes cache caches can cap cap2 capabilities capability capable capacity caps capslock
	card carrier cdc cdev cdl ce cfg ch change changes channel channels charge check chip chunk cid class clear clk clkin
	clock clockevent clocksource close closing cluster cm cmci cmd cnt cntlid cntrltype codec coherency coherent
	collisions command communication companion compose compressed config configs configuration connect connected
	connections connector consistent console consumer consumers container control controller cooling core coredump
	correctable cost count counters country counts cppc cpu cpuaffinity cpufreq cpuidle cpuinfo cpulist cpulistaffinity
	cpumap cpumask cpus crash crc crit csi csrow ctl ctrl ctrs cur curr current custom cutoff d3cold data date dax dbc ddc
	deadline debug decode default defer delay delete delivery depth desc description descriptor descriptors desired detach
	dev device devices devnum devpath devtype dh dhchap diag die dimm direct direction disable disabled discard disk
	diskseq display divisor dm dma dmi dock domain dont dormant down dp dpms driver drivers drm dropped dual duplex
	duration early ec ecc edac edid eeprom efi eh eject em emulated enable enabled end energy eno enp ens enx ep eps ering
	err error errors ether eui ev event events evt execution exit expander expensive expire ext extended extensions extra
	fail failure family fan fast fatal fault fb fbcon features feedback fetch ff fifo file fine firmware fixed flags
	floating flow flush for force format formats frame free freq fua full fw fwd fwnode generate generation generic gid
	gids governor governors gpio gpiochip gpu granularity graphics gro group groups gscr guaranteed guard guid hard has
	hba hctx hda hdaudio head heads heartbeat hid hidden hiddev hidraw higher highest hint hold holders horizontal host
	hotplug hpet hub hugepages hw hwaddr hwmon hybrid hyst i2c i8042 iad ib id idProduct idVendor idle ieee ifalias
	ifindex iflink ignore in index infiniband inflight info inhibited init inject input inquiry insn instance integral
	integrity interface interrupt interval intr io iodone ioerr iomem iommu iommus iorequest ios iosched iosf iostats
	iotmo irq irqs is isa isolated issm kana kato kb keep key kids kobj kvm l0s l1 l2 label lane lanes last lat latency
	layer layout lba leaf led leds legacy len length level lid limit limits line link links list llc lmc lnksta load local
	location log logical loop loss lower lowest lpi lpm ltm lun macaddress machinecheck major manage management
	manufacturer map mapping mask master max maxchild maximum maxrate mbi mc mce mci md mdev mdio media medium mei mem
	meminfo memmap memory merge merges message messages method mic mice microcode mii min minimum minor misc missed mmc
	modalias mode model modes module monarch mount mouse mq ms msc msecs msi msix msr mtd mtu multicast multipath mux naa
	name napi nbd nd ndbus ndevs net netdev network new nice nmi no node nodes nohandler nohz noinfo nomerges nominal
	nonfatal nonlinear notes notify now nqn nr ns nsid null num numa numastat number numlock numvfs nuse nvm nvme nvmem
	nvram object of off offline offload offset on online only open oper operation operational operstate opt optimal
	optional options order orig out over override package packets page pages panel parent parity partition partner
	partscan passthrough passthru path pci pcie pciehp pcipm pcm pcspkr peak peer per perf performance period perm permit
	persist persistent phy phys physfn physical pid pin pins pio pkeys pkg platform pm pmem pmp pnp point policies policy
	poll pools port ports position possible power powercap ppl pps prefcore preference preferences preferred present
	prevent print priority probe proc processor product profile properties prot protection proto protocol provisioning
	psaux pstate ptp ptype pu pwm pxp qos queue queues quirk quirks ram random range rank ranking ranks rapl rate
	ratelimit ratio raw reached read readahead reads ready real reasons reconnect recovery recv ref reference reg region
	regs regulator rejected rel related relax release reload removable remove report requested requests required rescan
	reserved reset resetafter residency resolution resource resources restart resume resync retrain retries rev revision
	rfkill ro role roles rom root rootport rotate rotational router rport rps rq rtc runtime rx rxqs same sas scale
	scaling scan sched scheduler scmd scope scroll scrolllock scsi sd sdma secondary sector sectors security segment
	segments seq serial serio service sets setspeed sg shared shift show shpchp shutdown siblings size slab slave slaves
	slope slot slots sm smt snd soc soft softraw softrepeat software sound source spd spdn speaker speed spi sqsize sr
	sriov stable stall start starved stat state states station statistics status stop store stream streams strict stride
	sub subordinate subsys subsysnqn subsystem supplier suppliers supply support supported supports surplus suspend
	suspended sustainable svid sw swap switch sync sys system tablesize tag tags target tcp temp testing thermal thin
	thread threaded threads threshold throttle time timeout timer tmo to topology tos total totalvfs tpm tpmrm trace
	traffic transfers transition transport trigger trim trip tsm ttm tty tx type types uartclk uc udp ue uevent uid uj
	umad unacknowledged unbind unchunked unconstrained uncore undefined uniq unique unit unload unmap unused up update
	urbnum us usage usb usbmisc usbmon use usec user uuid uverbs valid vc vcs vcsa vcsu vector vendor verify version
	vertical vf vfio vga video virt virtfn virtio virtual vital vm voltage vpd vtcon vtconsole vulnerabilities
	wMaxPacketSize wait waiting wakeup watchdog ways wbt wc weight width window wireless workqueue wq wraparound write
	writeback writes wwid wwn wwnn wwpn xfer xmit xps zeroes zeroing zone zoned zones zram`)

const wordBreaks = "_-.:,+"

// wordNumber is the most digits after a word that number it, as a processor's.
const wordNumber = 4

// The forms of names that are no words: those of PCI, of ACPI, and of the numbered devices of other buses.
var (
	sysPCI = regexp.MustCompile(`^(?:pci[0-9a-f]{4,8}:[0-9a-f]{2}|` +
		`[0-9a-f]{4,8}:[0-9a-f]{2}:[01][0-9a-f]\.[0-7](?::pcie[0-9]{3})?|` +
		`[0-9a-f]{4}:[0-9a-f]{2}|resource[0-9](?:_wc)?|virtfn[0-9]{1,3}|(?:supplier|consumer):pci:` +
		`[0-9a-f]{4,8}:[0-9a-f]{2}:[01][0-9a-f]\.[0-7])$`)
	sysOther = regexp.MustCompile(`^(?:[A-Z]{3,4}[0-9A-F]{4}:[0-9a-f]{2}|LNX[A-Z]{3,5}:[0-9a-f]{2}|device:[0-9a-f]{2,3}|` +
		`[0-9]{1,3}-[0-9](?:\.[0-9])*(?::[0-9]\.[0-9])?|` +
		`[0-9]{1,2}-00[0-9a-f]{2}|[0-9]{1,3}(?::[0-9]{1,4}){1,3}|[0-9]{1,5}|[0-9A-F]{4}:[0-9A-F]{4}:[0-9A-F]{4}\.[0-9A-F]{4}|` +
		`[0-9]{2}:[0-9]{2}|ep_[0-9a-f]{2}|tty[A-Z]{0,3}[0-9]{0,3}|breakpoint|tracepoint|kprobe|uprobe|clockevents|lo)$`)
)

// netName is the name of an interface that the system gives.
var netName = regexp.MustCompile(`^(?:lo|eth[0-9]{1,3}|ib[0-9]{1,3}|usb[0-9]|docker0|virbr[0-9]|bond[0-9](?:\.[0-9]{1,4})?|` +
	`bonding_masters|` +
	`(?:en|ib|wl)(?:P[0-9]{1,5})?(?:p[0-9]{1,3})?(?:o[0-9]{1,5}|` +
	`s[0-9]{1,5})(?:f[0-9]{1,3})?(?:n?[pd][0-9a-z]{1,3})?(?:v[0-9]{1,3})?(?:np[0-9])?(?:\.[0-9]{1,4})?|` +
	`enx[0-9a-fA-F]{12})$`)

// sysNamed are the directories whose entries a site may name, each with the form of the names that the system gives. A name
// in another form is a field.
var sysNamed = map[string]*regexp.Regexp{
	"net": netName, "brif": netName, // a bridge's ports
	"infiniband": regexp.MustCompile(`^(?:(?:mlx[45]_|irdma|bnxt_re|hfi1_|qib|efa_|rxe|siw|hns_|qedr|erdma_|mana_|` +
		`cxgb4_|i40iw|ionic_|mthca|ocrdma|usnic_|vmw_pvrdma)(?:_?bond_?)?[0-9]{1,3}|(?:ib|roce|` +
		`rdma)p[0-9]{1,3}s[0-9]{1,3}(?:f[0-9])?|` +
		`(?:ib|roce|rdma)x[0-9a-f]{12})$`),
	"block": regexp.MustCompile(`^(?:sd[a-z]{1,3}|sr[0-9]|nvme[0-9]{1,3}(?:c[0-9]{1,3})?n[0-9]{1,3}|dm-[0-9]{1,3}|md[0-9]{1,3}|` +
		`loop[0-9]{1,3}|ram[0-9]{1,2}|zram[0-9]|nbd[0-9]{1,2}|vd[a-z]|pmem[0-9])$`),
}

// sysLinks are the beginnings of a link's name that end in the name of an interface.
var sysLinks = []string{"upper_", "lower_", "slave_"}

// sysDisk is a disk or a partition of one, whose name stands below its own too.
var sysDisk = regexp.MustCompile(`^(?:sd[a-z]{1,3}[0-9]{0,3}|nvme[0-9]{1,3}(?:c[0-9]{1,3})?(?:n[0-9]{1,3}(?:p[0-9]{1,3})?)?|` +
	`vd[a-z][0-9]{1,3}|ng[0-9]{1,3}n[0-9]{1,3}|md[0-9]{1,3}p[0-9]{1,3})$`)

const sysRoot = "/sys/devices"

// readSys reads what find prints of /sys/devices, a path to a line.
func readSys(data []byte) ([]part, error) {
	c := &cutter{data: data}
	known := map[string]bool{}
	c.lines(func(line string) {
		rest, ok := strings.CutPrefix(line, sysRoot)
		if !ok || rest != "" && rest[0] != '/' {
			return
		}
		c.to(c.at+len(sysRoot), rule{kind: fixed}, "root")
		above := ""
		for rest != "" {
			name, _, _ := strings.Cut(rest[1:], "/")
			rest = rest[1+len(name):]
			c.keep(c.at + 1)
			c.component(above, name, known)
			if sysNamed[above] != nil {
				name = "" // an entry that has the name of a directory is none
			}
			above = name
		}
	})
	return c.parts, nil
}

// component ends the part of the name of an entry of the directory above. Known remembers the names of words alone.
func (c *cutter) component(above, name string, known map[string]bool) {
	end := c.at + len(name)
	if sysPCI.MatchString(name) {
		c.keep(end)
		return
	}
	named := sysNamed[above]
	for _, l := range sysLinks {
		if strings.HasPrefix(name, l) {
			c.keep(c.at + len(l))
			name, named = name[len(l):], sysNamed["net"]
			break
		}
	}
	switch {
	case named != nil && named.MatchString(name):
		c.to(end, rule{kind: text}, "name")
	case named != nil:
		c.to(end, rule{field, identity.Name}, "name")
	default:
		ok, seen := known[name]
		if !seen {
			ok = sysOther.MatchString(name) || sysDisk.MatchString(name) || kernelName(name)
			known[name] = ok
		}
		if ok {
			c.to(end, rule{kind: text}, "component")
			return
		}
		c.to(end, rule{}, "component")
	}
}

// sysDrawn is what a run wrote, in a listing that is read again.
var sysDrawn = regexp.MustCompile(`<redacted:[0-9]+>|serial-[0-9a-f]{6}-[0-9a-f]{6}|host-[0-9a-f]{8}|\.?dom-[0-9a-f]{8}\.invalid`)

// kernelName says whether a name is of words the kernel uses, but for the identifiers of a shape in it.
func kernelName(name string) bool {
	name = sysDrawn.ReplaceAllString(name, wordBreaks[:1])
	left := []byte(name)
	for _, s := range shapesIn(name) {
		for i := s.at; i < s.end; i++ {
			left[i] = wordBreaks[0]
		}
	}
	for w := range strings.FieldsFuncSeq(string(left), func(r rune) bool { return strings.ContainsRune(wordBreaks, r) }) {
		stem := strings.TrimRight(w, "0123456789")
		if w == "0x" { // stood before a number that has a shape
			continue
		}
		if len(w)-len(stem) > wordNumber || stem != "" && !sysWords[w] && !sysWords[stem] {
			return false
		}
	}
	return true
}
