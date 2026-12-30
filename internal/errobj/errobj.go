// SPDX-License-Identifier: BSD-3-Clause

// Package errobj builds the error object of a machine's failure from the Base registry. It is apart from roost so that the
// packages that read a roost need not carry the registry.
package errobj

import (
	"errors"
	"strings"

	"github.com/sineferro/libhootl/redfish/dmtf"
	"github.com/sineferro/roost/format/machinefile"
)

// The refusals of Of.
var (
	ErrNoCode    = errors.New("errobj: an error with no code or message")
	ErrNoMessage = errors.New("errobj: an error naming no Base registry message")
)

// Of is the machine's error object, for a code and a Base registry message with its arguments; ${path} in one is the
// path asked for. Each argument stands as written in the message.
func Of(x *machinefile.Expanded, e *machinefile.ErrorObject, path string) ([]byte, error) {
	if e.Code == "" || e.MessageID == "" {
		return nil, ErrNoCode
	}
	m, ok := dmtf.BaseMessage(e.MessageID)
	if !ok {
		return nil, ErrNoMessage
	}
	args, said := make([]any, len(e.Args)), make([]string, len(e.Args))
	for i, a := range e.Args {
		said[i] = strings.ReplaceAll(a, "${path}", path)
		args[i] = said[i]
	}
	env := x.ErrorCodes
	return machinefile.Encode(machinefile.Object{{Name: "error", Value: machinefile.Object{{Name: "code",
		Value: env.Code + e.Code},
		{Name: "message", Value: env.Message}, {Name: "@Message.ExtendedInfo", Value: []any{machinefile.Object{
			{Name: "MessageId", Value: env.MessageID + e.MessageID}, {Name: "Severity", Value: m.Severity},
			{Name: "Resolution", Value: m.Resolution}, {Name: "Message", Value: m.Fill(said...)},
			{Name: "MessageArgs", Value: args}, {Name: "RelatedProperties", Value: []any{}}}}}}}}, machinefile.AnswerStyle{}), nil
}

// For is Of for x, as the function Records takes.
func For(x *machinefile.Expanded) func(e *machinefile.ErrorObject, path string) ([]byte, error) {
	return func(e *machinefile.ErrorObject, path string) ([]byte, error) { return Of(x, e, path) }
}
