// SPDX-License-Identifier: BSD-3-Clause

package platform

import "github.com/sineferro/roost/format/layoutfile"

const layoutFile = "layout.yaml"

// layout reads where the parts of the hardware are, where the tree says it.
func (l *loader) layout() error {
	data, ok, err := l.r.file(layoutFile)
	if err != nil || !ok {
		return err
	}
	parts := make(map[string]layoutfile.Part, len(l.p.Hardware.Components))
	for name, c := range l.p.Hardware.Components {
		parts[name] = layoutfile.Part{Kind: c.Kind, Board: c.Board}
	}
	if l.p.Layout, err = layoutfile.ReadMachine(data, l.r.bounded(), parts); err != nil {
		return said(layoutFile, err)
	}
	return nil
}
