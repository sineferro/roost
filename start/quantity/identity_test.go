// SPDX-License-Identifier: BSD-3-Clause

package quantity_test

import (
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/sineferro/roost/platform"
	"github.com/sineferro/roost/platform/profile"
	"github.com/sineferro/roost/platform/statekey"
	"github.com/sineferro/roost/start/quantity"
)

// The places of a machine with an accelerator, a network card of one port and a power supply, shown the old way.
const (
	accel    = "/redfish/v1/Systems/1/Processors/Accel1"
	device   = "/redfish/v1/Chassis/1/PCIeDevices/Dev1"
	card     = "/redfish/v1/Chassis/1/NetworkAdapters/Nic1"
	function = card + "/NetworkDeviceFunctions/F1"
	eth      = "/redfish/v1/Systems/1/EthernetInterfaces/"
	supplies = "/redfish/v1/Chassis/1/Power"

	adapter = card + "/Ports/1"

	accelUUID = `"UUID":"2b0c7a51-6d3e-4f82-9a17-c45e08d1f36b"`
	portGUID  = `"PortGUID":"0200:5e03:0000:2001"`
	inUse     = `"MACAddress":"02:00:5e:00:20:01"`
)

func typed(typ, members string) string {
	return `{"@odata.type":"#` + typ + `.v1_0_0.` + typ + `",` + members + `}`
}

func netFunction(ethernet, infiniband string) string {
	return typed("NetworkDeviceFunction", `"Ethernet":{`+ethernet+`},"InfiniBand":{`+infiniband+`}`)
}

// adapterPort is a port of the card, with the lists of addresses and GUIDs that it shows.
func adapterPort(macs, guids string) string {
	return typed("Port", `"Id":"1","Ethernet":{"AssociatedMACAddresses":[`+macs+`]},"InfiniBand":{"AssociatedPortGUIDs":[`+
		guids+`]}`)
}

// identified is the machine's bodies, with those of changed in place of its own, or left out where they are empty.
func identified(changed map[string]string) []quantity.Resource {
	bodies := map[string]string{
		accel: typed("Processor", `"SerialNumber":"SYN-ACC-0001","PartNumber":"ACC-100",`+accelUUID),
		card:  typed("NetworkAdapter", `"SerialNumber":"SYN-NIC-0001","PartNumber":"NIC-100"`),
		function: netFunction(`"MACAddress":"02:00:5E:00:20:01","PermanentMACAddress":"02-00-5e-00-20-01"`,
			portGUID+`,"PermanentPortGUID":"0x02005e0300002001"`),
		eth + "P1": typed("EthernetInterface", `"Id":"P1","MACAddress":"02:00:5e:00:20:01"`),
		supplies: typed("Power", `"PowerSupplies":[{"SerialNumber":"SYN-PSU-0001","PartNumber":"PSU-100"},`+
			`{"SerialNumber":"SYN-PSU-0002","PartNumber":"PSU-100"}]`),
	}
	maps.Copy(bodies, changed)
	maps.DeleteFunc(bodies, func(_, body string) bool { return body == "" })
	return resources(bodies, nil)
}

// The identities proposed of a part are those of resources that a row says are its own, and only where nothing puts them in
// doubt.
func TestIdentities(t *testing.T) {
	const accelSerial, cardSerial = accel + "#/SerialNumber q:accel1.serial", card + "#/SerialNumber q:nic1.serial"
	const ofAccel, mac, guid = accel + "#/PartNumber q:accel1.part-number", "q:nic1.mac.P1", "q:nic1.guid.P1"
	const cardPart = card + "#/PartNumber q:nic1.part-number"
	macs := []string{eth + "P1#/MACAddress " + mac, function + "#/Ethernet/MACAddress " + mac,
		function + "#/Ethernet/PermanentMACAddress " + mac}
	guids := []string{function + "#/InfiniBand/PortGUID " + guid, function + "#/InfiniBand/PermanentPortGUID " + guid}
	whole := slices.Concat([]string{cardPart}, macs, guids)
	other := strings.Replace(card, "Nic1", "Nic2", 1)
	otherFunction, second := other+"/NetworkDeviceFunctions/F1", card+"/NetworkDeviceFunctions/F2"
	// at are the places of a resource, each with the source it is bound to.
	at := func(path string, rows ...string) (out []string) {
		for _, r := range rows {
			out = append(out, path+"#"+r)
		}
		return out
	}
	const macInUse, macPermanent = "/Ethernet/MACAddress ", "/Ethernet/PermanentMACAddress "
	const guidInUse, guidPermanent = "/InfiniBand/PortGUID ", "/InfiniBand/PermanentPortGUID "
	const nodeInUse, nodePermanent = "/InfiniBand/NodeGUID q:nic1.guid", "/InfiniBand/PermanentNodeGUID q:nic1.guid"
	const node, listedGUID = `"NodeGUID":"0200:5e03:0000:2000"`, `"0200:5e03:0000:2001"`
	// interfaced is the card's port shown by an interface of the Id alone.
	interfaced := func(id string) map[string]string {
		return map[string]string{eth + "P1": "", eth + id: typed("EthernetInterface", `"Id":"`+id+`",`+inUse)}
	}
	for name, c := range map[string]struct {
		rows    []string
		changed map[string]string
		want    []string
	}{
		"no part is known": {nil, nil, nil},
		"a part that the hardware lacks": {
			[]string{accel + "#/SerialNumber q:accel9.serial"}, nil, nil},
		"an accelerator": {[]string{accelSerial}, nil, []string{ofAccel, accel + "#/UUID q:accel1.uuid"}},
		"an accelerator known by its UUID": {[]string{accel + "#/UUID q:accel1.uuid"}, nil,
			[]string{ofAccel, accel + "#/SerialNumber q:accel1.serial"}},
		"a presence says nothing of whose resource it is": {[]string{accel + "#/PartNumber c:accel1"}, nil, nil},
		"rows that give a resource to two parts": {[]string{accelSerial,
			accel + "#/PartNumber q:nic1.part-number"}, nil, nil},
		"what a row binds to something else is left to it": {[]string{accelSerial, accel + "#/PartNumber q:other.thing"}, nil,
			[]string{accel + "#/UUID q:accel1.uuid"}},
		"a member of a legacy array": {[]string{supplies + "#/PowerSupplies/1/SerialNumber q:psu2.serial"}, nil,
			[]string{supplies + "#/PowerSupplies/1/PartNumber q:psu2.part-number"}},
		"two parts of one part number": {[]string{supplies + "#/PowerSupplies/0/SerialNumber q:psu1.serial",
			supplies + "#/PowerSupplies/1/SerialNumber q:psu2.serial"}, nil,
			[]string{supplies + "#/PowerSupplies/0/PartNumber q:psu1.part-number",
				supplies + "#/PowerSupplies/1/PartNumber q:psu2.part-number"}},
		"a UUID that a resource of its own shows too": {[]string{accelSerial},
			map[string]string{device: typed("PCIeDevice", `"SerialNumber":"SYN-DEV-0001",`+accelUUID)}, []string{ofAccel}},
		"a UUID that one of no serial number shows too": {[]string{accelSerial},
			map[string]string{device: typed("PCIeDevice", strings.ToUpper(accelUUID[:8])+accelUUID[8:])}, []string{ofAccel}},
		"a UUID that another view of the part shows too": {[]string{accelSerial},
			map[string]string{device: typed("PCIeDevice", `"SerialNumber":"SYN-ACC-0001",`+accelUUID)},
			[]string{ofAccel, accel + "#/UUID q:accel1.uuid"}},
		"a UUID that another part shows too, of one serial number": {
			[]string{accelSerial, device + "#/SerialNumber q:dev1.serial"},
			map[string]string{device: typed("PCIeDevice", `"SerialNumber":"SYN-ACC-0001",`+accelUUID)}, []string{ofAccel}},
		"two resources of one part that differ": {[]string{accelSerial, device + "#/SerialNumber q:accel1.serial"},
			map[string]string{device: typed("PCIeDevice", `"SerialNumber":"SYN-ACC-0001","PartNumber":"DEV-100",`+accelUUID)},
			[]string{accel + "#/UUID q:accel1.uuid", device + "#/UUID q:accel1.uuid"}},
		"a place bound that shows another value": {[]string{accelSerial, device + "#/PartNumber q:accel1.part-number"},
			map[string]string{device: typed("PCIeDevice", `"PartNumber":"DEV-100"`)}, []string{accel + "#/UUID q:accel1.uuid"}},
		"placeholders": {[]string{accelSerial}, map[string]string{accel: typed("Processor",
			`"SerialNumber":"SYN-ACC-0001","PartNumber":"N/A","UUID":"00000000-0000-0000-0000-000000000000"`)}, nil},
		"a port of which a row gives a place to another part": {[]string{card + "#/SerialNumber q:nic1.serial",
			function + "#/Ethernet/PermanentMACAddress q:nic2.mac.P9"}, nil, []string{
			card + "#/PartNumber q:nic1.part-number", eth + "P1#/MACAddress " + mac, function + "#/Ethernet/MACAddress " + mac,
			function + "#/InfiniBand/PortGUID " + guid, function + "#/InfiniBand/PermanentPortGUID " + guid}},
		"numbers with blanks at their ends": {[]string{accelSerial, device + "#/SerialNumber q:accel1.serial"},
			map[string]string{device: typed("PCIeDevice", `"SerialNumber":"SYN-ACC-0001  ","PartNumber":"ACC-100 ",`+accelUUID)},
			[]string{ofAccel, accel + "#/UUID q:accel1.uuid", device + "#/PartNumber q:accel1.part-number",
				device + "#/UUID q:accel1.uuid"}},
		"a UUID and an address after a word": {[]string{accelSerial, eth + "P1#/MACAddress q:nic1.mac.P1",
			card + "#/SerialNumber q:nic1.serial"}, map[string]string{
			accel:      typed("Processor", `"SerialNumber":"SYN-ACC-0001","UUID":"ACC-2b0c7a51-6d3e-4f82-9a17-c45e08d1f36b"`),
			eth + "P1": typed("EthernetInterface", `"Id":"P1","MACAddress":"eth0 02:00:5e:00:20:01"`),
			function:   netFunction(`"MACAddress":"MAC: 02005E002001"`, "")},
			[]string{accel + "#/UUID q:accel1.uuid", card + "#/PartNumber q:nic1.part-number",
				function + "#/Ethernet/MACAddress " + mac}},
		"a part number of zeros in groups": {[]string{accelSerial}, map[string]string{accel: typed("Processor",
			`"SerialNumber":"SYN-ACC-0001","PartNumber":"0000-0000"`)}, nil},
		"placeholders of another kind": {[]string{accelSerial}, map[string]string{accel: typed("Processor",
			`"SerialNumber":"SYN-ACC-0001","PartNumber":"0x00000000","UUID":"FFFFFFFF-FFFF-FFFF-FFFF-FFFFFFFFFFFF"`)}, nil},
		"a UUID of two parts whose serial numbers are placeholders": {[]string{accel + "#/PartNumber q:accel1.part-number"},
			map[string]string{accel: typed("Processor", `"SerialNumber":"0x00000000","PartNumber":"ACC-100",`+accelUUID),
				device: typed("PCIeDevice", `"SerialNumber":"0x00000000",`+accelUUID)}, nil},
		"a UUID that is none": {[]string{accelSerial}, map[string]string{accel: typed("Processor",
			`"SerialNumber":"SYN-ACC-0001","UUID":"accelerator-0001"`)}, nil},
		"a GUID in place of a UUID": {[]string{accelSerial}, map[string]string{accel: typed("Processor",
			`"SerialNumber":"SYN-ACC-0001","UUID":"0200:5e03:0000:2001"`)}, nil},
		"a number in place of a text": {[]string{accelSerial}, map[string]string{accel: typed("Processor",
			`"SerialNumber":"SYN-ACC-0001","PartNumber":12345,`+accelUUID)}, []string{accel + "#/UUID q:accel1.uuid"}},
		"a UUID that two of no serial number show": {[]string{accel + "#/PartNumber q:accel1.part-number"}, map[string]string{
			accel:  typed("Processor", `"PartNumber":"ACC-100",`+accelUUID),
			device: typed("PCIeDevice", accelUUID)}, nil},

		"a card of one port": {[]string{cardSerial}, nil, whole},
		"a port that a row names": {[]string{cardSerial, eth + "P1#/MACAddress q:nic1.mac.left"}, nil,
			[]string{cardPart, function + "#/Ethernet/MACAddress q:nic1.mac.left",
				function + "#/Ethernet/PermanentMACAddress q:nic1.mac.left", function + "#/InfiniBand/PortGUID q:nic1.guid.left",
				function + "#/InfiniBand/PermanentPortGUID q:nic1.guid.left"}},
		"an address of seven pairs": {[]string{cardSerial}, map[string]string{
			eth + "P1": typed("EthernetInterface", `"Id":"P1","MACAddress":"02:00:5e:00:20:01:07"`)},
			[]string{cardPart, function + "#/Ethernet/MACAddress q:nic1.mac.F1",
				function + "#/Ethernet/PermanentMACAddress q:nic1.mac.F1", function + "#/InfiniBand/PortGUID q:nic1.guid.F1",
				function + "#/InfiniBand/PermanentPortGUID q:nic1.guid.F1"}},
		"an address that a row binds where another is shown": {[]string{cardSerial, eth + "P9#/MACAddress q:nic1.mac.P1"},
			map[string]string{eth + "P9": typed("EthernetInterface", `"MACAddress":"02:00:5e:00:20:09"`)}, []string{cardPart}},
		"a GUID that a row binds where another is shown": {[]string{cardSerial, second + "#/InfiniBand/PortGUID " + guid},
			map[string]string{second: netFunction("", `"PortGUID":"02005e0300002009"`)}, []string{cardPart}},
		"an address that a row binds at a place of another kind": {[]string{cardSerial, device + "#/Oem/Address " + mac},
			map[string]string{device: typed("PCIeDevice", `"Oem":{"Address":"02-00-5E-00-20-01"}`)}, whole},
		"an interface named by its address": {[]string{cardSerial}, map[string]string{eth + "P1": "",
			eth + "NIC-02005E002001": typed("EthernetInterface", `"Id":"NIC-02005E002001","MACAddress":"02:00:5e:00:20:01"`),
			function:                 netFunction(`"MACAddress":"02:00:5e:00:20:01"`, "")},
			[]string{cardPart}},
		"an interface named by its address, which a row names": {[]string{cardSerial,
			eth + "02005e002001#/MACAddress q:nic1.mac.left"},
			map[string]string{eth + "P1": "", function: netFunction(`"MACAddress":"02:00:5e:00:20:01"`, ""),
				eth + "02005e002001": typed("EthernetInterface", `"Id":"02005e002001","MACAddress":"02:00:5e:00:20:01"`)},
			[]string{cardPart, function + "#/Ethernet/MACAddress q:nic1.mac.left"}},
		"a row at a member that is none of the numbers": {[]string{accel + "#/SparePartNumber q:accel1.part-number"},
			map[string]string{accel: typed("Processor", `"SparePartNumber":"ACC-100",`+accelUUID)}, nil},
		"a row that names a resource of no part": {[]string{eth + "P1#/UUID q:nic1.uuid", function + "#/UUID q:nic1.uuid"},
			map[string]string{eth + "P1": typed("EthernetInterface", `"Id":"P1","MACAddress":"02:00:5e:00:20:01",`+accelUUID),
				function: typed("NetworkDeviceFunction", accelUUID)}, nil},
		"a port that a row binds to something else": {[]string{cardSerial, eth + "P1#/MACAddress q:other.thing"}, nil,
			[]string{cardPart}},
		"a card that no row names":  {[]string{accelSerial}, nil, []string{ofAccel, accel + "#/UUID q:accel1.uuid"}},
		"an address of no function": {[]string{cardSerial}, map[string]string{function: ""}, []string{cardPart}},
		"a function of no interface": {[]string{cardSerial}, map[string]string{eth + "P1": ""},
			slices.Concat([]string{cardPart}, at(function, macInUse+"q:nic1.mac.F1", macPermanent+"q:nic1.mac.F1",
				guidInUse+"q:nic1.guid.F1", guidPermanent+"q:nic1.guid.F1"))},
		"the controller's own interface": {[]string{cardSerial}, map[string]string{eth + "P1": "",
			"/redfish/v1/Managers/1/EthernetInterfaces/P1": typed("EthernetInterface", `"MACAddress":"02:00:5e:00:20:01"`)},
			[]string{cardPart}},
		"an interface whose Id is not its path's": {[]string{cardSerial},
			map[string]string{eth + "P1": typed("EthernetInterface", `"Id":"P2","MACAddress":"02:00:5e:00:20:01"`)},
			[]string{cardPart}},
		"an interface with no Id": {[]string{cardSerial},
			map[string]string{eth + "P1": typed("EthernetInterface", `"MACAddress":"02:00:5e:00:20:01"`)}, whole},
		"an interface that no key can name": {[]string{cardSerial}, map[string]string{eth + "P1": "",
			eth + "P{1}": typed("EthernetInterface", `"MACAddress":"02:00:5e:00:20:01"`)}, []string{cardPart}},
		"an address in use that is not the permanent one": {[]string{cardSerial},
			map[string]string{function: netFunction(
				`"PermanentMACAddress":"02:00:5e:00:20:09","MACAddress":"02:00:5e:00:20:01"`, "")},
			[]string{cardPart, macs[0], macs[1]}},
		"an interface of a permanent address alone": {[]string{cardSerial},
			map[string]string{function: netFunction(`"PermanentMACAddress":"02:00:5e:00:20:01"`, ""),
				eth + "P1": typed("EthernetInterface", `"PermanentMACAddress":"02:00:5e:00:20:01"`)},
			[]string{cardPart, macs[2], eth + "P1#/PermanentMACAddress " + mac}},
		"two interfaces of one address": {[]string{cardSerial},
			map[string]string{eth + "Bond": typed("EthernetInterface", `"MACAddress":"02:00:5e:00:20:01"`)}, []string{cardPart}},
		"an address of two cards": {[]string{cardSerial, other + "#/SerialNumber q:nic2.serial"}, map[string]string{
			other:         typed("NetworkAdapter", `"SerialNumber":"SYN-NIC-0002"`),
			otherFunction: netFunction(`"MACAddress":"02:00:5e:00:20:01"`, "")}, []string{cardPart}},
		"a GUID of two cards": {[]string{cardSerial}, map[string]string{
			otherFunction: netFunction(`"MACAddress":"02:00:5e:00:20:02"`, `"PortGUID":"02005E0300002001"`)},
			slices.Concat([]string{cardPart}, macs)},
		"a GUID of two ports": {[]string{cardSerial}, map[string]string{
			card + "/NetworkDeviceFunctions/F2": netFunction(`"MACAddress":"02:00:5e:00:20:02"`, portGUID),
			eth + "P2":                          typed("EthernetInterface", `"MACAddress":"02:00:5e:00:20:02"`)},
			slices.Concat([]string{cardPart}, macs, []string{eth + "P2#/MACAddress q:nic1.mac.P2",
				card + "/NetworkDeviceFunctions/F2#/Ethernet/MACAddress q:nic1.mac.P2"})},
		"two GUIDs of one port": {[]string{cardSerial}, map[string]string{
			card + "/NetworkDeviceFunctions/F2": netFunction(`"MACAddress":"02:00:5e:00:20:01"`,
				`"PortGUID":"02005e0300002002"`)},
			slices.Concat([]string{cardPart}, macs,
				[]string{card + "/NetworkDeviceFunctions/F2#/Ethernet/MACAddress " + mac})},
		"a GUID in use that is not the permanent one": {[]string{cardSerial}, map[string]string{
			function: netFunction(`"MACAddress":"02:00:5e:00:20:01"`, portGUID+`,"PermanentPortGUID":"02:00:5e:03:00:00:20:09"`)},
			[]string{cardPart, macs[0], macs[1], guids[0]}},
		"addresses that are none": {[]string{cardSerial}, map[string]string{
			function:   netFunction(`"MACAddress":"00:00:00:00:00:00"`, `"PortGUID":"0000:0000:0000:0000"`),
			eth + "P1": typed("EthernetInterface", `"MACAddress":"00:00:00:00:00:00"`)}, []string{cardPart}},

		"a function of an address alone and no interface": {[]string{cardSerial},
			map[string]string{eth + "P1": "", function: netFunction(inUse, "")}, []string{cardPart}},
		"a port of the adapter that no function shows": {[]string{cardSerial}, map[string]string{function: "", eth + "P1": "",
			adapter: adapterPort(`"02:00:5e:00:20:01"`, listedGUID)}, slices.Concat([]string{cardPart},
			at(adapter, "/Ethernet/AssociatedMACAddresses/0 q:nic1.mac.1", "/InfiniBand/AssociatedPortGUIDs/0 q:nic1.guid.1"))},
		"a port of the adapter that a function shows too": {[]string{cardSerial}, map[string]string{eth + "P1": "",
			function: netFunction("", portGUID), adapter: adapterPort("", listedGUID)}, slices.Concat([]string{cardPart},
			at(function, guidInUse+"q:nic1.guid.F1"), at(adapter, "/InfiniBand/AssociatedPortGUIDs/0 q:nic1.guid.F1"))},
		"a port of the adapter that an interface shows": {[]string{cardSerial}, map[string]string{function: "",
			adapter: adapterPort(`"02:00:5e:00:20:01"`, listedGUID)}, slices.Concat([]string{cardPart, macs[0]},
			at(adapter, "/Ethernet/AssociatedMACAddresses/0 "+mac, "/InfiniBand/AssociatedPortGUIDs/0 "+guid))},
		"a port of the adapter that lists several": {[]string{cardSerial}, map[string]string{function: "", eth + "P1": "",
			adapter: adapterPort(`"02:00:5e:00:20:01"`, listedGUID+`,"0200:5e03:0000:2002"`)}, []string{cardPart}},
		"a port of the adapter that a function may show": {[]string{cardSerial}, map[string]string{eth + "P1": "",
			function: netFunction(inUse, ""), adapter: adapterPort("", listedGUID)}, []string{cardPart}},
		"two functions of one GUID": {[]string{cardSerial}, map[string]string{eth + "P1": "",
			second: netFunction("", portGUID)}, []string{cardPart}},
		"two functions of one address": {[]string{cardSerial}, map[string]string{eth + "P1": "",
			function: netFunction(inUse, portGUID), second: netFunction(inUse, `"PortGUID":"0200-5e03-0000-2002"`)},
			[]string{cardPart, function + "#" + guidInUse + "q:nic1.guid.F1", second + "#" + guidInUse + "q:nic1.guid.F2"}},
		"an address in use of no interface that is not the permanent one": {[]string{cardSerial},
			map[string]string{eth + "P1": "", function: netFunction(`"PermanentMACAddress":"02:00:5e:00:20:09",`+inUse,
				`"PermanentPortGUID":"0200:5e03:0000:2009",`+portGUID)}, slices.Concat([]string{cardPart},
				at(function, macInUse+"q:nic1.mac.F1", guidInUse+"q:nic1.guid.F1"))},
		"a GUID of two cards, of no interface": {[]string{cardSerial}, map[string]string{eth + "P1": "",
			function: netFunction("", portGUID), otherFunction: netFunction("", portGUID)}, []string{cardPart}},
		"an address of two cards, of no interface": {[]string{cardSerial}, map[string]string{eth + "P1": "",
			function: netFunction(inUse, portGUID), otherFunction: netFunction(inUse, "")},
			[]string{cardPart, function + "#" + guidInUse + "q:nic1.guid.F1"}},
		"a function whose Id is another port's by its interface": {[]string{cardSerial}, map[string]string{eth + "P1": "",
			function: netFunction("", portGUID), second: netFunction(`"MACAddress":"02:00:5e:00:20:02"`, ""),
			eth + "F1": typed("EthernetInterface", `"MACAddress":"02:00:5e:00:20:02"`)}, []string{cardPart,
			eth + "F1#/MACAddress q:nic1.mac.F1", second + "#" + macInUse + "q:nic1.mac.F1"}},
		"two resources of one card that show one port": {[]string{cardSerial, other + "#/SerialNumber q:nic1.serial"},
			map[string]string{eth + "P1": "", function: netFunction("", portGUID), otherFunction: netFunction("", portGUID),
				other: typed("NetworkAdapter", `"SerialNumber":"SYN-NIC-0001"`)}, []string{cardPart,
				function + "#" + guidInUse + "q:nic1.guid.F1", otherFunction + "#" + guidInUse + "q:nic1.guid.F1"}},
		"two resources of one card that show two ports of one Id": {
			[]string{cardSerial, other + "#/SerialNumber q:nic1.serial"}, map[string]string{eth + "P1": "",
				function: netFunction("", portGUID), otherFunction: netFunction("", `"PortGUID":"02005e0300002002"`),
				other: typed("NetworkAdapter", `"SerialNumber":"SYN-NIC-0001"`)}, []string{cardPart}},
		"two interfaces of one function": {[]string{cardSerial}, map[string]string{
			function:   netFunction(`"MACAddress":"02:00:5e:00:20:02","PermanentMACAddress":"02:00:5e:00:20:01"`, ""),
			eth + "P2": typed("EthernetInterface", `"MACAddress":"02:00:5e:00:20:02"`)}, []string{cardPart}},
		"a port of no interface that a row names": {[]string{cardSerial, function + "#" + macInUse + "q:nic1.mac.left"},
			map[string]string{eth + "P1": "", function: netFunction(inUse, portGUID)},
			[]string{cardPart, function + "#" + guidInUse + "q:nic1.guid.left"}},
		"a port that a row names at the function": {[]string{cardSerial, function + "#" + guidInUse + "q:nic1.guid.left"},
			map[string]string{function: netFunction(inUse, portGUID)},
			[]string{cardPart, eth + "P1#/MACAddress q:nic1.mac.left", function + "#" + macInUse + "q:nic1.mac.left"}},
		"a port that rows name twice": {[]string{cardSerial, eth + "P1#/MACAddress q:nic1.mac.left",
			function + "#" + guidInUse + "q:nic1.guid.right"}, nil, []string{cardPart}},
		"a GUID that a row binds to something else": {[]string{cardSerial, function + "#" + guidInUse + "q:other.thing"},
			map[string]string{eth + "P1": ""}, []string{cardPart}},

		"the GUID of a card": {[]string{cardSerial}, map[string]string{eth + "P1": "", second: netFunction("", node),
			function: netFunction("", node+`,"PermanentNodeGUID":"0x02005e0300002000","SystemGUID":"0200:5e03:0000:2000"`)},
			slices.Concat([]string{cardPart, second + "#" + nodeInUse}, at(function, nodeInUse, nodePermanent))},
		"the GUID of a card that is its port's": {[]string{cardSerial}, map[string]string{eth + "P1": "",
			function: netFunction("", portGUID+`,"NodeGUID":"0200:5e03:0000:2001"`)}, slices.Concat([]string{cardPart},
			at(function, nodeInUse, guidInUse+"q:nic1.guid.F1"))},
		"functions of two node GUIDs": {[]string{cardSerial}, map[string]string{eth + "P1": "", function: netFunction("", node),
			second: netFunction("", `"NodeGUID":"0200:5e03:0000:2002"`)}, []string{cardPart}},
		"a node GUID in use that is not the permanent one": {[]string{cardSerial}, map[string]string{eth + "P1": "",
			function: netFunction("", node+`,"PermanentNodeGUID":"0200:5e03:0000:2009"`)},
			[]string{cardPart, function + "#" + nodeInUse}},
		"a node GUID of two cards": {[]string{cardSerial}, map[string]string{eth + "P1": "", function: netFunction("", node),
			otherFunction: netFunction("", node)}, []string{cardPart}},
		"a system GUID alone": {[]string{cardSerial}, map[string]string{eth + "P1": "",
			function: netFunction("", `"SystemGUID":"0200:5e03:0000:2000","PermanentSystemGUID":"0200:5e03:0000:2000"`)},
			[]string{cardPart}},
		"a node GUID of an accelerator, which has no place for one": {[]string{accelSerial}, map[string]string{
			accel: typed("Processor", `"SerialNumber":"SYN-ACC-0001","InfiniBand":{`+node+`},`+node)}, nil},

		"an interface named by its address in dashes": {[]string{cardSerial}, interfaced("02-00-5e-00-20-01"),
			[]string{cardPart}},
		"an interface named by its address after a word": {[]string{cardSerial}, interfaced("eth_02_00_5E_00_20_01"),
			[]string{cardPart}},
		"an interface named by the card's serial number": {[]string{cardSerial}, interfaced("syn_nic_0001-1"),
			[]string{cardPart}},
		"an interface named by the digits of a serial one": {[]string{cardSerial}, interfaced("C0001"),
			slices.Concat([]string{cardPart, eth + "C0001#/MACAddress q:nic1.mac.C0001"},
				at(function, macInUse+"q:nic1.mac.C0001", macPermanent+"q:nic1.mac.C0001",
					guidInUse+"q:nic1.guid.C0001", guidPermanent+"q:nic1.guid.C0001"))},
		"an interface named by the permanent address": {[]string{cardSerial}, map[string]string{eth + "P1": "",
			function:                netFunction(inUse+`,"PermanentMACAddress":"02:00:5e:00:20:09"`, ""),
			eth + "NIC02005E002009": typed("EthernetInterface", inUse)}, []string{cardPart}},
		"an interface named by the GUID of the system": {[]string{cardSerial}, map[string]string{eth + "P1": "",
			function:                    netFunction(inUse, `"SystemGUID":"0200:5e03:0000:2000"`),
			eth + "ib-02005e0300002000": typed("EthernetInterface", inUse)}, []string{cardPart}},
		"a function named by its GUID": {[]string{cardSerial}, map[string]string{eth + "P1": "", function: "",
			card + "/NetworkDeviceFunctions/0200-5e03-0000-2001": netFunction("", portGUID)}, []string{cardPart}},
		"a port of the adapter named by an address that it lists": {[]string{cardSerial}, map[string]string{eth + "P1": "",
			function: "", card + "/Ports/02005e002002": typed("Port",
				`"Ethernet":{"AssociatedMACAddresses":["02:00:5e:00:20:01",`+
					`"02:00:5e:00:20:02"]},"InfiniBand":{"AssociatedPortGUIDs":[`+listedGUID+`]}`)}, []string{cardPart}},
		"a function whose Id is not its path's": {[]string{cardSerial}, map[string]string{eth + "P1": "",
			function: typed("NetworkDeviceFunction", `"Id":"F2","InfiniBand":{`+portGUID+`}`)}, []string{cardPart}},
		"GUIDs made from a group's address": {[]string{cardSerial}, map[string]string{
			function: netFunction(inUse, `"PortGUID":"0300:5eff:fe00:2001","NodeGUID":"0300:5e03:0000:2000"`)},
			slices.Concat([]string{cardPart}, macs[:2])},
		"a group's address": {[]string{cardSerial}, map[string]string{
			function:   netFunction(`"MACAddress":"03:00:5e:00:20:01"`, ""),
			eth + "P1": typed("EthernetInterface", `"MACAddress":"03:00:5e:00:20:01"`)}, []string{cardPart}},
		"a GUID of zeros, and an address in place of one": {[]string{cardSerial}, map[string]string{
			function: netFunction(`"MACAddress":"02:00:5e:00:20:01"`,
				`"PortGUID":"0x0000000000000000","PermanentPortGUID":"02:00:5e:00:20:01"`)},
			[]string{cardPart, macs[0], macs[1]}},
		"one name for the ports of two systems": {[]string{cardSerial}, map[string]string{
			card + "/NetworkDeviceFunctions/F2":           netFunction(`"MACAddress":"02:00:5e:00:20:02"`, ""),
			"/redfish/v1/Systems/2/EthernetInterfaces/P1": typed("EthernetInterface", `"MACAddress":"02:00:5e:00:20:02"`)},
			[]string{cardPart}},
		"a body that does not read": {[]string{accelSerial},
			map[string]string{device: `{"@odata.type":"#PCIeDevice.v1_0_0.PCIeDevice",` + accelUUID + `,"a":1,"a":2}`},
			[]string{ofAccel, accel + "#/UUID q:accel1.uuid"}},
	} {
		t.Run(name, func(t *testing.T) {
			rs := identified(c.changed)
			var rows []platform.StatedRow
			for _, r := range c.rows {
				at, source, _ := strings.Cut(r, " ")
				rows = append(rows, platform.StatedRow{At: at, Source: source})
			}
			show := func() quantity.Shown { return quantity.ShownIn(rs) }
			got := quantity.Identities(rs, show, quantity.Aliases(rs, profile.Aliases{}), rows, func(part string) bool {
				return slices.Contains([]string{"accel1", "nic1", "nic2", "psu1", "psu2", "dev1"}, part)
			})
			want := map[string]statekey.Key{}
			for _, w := range c.want {
				at, key, _ := strings.Cut(w, " ")
				want[at] = statekey.Key(key)
			}
			if !maps.Equal(got, want) {
				t.Errorf("proposed %v, want %v", got, want)
			}
			places := quantity.ShownIn(rs).Places()
			for at := range got {
				if !slices.Contains(places, at) {
					t.Errorf("%s is proposed and is no place of an identity", at)
				}
			}
		})
	}
}

func TestNamesPart(t *testing.T) {
	const parts = "/redfish/v1/Systems/1/Processors/{p*}#"
	for row, want := range map[[2]string]bool{
		{accel + "#/UUID", "q:accel1.uuid"}: true, {parts + "/SerialNumber", "q:{p}.serial"}: true,
		{parts + "/{m*}", "q:accel1.{m}"}: true, {accel + "#/{m*}", "q:accel1.uuid"}: true,
		{accel + "#/UUID", "q:accel1.temp0"}: false, {accel + "#/UUID", "q:accel9.uuid"}: false,
		{parts + "/SerialNumber", "{p}.power"}:                false,
		{function + "#/Ethernet/MACAddress", "q:nic1.mac.P1"}: false, {parts + "/Reading", "q:{p}.temp0"}: false,
	} {
		if got := quantity.NamesPart([]platform.StatedRow{{At: row[0], Source: row[1]}},
			func(part string) bool { return part != "accel9" }); got != want {
			t.Errorf("%q names a part: %v", row, got)
		}
	}
}

// The places of what is shown are those that a row may bind an identity at, and none of what only tells of one.
func TestShownPlaces(t *testing.T) {
	rs := resources(map[string]string{
		eth + "P1": typed("EthernetInterface", `"Id":"P1",`+inUse),
		function:   typed("NetworkDeviceFunction", `"Id":"F1","InfiniBand":{"SystemGUID":"0200:5e03:0000:2000",`+portGUID+`}`),
		adapter:    adapterPort(`"02:00:5e:00:20:01","02:00:5e:00:20:02"`, ""),
	}, nil)
	got := quantity.ShownIn(rs).Places()
	slices.Sort(got)
	if want := []string{function + "#/InfiniBand/PortGUID", eth + "P1#/MACAddress"}; !slices.Equal(got, want) {
		t.Errorf("places %q, want %q", got, want)
	}
}

// Whatever bodies a machine answers with, only what they show of an identity is proposed, and nothing that a row binds.
func FuzzIdentities(f *testing.F) {
	for _, r := range identified(nil) {
		f.Add(r.Body, r.Body)
	}
	f.Add([]byte(typed("Processor", `"UUID":7`)), []byte(typed("EthernetInterface", `"Id":"","MACAddress":"02:00:5e:00:20:01"`)))
	f.Add([]byte(adapterPort(`"02:00:5e:00:20:01"`, `"0200:5e03:0000:2001"`)), []byte(netFunction("", portGUID)))
	f.Fuzz(func(t *testing.T, one, other []byte) {
		rows := []platform.StatedRow{{At: card + "#/SerialNumber", Source: "q:nic1.serial"},
			{At: eth + "P1#/UUID", Source: "q:nic1.uuid"}, {At: function + "#/PartNumber", Source: "q:nic1.part-number"}}
		for _, at := range []string{card, function, eth + "P1", accel, adapter} {
			rs := identified(map[string]string{at: string(one), device: string(other)})
			places := quantity.ShownIn(rs).Places()
			show := func() quantity.Shown { return quantity.ShownIn(rs) }
			for place, k := range quantity.Identities(rs, show, quantity.Aliases(rs, profile.Aliases{}), rows,
				func(part string) bool { return part == "nic1" }) {
				if part, _, _ := k.Identity(); part != "nic1" || !slices.Contains(places, place) || place == rows[0].At {
					t.Errorf("proposed %q at %q", k, place)
				}
			}
		}
	})
}
