// SPDX-License-Identifier: BSD-3-Clause

package platform

import (
	"cmp"
	"maps"
	"slices"

	"github.com/sineferro/roost/internal/fault"
)

// TransferProtocols are the DMTF transfer protocols an image URL can be read for, each with the URL schemes it reads;
// "" is an image that names no scheme, as host/path or //host/path.
var TransferProtocols = map[string][]string{"CIFS": {"", "smb", "cifs"}, "FTP": {"ftp"}, "SFTP": {"sftp"},
	"HTTP": {"http"}, "HTTPS": {"https"}, "NFS": {"nfs"}, "SCP": {"scp"}, "TFTP": {"tftp"}}

// VirtualMedia takes the insert and eject actions of the slots of Collection, the system's where not given, for the
// transfer protocols named, an insert naming its protocol unless ProtocolOptional, when its image's scheme names it.
// An eject keeps the image and protocol shown where EjectKeepsImage says so.
type VirtualMedia struct {
	Collection       string   `yaml:"collection"`
	Protocols        []string `yaml:"protocols"`
	ProtocolOptional bool     `yaml:"protocolOptional"`
	EjectKeepsImage  bool     `yaml:"ejectKeepsImage"`
}

func (m *VirtualMedia) check() error {
	known := slices.Sorted(maps.Keys(TransferProtocols))
	return cmp.Or(pathAt("/collection", m.Collection, false), refuse(len(m.Protocols) == 0, "/protocols", "no protocol"),
		fault.Each("protocols", m.Protocols, func(p string) error { return word("", p, known) }))
}
