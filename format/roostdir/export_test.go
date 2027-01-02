// SPDX-License-Identifier: BSD-3-Clause

package roostdir

// SetPlatformBytes sets the bytes a check reads of every platform tree in all, until the function it returns
// restores it.
func SetPlatformBytes(n int) func() {
	was := maxPlatformBytes
	maxPlatformBytes = n
	return func() { maxPlatformBytes = was }
}

// SetMaxVariants sets the variants a check takes of every machine of a roost in all, until the function it returns
// restores it.
func SetMaxVariants(n int) func() {
	was := maxVariants
	maxVariants = n
	return func() { maxVariants = was }
}

// SetGoldenLimits sets the bytes of one golden, the goldens of a roost and the bytes of them all, until the function it
// returns restores them.
func SetGoldenLimits(file, count, total int) func() {
	f, c, n := maxGolden, maxGoldens, maxGoldenTotal
	maxGolden, maxGoldens, maxGoldenTotal = file, count, total
	return func() { maxGolden, maxGoldens, maxGoldenTotal = f, c, n }
}

// SetRoostNodes sets the budget of nodes a roost's scenarios share, and its tools, until the function it returns restores
// it.
func SetRoostNodes(n int) func() {
	was := maxRoostNodes
	maxRoostNodes = n
	return func() { maxRoostNodes = was }
}

// MachineLimits are the bounds a roost's machines are read within: the bytes of one file and of them all, and the nodes of
// them all.
type MachineLimits struct{ File, Total, Nodes int }

// DefaultMachineLimits are the bounds machines are read within.
func DefaultMachineLimits() MachineLimits {
	return MachineLimits{maxMachineFile, maxMachineTotal, maxMachineNodes}
}

// SetMachineLimits sets each bound l gives, leaving a zero one as it is, until the function it returns restores them.
func SetMachineLimits(l MachineLimits) func() {
	was := DefaultMachineLimits()
	set := func(to *int, v int) {
		if v != 0 {
			*to = v
		}
	}
	set(&maxMachineFile, l.File)
	set(&maxMachineTotal, l.Total)
	set(&maxMachineNodes, l.Nodes)
	return func() { maxMachineFile, maxMachineTotal, maxMachineNodes = was.File, was.Total, was.Nodes }
}

// SetScenarioTotal sets the bytes of every scenario file of a roost in all, until the function it returns restores the
// bound it was.
func SetScenarioTotal(n int) (was int, restore func()) {
	was = maxScenarioTotal
	maxScenarioTotal = n
	return was, func() { maxScenarioTotal = was }
}

// SetDigestLimits sets the entries, the depth of a name and the bytes the digest walks, until the function it returns
// restores them.
func SetDigestLimits(entries, depth int, bytes int64) func() {
	e, d, b := maxDigestEntries, maxDigestDepth, maxDigestBytes
	maxDigestEntries, maxDigestDepth, maxDigestBytes = entries, depth, bytes
	return func() { maxDigestEntries, maxDigestDepth, maxDigestBytes = e, d, b }
}

// SetCaptureLimits sets the entries and the bytes a capture's digest walks, until the function it returns restores them.
func SetCaptureLimits(entries int, bytes int64) func() {
	e, b := maxCaptureEntries, maxCaptureBytes
	maxCaptureEntries, maxCaptureBytes = entries, bytes
	return func() { maxCaptureEntries, maxCaptureBytes = e, b }
}

// FileSum is the digest's hash of the file name of r, as its walk takes a file it listed as regular.
func FileSum(r *Roost, name string) error {
	left := int64(1 << 20)
	_, err := fileSum(r.root, name, &left)
	return err
}

// SetMaxTop sets the entries of the roost's top a check looks through, until the function it returns restores them.
func SetMaxTop(n int) func() {
	was := maxTop
	maxTop = n
	return func() { maxTop = was }
}

// SetMaxSNMPTables sets the most SNMP tables of a roost, until the function it returns restores them.
func SetMaxSNMPTables(n int) func() {
	was := maxSNMPTables
	maxSNMPTables = n
	return func() { maxSNMPTables = was }
}

// SetMaxDevices sets the most devices of a roost, until the function it returns restores them.
func SetMaxDevices(n int) func() {
	was := maxDevices
	maxDevices = n
	return func() { maxDevices = was }
}
