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
	return schemaRoot(body) && !verbatimURL(url)
}

// schemaRoot says whether a JSON body's root names its JSON Schema and makes it no resource.
func schemaRoot(body []byte) bool {
	schema, resource, _ := rootOf(body)
	return schema && !resource
}

// The words of a JSON Schema, those that the Redfish schemas add among them, by what they hold. Those that give a value of the
// property defined, enum, default, const and examples, are none, and nor is a word that is not known.
var (
	// schemaTexts hold a text or a list of texts that tells of the property.
	schemaTexts = wordSet("$comment $id $ref $schema copyright deprecated description excerpt excerptCopy format " +
		"longDescription owningEntity pattern release required requiredOnCreate title type units uris versionAdded " +
		"versionDeprecated")
	// schemaNotes hold such a text by each name of an enum.
	schemaNotes = wordSet("enumDeprecated enumDescriptions enumLongDescriptions enumVersionAdded enumVersionDeprecated")
	// schemaMaps hold a schema by each name, and schemaLists a list of them; schemaParts hold one.
	schemaMaps  = wordSet("$defs definitions parameters patternProperties properties")
	schemaLists = wordSet("allOf anyOf oneOf")
	schemaParts = wordSet("actionResponse additionalProperties items not")
)

func wordSet(words string) map[string]bool {
	out := map[string]bool{}
	for w := range strings.FieldsSeq(words) {
		out[w] = true
	}
	return out
}

// defines says whether the string at path in a JSON Schema is a word of the schema's own on what it defines, and so no value of
// a unit's. A string where the schema language has none is no such word.
func defines(path []string, index []bool) bool {
	named := func(i int) bool { return i < len(path) && !index[i] }
	listed := func(i int) bool { return i < len(path) && index[i] }
	for i := 0; named(i); {
		switch k, last := path[i], len(path)-1; {
		case schemaTexts[k]:
			return i == last || i+1 == last && listed(last)
		case schemaNotes[k]:
			return i+1 == last && named(last)
		case schemaMaps[k] && named(i+1), schemaLists[k] && listed(i+1):
			i += 2
		case schemaParts[k]:
			i++
		default:
			return false
		}
	}
	return false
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
