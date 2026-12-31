// SPDX-License-Identifier: BSD-3-Clause

package capture

import (
	"cmp"
	"strings"

	"github.com/sineferro/libhootl/encoding/jsondoc"
	"github.com/sineferro/libhootl/redfish"
)

// picked are the targets a crawl's bodies offer the probes, each the first of its kind in the order read: the
// relay's GPU and the GPU's Ports apart from any system's, since the relay's is preferred. relays are the path
// prefixes of the systems the family names as relays.
type picked struct {
	relays                           []string
	gpu, relayGPU, ports, relayPorts string
	sensors, many, one               string
}

// consider takes what the probes need from the body of the resource at path, which doc is.
func (p *picked) consider(path string, doc redfish.Resource, body []byte) {
	first := func(to *string, v string) { *to = cmp.Or(*to, v) }
	if strings.HasPrefix(doc.ODataType, "#SensorCollection.") {
		first(&p.sensors, path)
	}
	switch {
	case doc.Members >= 2:
		first(&p.many, path)
	case doc.Members == 1:
		first(&p.one, path)
	}
	if !strings.HasPrefix(doc.ODataType, "#Processor.") || !isGPU(body) {
		return
	}
	ports := ""
	for _, l := range doc.Links {
		if l.Pointer == "/Ports/@odata.id" {
			ports = l.Raw
		}
	}
	first(&p.gpu, path)
	first(&p.ports, ports)
	for _, r := range p.relays {
		if strings.HasPrefix(path, r) {
			first(&p.relayGPU, path)
			first(&p.relayPorts, ports)
			break
		}
	}
}

// isGPU says whether the object in body has a top-level ProcessorType of exactly GPU. A body that names the member
// twice, or in another case, is none.
func isGPU(body []byte) bool {
	var top struct{ ProcessorType string }
	return jsondoc.Decode(body, &top) == nil && top.ProcessorType == "GPU"
}
