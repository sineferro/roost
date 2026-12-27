// SPDX-License-Identifier: BSD-3-Clause

// Package admission holds why a node cannot start: kinds, each with fixed words and an exit.
package admission

import (
	"cmp"
	"errors"

	"github.com/sineferro/roost/program/exit"
)

// Kind is a reason a node refuses to start: a name, the fixed words it prints and its exit. The zero Kind is none.
type Kind struct {
	name, words string
	exit        exit.Kind
}

// NewKind is a kind of a program's own, beside those below. Its words quote nothing of what is refused.
func NewKind(name, words string, exit exit.Kind) Kind { return Kind{name, words, exit} }

// The kinds of refusal that what a start is asked to start on can have.
var (
	KindRoost    = NewKind("roost", "the roost's families do not load", exit.Policy)
	KindPlatform = NewKind("platform", "the platform tree does not load", exit.Policy)
	KindBundle   = NewKind("bundle", "the tree has several bundles: name one", exit.Usage)
	KindCapture  = NewKind("capture", "the capture it names is missing or refused", exit.Policy)
	KindFamily   = NewKind("family", "the capture's family is not among the profiles", exit.Policy)
	KindRelays   = NewKind("relays", "the family's profile relays a controller the node does not serve, or none the "+
		"capture relays", exit.Policy)
	KindJoin   = NewKind("join", "a join's readiness needs a host that boots", exit.Policy)
	KindLimits = NewKind("limits", "the family's profile has a negative limit, or a surface trigger or load step "+
		"waits for more connections or sessions than it allows", exit.Policy)
	KindModel = NewKind("model", "the platform cannot model the capture", exit.Policy)
	// KindReference is a capture the tree lists that does not hold, KindKey a capture that is not the one the tree's sets
	// are keyed by, and KindTemplates a capture that leaves a selected controller's set no answer to model.
	KindReference = NewKind("reference", "a capture the platform tree lists does not hold", exit.Policy)
	KindKey       = NewKind("key", "the capture is not the one the tree's sets are keyed by", exit.Policy)
	KindTemplates = NewKind("templates", "the capture holds no answer of a controller whose set the tree "+
		"selects", exit.Policy)
	// KindTags is a capture whose entry's tags do not hold: its host power or its states are not what the capture shows.
	KindTags = NewKind("tags", "a capture's tags do not hold", exit.Policy)
	// KindUsers is a tree whose bundles that serve IPMI differ in whose its users are, for a *UsersError.
	KindUsers = NewKind("users", "the tree's bundles that serve IPMI differ in the ipmi.users of their "+
		"family", exit.Policy)
)

// Refusal is a refusal to start. Its words are its kind's alone and quote nothing; Unwrap gives the cause. Where is the
// path in the roost's layout that is refused, or empty where it is none.
type Refusal struct {
	Kind  Kind
	Where string
	cause error
}

// Refuse is the refusal of kind k, for cause, which may be nil.
func Refuse(k Kind, cause error) *Refusal { return &Refusal{Kind: k, cause: cause} }

// Error is the kind's words, and "refused" for no kind.
func (r *Refusal) Error() string { return cmp.Or(r.Kind.words, "refused") }

// Unwrap is the cause.
func (r *Refusal) Unwrap() error { return r.cause }

// Exit is the exit of a kind: internal for none.
func (k Kind) Exit() exit.Kind {
	if k == (Kind{}) {
		return exit.Internal
	}
	return k.exit
}

// String is the kind's name.
func (k Kind) String() string { return k.name }

// KindOf is the kind of the first refusal in err's chain.
func KindOf(err error) (Kind, bool) {
	var r *Refusal
	if errors.As(err, &r) {
		return r.Kind, true
	}
	return Kind{}, false
}
