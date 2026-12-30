// SPDX-License-Identifier: BSD-3-Clause

package capture

import (
	"testing"

	"github.com/sineferro/libhootl/redfish"
)

func TestPicks(t *testing.T) {
	gpu := []byte(`{"ProcessorType":"GPU"}`)
	doc := func(typ string, links ...redfish.Link) redfish.Resource {
		return redfish.Resource{ODataType: typ, Links: links}
	}
	ports := redfish.Link{Pointer: "/Ports/@odata.id", Raw: "/p"}
	t.Run("the first GPU and its ports, and the relay's apart", func(t *testing.T) {
		p := picked{relays: []string{"/redfish/v1/Systems/R/"}}
		p.consider("/redfish/v1/Systems/A/Processors/1", doc("#Processor.v1_0_0.Processor", ports), gpu)
		p.consider("/redfish/v1/Systems/R/Processors/1", doc("#Processor.v1_0_0.Processor",
			redfish.Link{Pointer: "/Ports/@odata.id", Raw: "/rp"}), gpu)
		p.consider("/redfish/v1/Systems/A/Processors/2", doc("#Processor.v1_0_0.Processor", ports), gpu)
		if p.gpu != "/redfish/v1/Systems/A/Processors/1" || p.ports != "/p" ||
			p.relayGPU != "/redfish/v1/Systems/R/Processors/1" || p.relayPorts != "/rp" {
			t.Errorf("picked %+v", p)
		}
	})
	for name, c := range map[string]struct {
		typ  string
		body []byte
	}{
		"a CPU":                         {"#Processor.v1_0_0.Processor", []byte(`{"ProcessorType":"CPU"}`)},
		"a GPU of another case":         {"#Processor.v1_0_0.Processor", []byte(`{"ProcessorType":"gpu"}`)},
		"a name of another case":        {"#Processor.v1_0_0.Processor", []byte(`{"processortype":"GPU"}`)},
		"a type named twice":            {"#Processor.v1_0_0.Processor", []byte(`{"ProcessorType":"CPU","ProcessorType":"GPU"}`)},
		"a type named twice, the same":  {"#Processor.v1_0_0.Processor", []byte(`{"ProcessorType":"GPU","ProcessorType":"GPU"}`)},
		"a type that is no text":        {"#Processor.v1_0_0.Processor", []byte(`{"ProcessorType":["GPU"]}`)},
		"a GPU that is not a processor": {"#Thing.v1_0_0.Thing", gpu},
		"an unrelated name twice below": {"#Processor.v1_0_0.Processor", []byte(`{"ProcessorType":"GPU","Oem":{"X":1,"X":2}}`)},
		"a byte that is not UTF-8":      {"#Processor.v1_0_0.Processor", []byte("{\"ProcessorType\":\"GPU\",\"Name\":\"\xff\"}")},
		"a body that is no JSON":        {"#Processor.v1_0_0.Processor", []byte(`GPU`)},
	} {
		var p picked
		p.consider("/x", doc(c.typ, ports), c.body)
		if p.gpu != "" || p.ports != "" {
			t.Errorf("%s: picked %+v", name, p)
		}
	}
	t.Run("a collection of sensors, and the first of many and of one member", func(t *testing.T) {
		var p picked
		p.consider("/s", redfish.Resource{ODataType: "#SensorCollection.SensorCollection"}, nil)
		p.consider("/one", redfish.Resource{Members: 1}, nil)
		p.consider("/many", redfish.Resource{Members: 3}, nil)
		p.consider("/many2", redfish.Resource{Members: 2}, nil)
		p.consider("/none", redfish.Resource{Members: 0}, nil)
		if p.sensors != "/s" || p.one != "/one" || p.many != "/many" {
			t.Errorf("picked %+v", p)
		}
	})
}
