// SPDX-License-Identifier: BSD-3-Clause

package machinefile

import (
	"cmp"
	"crypto/sha256"
	"errors"
	"fmt"
	"sync"

	"go.yaml.in/yaml/v3"

	"github.com/sineferro/roost/internal/clone"
	"github.com/sineferro/roost/internal/fault"
	"github.com/sineferro/roost/yamlfile"
)

// Read reads one machine file within its limits, refusing one that is not a valid machine.
func Read(data []byte) (*Machine, error) {
	return ReadWithin(data, nil)
}

// ReadWithin is Read charging the file's nodes to shared, when given. A file read before is not parsed again, and readings of
// one at once share one parse: each is given its own copy.
func ReadWithin(data []byte, shared *yamlfile.Reader) (*Machine, error) {
	key := keyOf(data)
	r, ok := machinesRead.Get(key)
	if !ok {
		var err error
		if r, err = shareParse(key, data); err != nil {
			return nil, err
		}
	}
	if shared != nil {
		if err := shared.Charge(r.Nodes); err != nil {
			return nil, err
		}
	}
	return r.M, nil
}

// reading is a machine as read, and the nodes of its document, which each reading of it is charged for.
type reading struct {
	M     *Machine
	Nodes int
}

// Clone is a copy of o with every map, slice and pointer of its exported fields copied, so that an edit of either
// is not seen in the other.
func (o *Machine) Clone() *Machine { return clone.Of(o) }

// keyOf is what a reading of data is known by: its bytes and the bounds it is read within.
func keyOf(data []byte) string {
	return fmt.Sprint(maxFile, maxNodes, maxWidth, maxDepth, maxSwitches, maxShort, maxMarks,
		maxBody, sha256.Sum256(data))
}

// flights are the readings of machines under way, by key: a reading of a file another is parsing waits for that parse.
var flights = struct {
	sync.Mutex
	at map[string]*flight
}{at: map[string]*flight{}}

// flight is one parse of a machine, its readers waiting on done for what it read, which none of them changes, or the
// refusal. A parse that ends in a panic leaves errNotRead.
type flight struct {
	done    chan struct{}
	waiting int
	r       reading
	err     error
}

var errNotRead = errors.New("is not read: its parse failed")

// shareParse is the machine of data, the file of key, parsed here or by the reading of it under way, for its caller alone.
func shareParse(key string, data []byte) (reading, error) {
	flights.Lock()
	f, under := flights.at[key]
	if under {
		f.waiting++
		flights.Unlock()
		<-f.done
	} else {
		f = &flight{done: make(chan struct{}), err: errNotRead}
		flights.at[key] = f
		flights.Unlock()
		if kept := f.fly(key, data); !kept && f.waiting == 0 {
			return f.r, f.err
		}
	}
	if f.err != nil {
		return reading{}, f.err
	}
	return clone.Of(f.r), nil
}

// fly parses data, the file of key, for the readings waiting on f, which none can join once it returns, and says whether the
// memo kept what it read.
func (f *flight) fly(key string, data []byte) (kept bool) {
	defer func() {
		flights.Lock()
		delete(flights.at, key)
		flights.Unlock()
		close(f.done)
	}()
	if f.r, f.err = parse(data); f.err != nil {
		return false
	}
	return machinesRead.Put(key, f.r)
}

// parseFile reads data, one machine file, within its limits.
func parseFile(data []byte) (reading, error) {
	y := yamlfile.New(yamlfile.Limits{Bytes: maxFile, Nodes: maxNodes, Width: maxWidth, Depth: maxDepth,
		KeyWork: 2 * maxWidth * maxWidth})
	var m Machine
	var empty error
	err := y.Document(data, "Machine", &m, func(doc *yaml.Node) error {
		empty = emptyContentType(doc)
		return nil
	})
	if err = cmp.Or(err, empty); err == nil {
		err = m.valid()
	}
	if err != nil {
		return reading{}, yamlfile.Refused(ErrInvalid, err, data)
	}
	return reading{&m, maxNodes - y.NodesLeft()}, nil
}

// machinesRead holds the machines read so far by the bytes they were read of and the bounds they were read within: a
// roost opened again, or a machine read again, as a check reads it for each start of it, parses none of them.
var machinesRead = &clone.Memo[reading]{Most: 32, Bytes: 128 << 20}

// emptyContentType refuses a resource that writes contentType as an empty string, which reads as leaving it out:
// the style's content type. The decoder cannot tell the two apart.
func emptyContentType(doc *yaml.Node) error {
	resources := yamlfile.Below(doc, "resources")
	if resources == nil {
		return nil
	}
	return fault.Each("resources", resources.Content, func(r *yaml.Node) error {
		v := yamlfile.Below(r, "contentType")
		if v != nil && v.Kind == yaml.ScalarNode && v.Tag == "!!str" && v.Value == "" {
			return invalid("/contentType", "a content type written empty")
		}
		return nil
	})
}
