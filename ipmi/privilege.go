// SPDX-License-Identifier: BSD-3-Clause

package ipmi

import "github.com/sineferro/libhootl/net/rmcp"

// The limits of what a managed system may be configured with, which the view that serves it and the reader of its
// configuration both hold to.
const (
	// MaxChannel is the highest number a LAN channel may have. The lowest is 1.
	MaxChannel = 11
	// MaxSessions is the most sessions that Get Session Info can count.
	MaxSessions = 63
)

// The channel and its limit where the configuration states none.
const (
	DefaultChannel uint8 = 1
	DefaultLimit         = rmcp.PrivilegeAdministrator
)
