// SPDX-License-Identifier: BSD-3-Clause

package sanitize

import (
	"strings"

	"github.com/sineferro/roost/internal/rules"
)

// pathOf is a URL without its query.
func pathOf(url string) string {
	if i := strings.IndexByte(url, '?'); i >= 0 {
		return url[:i]
	}
	return url
}

// verbatimURL says whether a request URL names a schema or registry document, which no rule reads.
func verbatimURL(url string) bool {
	p := pathOf(url)
	return p == "/redfish/v1/$metadata" || p == "/redfish/v1/odata" || strings.HasPrefix(p, "/redfish/v1/Registries/") ||
		strings.HasPrefix(p, "/redfish/v1/JsonSchemas/") || strings.HasPrefix(p, "/redfish/v1/Schemas/") || biosRegistry(p)
}

// biosRegistry says whether a path is where a vendor serves a system's BIOS attribute registry, under its Bios.
func biosRegistry(p string) bool {
	rest, ok := strings.CutPrefix(p, "/redfish/v1/Systems/")
	segs := strings.Split(rest, "/")
	return ok && len(segs) == 3 && segs[0] != "" && segs[0] != "." && segs[0] != ".." && segs[1] == "Bios" &&
		segs[2] == "BiosRegistry"
}

// registryPath says whether a URL is where registries are served: under the service's registries, or the
// registries a BMC serves beside the service.
func registryPath(url string) bool {
	p := pathOf(url)
	return strings.HasPrefix(p, "/redfish/v1/Registries/") || strings.HasPrefix(p, "/registries/") || biosRegistry(p)
}

// misplacedRegistry says whether a JSON body is typed a registry but served outside the registries, so it is
// sanitized as any body and noted.
func misplacedRegistry(url string, body []byte) bool {
	t, _ := rules.TypeOf(body)
	return !registryPath(url) && (t == "AttributeRegistry" || t == "MessageRegistry")
}

// verbatimBody says whether a body served at url is a schema or registry document: by its URL, or by a registry's
// type where registries are served. A root that names its JSON Schema makes it none elsewhere.
func verbatimBody(url string, body []byte) bool {
	if verbatimURL(url) {
		return true
	}
	_, _, registry := rootOf(body)
	return registry && registryPath(url)
}

// misplacedSchema says whether a JSON body's root names its JSON Schema and no resource, though it is served
// outside the schemas, so it is sanitized as any body and noted.
func misplacedSchema(url string, body []byte) bool {
	schema, resource, _ := rootOf(body)
	return schema && !resource && !verbatimURL(url)
}

// rootOf reads a JSON object's root members: whether one names its JSON Schema, whether one makes it a resource, and
// whether its type, the first read, is a registry's.
func rootOf(body []byte) (schema, resource, registry bool) {
	d := jsonDecoder(body)
	if tok, err := d.ReadToken(); err != nil || tok.Kind() != '{' {
		return false, false, false
	}
	for d.PeekKind() != '}' {
		name, err := d.ReadToken()
		if err != nil {
			return false, false, false
		}
		switch name.String() {
		case "$schema", "$id":
			schema = true
		case "@odata.id":
			resource = true
		case "@odata.type":
			resource = true
			if d.PeekKind() == '"' {
				v, err := d.ReadToken()
				if err != nil {
					return false, false, false
				}
				if t := strings.TrimPrefix(v.String(), "#"); strings.HasSuffix(t, ".AttributeRegistry") ||
					strings.HasSuffix(t, ".MessageRegistry") {
					return schema, true, true
				}
				continue
			}
		}
		if err := d.SkipValue(); err != nil {
			return false, false, false
		}
	}
	return schema, resource, false
}
