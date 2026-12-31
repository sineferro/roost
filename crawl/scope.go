// SPDX-License-Identifier: BSD-3-Clause

package crawl

import (
	"errors"
	"slices"
	"strings"
)

// MaxScope is the most paths a scope names.
const MaxScope = 32

// ErrScope is the refusal of a scope that names no path a crawl may read.
var ErrScope = errors.New("crawl: a scope is at most 32 paths under /redfish/v1, none twice, where * stands for one whole " +
	"segment of a path with no query")

// Scope is the part of a service that a crawl reads: all at each of its paths and under it, and what lies on the way there from
// the service root. A segment that is * stands for any one. A path with a query, as one that expands a collection, is that one
// answer and its further pages, and nothing under it. A scope of no path is the whole service.
type Scope struct{ parts []part }

type part struct {
	segments []string
	query    string
}

// ParseScope is the scope of paths.
func ParseScope(paths []string) (Scope, error) {
	if len(paths) > MaxScope {
		return Scope{}, ErrScope
	}
	var s Scope
	for _, p := range paths {
		path, query, asks := strings.Cut(p, "?")
		one := part{segments(path), query}
		if len(one.segments) <= len(root) || !onWay(one.segments[:len(root)], root) || one.segments[len(root)] == "*" ||
			!one.plain() || asks && query == "" || strings.Contains(p, "#") || !Seedable(p) ||
			slices.ContainsFunc(s.parts, func(have part) bool {
				return have.query == query && slices.Equal(have.segments, one.segments)
			}) {
			return Scope{}, ErrScope
		}
		s.parts = append(s.parts, one)
	}
	return s, nil
}

var root = []string{"", "redfish", "v1"}

func segments(path string) []string { return strings.Split(strings.TrimSuffix(path, "/"), "/") }

// plain says whether each * of p is a whole segment, and none stands beside a query.
func (p part) plain() bool {
	return !slices.ContainsFunc(p.segments, func(s string) bool {
		return strings.Contains(s, "*") && (s != "*" || p.query != "")
	})
}

// Holds says whether the crawl reads the resource of a link's key.
func (s Scope) Holds(key string) bool {
	path, query, _ := strings.Cut(key, "?")
	at := segments(path)
	return len(s.parts) == 0 || len(at) >= len(root) && slices.ContainsFunc(s.parts, func(p part) bool {
		if p.query != "" && len(at) >= len(p.segments) {
			return query != "" && slices.Equal(at, p.segments)
		}
		return onWay(at, p.segments) || onWay(p.segments, at)
	})
}

// onWay says whether a leads to b: each segment of a is the one of b at its place, or either is *.
func onWay(a, b []string) bool {
	return len(a) <= len(b) && slices.EqualFunc(a, b[:len(a)], func(x, y string) bool { return x == y || x == "*" || y == "*" })
}

// Seeds are what to read whether linked or not: of each path what stands before its first *, or the path with its query.
func (s Scope) Seeds() []string {
	var out []string
	for _, p := range s.parts {
		at := p.segments
		if i := slices.Index(at, "*"); i >= 0 {
			at = at[:i]
		}
		seed := strings.Join(at, "/")
		if p.query != "" {
			seed += "?" + p.query
		}
		if !slices.Contains(out, seed) {
			out = append(out, seed)
		}
	}
	return out
}
