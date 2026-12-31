// SPDX-License-Identifier: BSD-3-Clause

//go:build testhooks

package capture

import (
	"sync/atomic"

	"github.com/sineferro/libhootl/net/wire"
	"github.com/sineferro/roost/format/capdir"
)

// OnKill calls f at each point capture names where a kill would leave its directory as it
// stands: "body" once request seq's body file is written and before its line, "line" once its line is
// written and before the journal, "journal" once the journal after line seq is written, and "probe"
// or "login" once the journal records a probe or a login about to be sent after line seq. f may end
// the run there. nil undoes it.
func OnKill(f func(event string, seq int)) { killing.Store(&f) }

var killing atomic.Pointer[func(event string, seq int)]

func killHook(event string, seq int) {
	if f := killing.Load(); f != nil && *f != nil {
		(*f)(event, seq)
	}
}

// OnHeaders makes capture send the headers f returns in place of each request's own, above its
// guard, so a test can make it attempt what the guard must refuse. nil undoes it.
func OnHeaders(f func(method, target string, headers []wire.Header) []wire.Header) { heading.Store(&f) }

var heading atomic.Pointer[func(method, target string, headers []wire.Header) []wire.Header]

func headerHook(method, target string, headers []wire.Header) []wire.Header {
	if f := heading.Load(); f != nil && *f != nil {
		return (*f)(method, target, headers)
	}
	return headers
}

// OnSend makes capture send what f returns in place of each request it is about to send,
// above its guard, so a test can make it attempt what the guard must refuse. nil undoes it.
func OnSend(f func(method, target string) (string, string)) { sending.Store(&f) }

var sending atomic.Pointer[func(method, target string) (string, string)]

func hook(method, target string) (string, string) {
	if f := sending.Load(); f != nil && *f != nil {
		return (*f)(method, target)
	}
	return method, target
}

// OnLink makes capture fail to write each link to links.jsonl that f returns an error for, as
// a failed write would. nil undoes it.
func OnLink(f func(capdir.Link) error) { linkFailing.Store(&f) }

var linkFailing atomic.Pointer[func(capdir.Link) error]

func linkHook(l capdir.Link) error {
	if f := linkFailing.Load(); f != nil && *f != nil {
		return (*f)(l)
	}
	return nil
}

// OnVolatile makes capture fail to write volatile.json when f returns an error for it, as a
// failed write would. nil undoes it.
func OnVolatile(f func(capdir.Volatile) error) { volatileFailing.Store(&f) }

var volatileFailing atomic.Pointer[func(capdir.Volatile) error]

func volatileHook(v capdir.Volatile) error {
	if f := volatileFailing.Load(); f != nil && *f != nil {
		return (*f)(v)
	}
	return nil
}

// OnFirst calls f with each resource whose first-pass answer capture keeps for its second pass,
// and what it keeps. nil undoes it.
func OnFirst(f func(url string, kept any)) { keeping.Store(&f) }

var keeping atomic.Pointer[func(url string, kept any)]

func firstHook(url string, a answer) {
	if f := keeping.Load(); f != nil && *f != nil {
		(*f)(url, a)
	}
}
