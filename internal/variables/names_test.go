// SPDX-License-Identifier: BSD-3-Clause

package variables_test

import (
	"bytes"
	"maps"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/sineferro/roost/internal/variables"
)

// standing is a value and where it stands, an index of an array in brackets.
type standing struct {
	kind  variables.Kind
	value string
	at    []string
}

// named are the names of values, by the value, in an output that has the resources of urls, and those that are only numbered.
func named(t *testing.T, urls []string, refused func(string) bool, list ...standing) (map[string]string, []string) {
	t.Helper()
	paths := make([][]string, len(urls))
	for i, u := range urls {
		paths[i] = strings.Split(u, "/")
	}
	n := variables.NewNamer(paths, refused)
	m := &variables.Map{}
	for i, v := range list {
		m.Variables = append(m.Variables, variables.Variable{Kind: v.kind, Value: v.value})
		for _, at := range v.at {
			var place variables.Place
			for s := range strings.SplitSeq(at, "/") {
				index := strings.Trim(s, "[]")
				place.Path, place.Array = append(place.Path, index), append(place.Array, index != s)
			}
			n.Saw(i, place)
		}
	}
	unplaced := n.Name(m)
	names := map[string]string{}
	for _, v := range m.Variables {
		names[v.Value] = v.Name
	}
	var b bytes.Buffer
	if err := m.Write(&b); err != nil {
		t.Fatal(err)
	}
	if _, err := variables.Read(&b); err != nil {
		t.Errorf("the names %q are not read again: %v", slices.Sorted(maps.Values(names)), err)
	}
	return names, unplaced
}

func nothing(string) bool { return false }

// Each value is named by the member and the part whose rule stands first, and counted from 1 whatever its machine counts from.
func TestNames(t *testing.T) {
	t.Parallel()
	const drive, eth, board = "Systems/S/Storage/1/Drives/3", "Managers/M/EthernetInterfaces/1", "Chassis/Tray"
	places := []struct {
		kind variables.Kind
		at   string // the places of one value, with blanks between
		want string
	}{
		{variables.Serial, board + "/PCIeDevices/GPU2/SerialNumber", "gpu2.serial"},
		{variables.Serial, board + "/Power/PowerSupplies/[0]/SerialNumber", "chassis.power.power-supplies.1.serial"},
		{variables.Serial, board + "/PowerSubsystem/PowerSupplies/Bay1/SerialNumber", "psu1.serial"},
		{variables.Serial, board + "/Power/PowerSupplies/[1]/SerialNumber", "psu2.serial"},
		{variables.MAC, board + "/NetworkAdapters/Slot0/Ports/Port1/Ethernet/AssociatedMACAddresses/[0] " +
			board + "/NetworkAdapters/Slot0/NetworkDeviceFunctions/7/Ethernet/MACAddress", "nic1.port1.mac"},
		{variables.Serial, board + "/NetworkAdapters/Slot1/SerialNumber", "nic2.serial"},
		{variables.UUID, "Managers/M/UUID Systems/S/UUID UUID", "system.uuid"},
		{variables.IP, eth + "/IPv4Addresses/[0]/Address", "bmc.ip"},
		{variables.IP, eth + "/IPv4Addresses/[1]/Address", "bmc.ip2"},
		{variables.IP, eth + "/IPv4Addresses/[0]/Gateway", "bmc.gateway"},
		{variables.MAC, eth + "/PermanentMACAddress", "bmc.permanent-mac"},
		{variables.MAC, eth + "/MACAddress " + eth + "/PermanentMACAddress", "bmc.mac"},
		{variables.MAC, "Managers/M/EthernetInterfaces/2/MACAddress", "bmc-2.mac"},
		{variables.Host, "Managers/M/NetworkProtocol/NTP/NTPServers/[1]", "site.ntp2"},
		{variables.User, "AccountService/Accounts/4/UserName", "account.4.user"},
		{variables.Serial, board + "/PCIeDevices/Riser/SerialNumber", "pcie-riser.serial"},
		{variables.Host, "Managers/M/NetworkProtocol/HTTPS/Certificates/1/Subject/City", "https-cert.city"},
		// What is not the member of the plain name is named by its own, whichever is seen first.
		{variables.Serial, drive + "/Identifiers/[0]/DurableName", "drive3.durable-name"},
		{variables.Serial, drive + "/SerialNumber", "drive3.serial"},
		{variables.Serial, "Systems/S/Links/ServiceTag", "system.links.service-tag"},
		{variables.Serial, "Systems/S/SerialNumber", "system.serial"},
		{variables.Serial, "Systems/S/GraphicsControllers/GPU1/SerialNumber", "system.graphics-controllers.gpu1.serial"},
		{variables.Host, "Managers/M/NetworkProtocol/Contact", "bmc.contact"},
		{variables.Host, eth + "/FQDN", "bmc.fqdn"},
		{variables.Host, eth + "/HostName", "bmc.host"},
		{variables.Host, "capture.json/target", "bmc.target"},
		{variables.Serial, "Managers/M/Oem/Rv/Tag", "bmc.oem.rv.tag"},
		{variables.Serial, "Managers/M/NetworkProtocol/SNMP/EngineId/EnterpriseSpecificMethod",
			"bmc.engine-enterprise-specific-method"},
		{variables.Serial, board + "/Location/Placement/Rack", "chassis.rack"},
		{variables.Host, board + "/Location/PostalAddress/Building", "chassis.building"},
		{variables.Host, board + "/Location/PostalAddress/Room", "chassis.room"},
		{variables.Host, board + "/Location/Placement/Room", "chassis.location.placement.room"},
		{variables.Serial, "Systems/S/Processors/FPGA1/SerialNumber", "processor-fpga1.serial"},
		{variables.Host, "AccountService/LDAP/ServiceAddresses/[0]", "account-service.ldap.service-addresses.1"},
		// The domain of the BMC is the site's, and each other one is of what it stands in.
		{variables.Domain, "Systems/S/EthernetInterfaces/1/FQDN", "system.eth1.host.domain"},
		{variables.Domain, "Systems/S/EthernetInterfaces/2/FQDN " + eth + "/FQDN", "site.domain"},
		{variables.Host, "Managers/M/NetworkProtocol/HTTPS/Certificates/1/Subject/AlternativeNames/[1]",
			"https-cert.subject.alternative-names.2"},
		{variables.Serial, "Oem/Thing/9", "serial1"},
	}
	list := make([]standing, len(places))
	for i, p := range places {
		list[i] = standing{p.kind, p.want, strings.Fields(p.at)}
	}
	urls := []string{board + "/NetworkAdapters/Slot0", board + "/NetworkAdapters/Slot1", "Systems/S", drive,
		"Managers/M", eth, "Managers/M/EthernetInterfaces/2", "AccountService"}
	// An original may be a word that stands in the name of a member, which says nothing of it.
	names, unplaced := named(t, urls, func(s string) bool { return s == "AlternativeNames" }, list...)
	for want, name := range names {
		if name != want {
			t.Errorf("a value that is %s was named %s", want, name)
		}
	}
	if len(names) != len(places) || !slices.Equal(unplaced, []string{"serial1"}) {
		t.Errorf("%d of %d variables with %q unplaced", len(names), len(places), unplaced)
	}
}

// The name of a city takes several words, and a variable that stands nowhere has no name.
func TestNameChangesTheMap(t *testing.T) {
	t.Parallel()
	n := variables.NewNamer(nil, nothing)
	n.Saw(0, variables.Place{Path: strings.Split("Managers/M/NetworkProtocol/HTTPS/Certificates/1/Subject/City", "/")})
	m := &variables.Map{Variables: []variables.Variable{{Kind: variables.Host, Value: "host-0a0b0c0d"},
		{Kind: variables.Serial, Value: "stands nowhere"}}}
	n.Name(m)
	if len(m.Variables) != 1 {
		t.Fatalf("%d variables", len(m.Variables))
	}
	if err := m.Variables[0].Takes("Port Example"); err != nil {
		t.Errorf("a city of two words: %v", err)
	}
	for _, value := range []string{"Port, Example", " Port", "Port "} { // which a certificate's subject writes with a backslash
		if m.Variables[0].Takes(value) == nil {
			t.Errorf("a city takes %q", value)
		}
	}
}

// Whatever a resource is called, its name is one that a map is read with, and no two are the same.
func TestNamesOfOddResources(t *testing.T) {
	t.Parallel()
	ids := []string{"service", "ops", "7", "0042", "a b", "a%20b", "first.last", "first-last", "-dash-", ".dot.", "$&!", "''",
		"%C3%A9t%C3%A9", "\u00e9\u00e8", "Ops", "UPPER", "user@rv.example", "_", "", "a..b", strings.Repeat("long", 100),
		strings.Repeat("long", 100) + "er", "Members", "@odata.id"}
	for _, in := range []string{"AccountService/Accounts/", "Chassis/", "Systems/S/Storage/1/Drives/", "Systems/S/Memory/",
		"Managers/M/EthernetInterfaces/", "Sessions/"} {
		var urls []string
		var list []standing
		for i, id := range ids {
			urls = append(urls, in+id)
			n := strconv.Itoa(1000 + i)
			list = append(list, standing{variables.Serial, "RVPLANTED" + n, []string{in + id + "/SerialNumber"}},
				standing{variables.User, "rvperson" + n, []string{in + id + "/Oem/Rv Thing/" + id}})
		}
		if names, _ := named(t, urls, nothing, list...); len(names) != len(list) {
			t.Errorf("%s: %d names of %d", in, len(names), len(list))
		}
	}
	names, _ := named(t, []string{"AccountService/Accounts/service"}, nothing,
		standing{variables.User, "rvplanted", []string{"AccountService/Accounts/service/UserName"}})
	if names["rvplanted"] != "account.service.user" {
		t.Errorf("the user of the account service is %s", names["rvplanted"])
	}
}

// A resource whose Id is a value that was replaced is counted in the order of the capture, whatever stands there now, beside
// those that have a number.
func TestNamesDoNotTellWhatWasDrawn(t *testing.T) {
	t.Parallel()
	for _, drawn := range [][2]string{{"RVDRAWN8490", "RVDRAWN0017"}, {"RVDRAWN0002", "RVDRAWN9999"}} {
		const in = "Systems/S/Storage/1/Drives/"
		var urls []string
		var list []standing
		for _, id := range []string{drawn[0], "0", "1", drawn[1], "Planted"} {
			urls = append(urls, in+id)
			list = append(list, standing{variables.Serial, "SERIALOF" + id, []string{in + id + "/SerialNumber"}})
		}
		list = append(list, standing{variables.Serial, drawn[0], []string{in + drawn[0] + "/Id"}},
			standing{variables.Serial, drawn[1], []string{in + drawn[1] + "/Id"}})
		names, _ := named(t, urls, func(s string) bool { return s == "Planted" }, list...)
		for value, want := range map[string]string{"SERIALOF0": "drive1.serial", "SERIALOF1": "drive2.serial",
			"SERIALOF" + drawn[0]: "drive3.serial", "SERIALOF" + drawn[1]: "drive4.serial", "SERIALOFPlanted": "drive5.serial",
			drawn[0]: "drive3.id"} {
			if names[value] != want {
				t.Errorf("%s is %s, want %s", value, names[value], want)
			}
		}
	}
}

// What a capture holds beside a value does not change its name, and two parts of one kind are told apart by what they are.
func TestNamesStay(t *testing.T) {
	t.Parallel()
	urls := []string{"Systems/S", "Systems/S/Processors/CPU1", "Systems/S/Storage/1/Drives/1", "Chassis/Tray", "Managers/M"}
	var few, all []standing
	for _, u := range urls {
		few = append(few, standing{variables.Serial, "RV-" + u, []string{u + "/SerialNumber"}})
	}
	more := []string{"Systems/Other", "Systems/Other/Processors/CPU1", "Systems/S/Storage/2/Drives/1", "Chassis/Riser",
		"Managers/N"}
	all = append(all, few...)
	for _, u := range more {
		all = append(all, standing{variables.Serial, "RV-" + u, []string{u + "/SerialNumber"}},
			standing{variables.Serial, "TAG-" + u, []string{u + "/ServiceTag"}})
	}
	slices.Reverse(all)
	was, _ := named(t, urls, nothing, few...)
	now, _ := named(t, slices.Concat(urls, more), nothing, all...)
	for value, name := range was {
		if now[value] != name {
			t.Errorf("%s was %s and is %s", value, name, now[value])
		}
	}
	for i, want := range []string{"system-other", "system-other.cpu1", "storage2.drive1", "chassis-riser", "bmc-n"} {
		if s, tag := now["RV-"+more[i]], now["TAG-"+more[i]]; s != want+".serial" || tag != want+".service-tag" {
			t.Errorf("%s has %s and %s, want those of %s", more[i], s, tag, want)
		}
	}
}
