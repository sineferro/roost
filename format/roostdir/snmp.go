// SPDX-License-Identifier: BSD-3-Clause

package roostdir

import (
	"github.com/sineferro/roost/format/naming"
	"github.com/sineferro/roost/format/snmpfile"
	"github.com/sineferro/roost/yamlfile"
)

// snmpTables is the layout's directory of the tables by which simulated things are shown by SNMP.
const snmpTables = "snmp"

// The most SNMP tables of a roost.
var maxSNMPTables = 64

// SNMPTable is the table named name.
func (r *Roost) SNMPTable(name string) (*snmpfile.Table, error) {
	if !naming.Valid(name) {
		return nil, refused(snmpTables, yamlfile.ErrMissing)
	}
	if _, err := kind(r.root, snmpTables, snmpTables); err != nil {
		return nil, err
	}
	return one(r, snmpTables, name, snmpfile.MaxBytes, func(data []byte) (*snmpfile.Table, error) {
		return snmpfile.Read(data, nil)
	})
}

// checkSNMPTables reads every table and returns what they have that is probably a mistake. A table has no numbers of a
// machine, so one that is invented is no notice.
func (r *Roost) checkSNMPTables() (notices []string, err error) {
	err = each(r, snmpTables, maxSNMPTables, snmpfile.MaxBytes, maxSNMPTables*snmpfile.MaxBytes, nodeReader(maxRoostNodes),
		snmpfile.Read, func(name string, t *snmpfile.Table) error {
			for _, says := range t.Notices() {
				notices = append(notices, snmpTables+"/"+name+".yaml: "+says)
			}
			return nil
		})
	return notices, err
}
