// SPDX-License-Identifier: BSD-3-Clause

package capture

import (
	"crypto/rand"
	"encoding/hex"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/sineferro/libhootl/net/wire"
	"github.com/sineferro/libhootl/redact/credential"
	"github.com/sineferro/roost/format/capdir"
	"github.com/sineferro/roost/internal/journal"
	"github.com/sineferro/roost/internal/rules"
)

// secrets are the run's own, the password, the Basic credential, each token issued and each other credential the BMC's
// headers hold, and what the journal holds of them for a resume to know them by.
type secrets struct {
	// scrub replaces them wherever the BMC echoes them, in everything the run writes of what the BMC sent.
	scrub     credential.Scrub
	common    credential.Common // the password in its place, where it is a common word or number
	pw        credential.Scrub  // the password's forms alone, which no digest the journal holds may be of
	salt      []byte            // the capture's, which the key is drawn from
	key       credential.Key
	taken     []string           // what the BMC's headers gave this run of them
	issued    [][]journal.Digest // the digests of those the runs were given, oldest first, for the journal
	issuedOut int                // those that issued has no room for
	hidden    []journal.Digest   // the digests of sessions earlier runs left whose paths hold a secret
}

// hold takes the secrets of a run that authenticates as a, under a salt of its own.
func (x *secrets) hold(a Auth) {
	add, both := x.scrub.Add, a.Basic
	if credential.IsCommon(a.Password) {
		// They say which resource or account a thing is, and not what its secret is.
		x.common.Keep = []string{"Id", "Name", "UserName", "RoleId"}
		add, both = x.common.Add, true // it is not known within a longer base64, so the credential is looked for whole
	}
	add(a.Password)
	if both {
		add(a.User + ":" + a.Password)
	}
	x.pw.Add(a.Password)
	x.pw.Add(a.User + ":" + a.Password)
	x.salt = make([]byte, 32)
	_, _ = rand.Read(x.salt) // it never returns an error
	x.key = credential.NewKey(a.Password, x.salt)
}

// recall takes up those of the earlier runs, as their journal j knows them.
func (x *secrets) recall(password string, j journal.Journal) {
	if j.ScrubSalt != "" {
		x.salt, _ = hex.DecodeString(j.ScrubSalt) // the reader checked it
		x.key = credential.NewKey(password, x.salt)
	}
	x.issued, x.issuedOut, x.hidden = slices.Clone(j.Secrets), j.SecretsDropped, slices.Clone(j.HiddenSessions)
	for _, ds := range append(slices.Clone(j.Secrets), j.HiddenSessions) {
		x.scrub.Recall(x.key, digestsOf(ds))
	}
	for _, v := range x.taken { // from the root's answer, under a key that no resume can draw
		x.note(v)
	}
}

// journaled records them in j, with the sessions undeleted, and returns how many of those j has no room for or cannot know.
func (x *secrets) journaled(j *journal.Journal, undeleted []string) (unnamed int) {
	j.ScrubSalt, j.Secrets, j.SecretsDropped = hex.EncodeToString(x.salt), slices.Clone(x.issued), x.issuedOut
	// A session whose path holds one of the run's secrets is not named, so no journal holds the secret, but kept by
	// its digest for a resume to find; unless the secret is the password, which the digest would check a guess at.
	j.Sessions, j.HiddenSessions = []string{}, slices.Clone(x.hidden)
	for _, p := range undeleted[:min(journal.MaxSessions-len(x.hidden), len(undeleted))] {
		switch {
		case !x.within(p):
			j.Sessions = append(j.Sessions, p)
		case !x.guessable(p) && len(p) <= journal.MaxDigest:
			j.HiddenSessions = append(j.HiddenSessions, stored(x.key.Digest(p)))
		default:
			unnamed++
		}
	}
	var out, lost int
	j.Secrets, j.HiddenSessions, out, lost = fitted(j.Secrets, j.HiddenSessions)
	j.SecretsDropped += out
	return unnamed + lost
}

// clean is v with each of them replaced.
func (x *secrets) clean(v string) string { return x.common.String(x.scrub.String(v)) }

// within says whether v holds one of them.
func (x *secrets) within(v string) bool { return x.clean(v) != v }

// guessable says whether v holds the password, so that a digest of v would check a guess at it.
func (x *secrets) guessable(v string) bool { return x.pw.String(v) != v }

// forget drops the hidden session d is the digest of, once it is deleted.
func (x *secrets) forget(d journal.Digest) {
	x.hidden = slices.DeleteFunc(x.hidden, func(h journal.Digest) bool { return h == d })
}

// recorded is headers as a line records them, with the run's secrets scrubbed from each name and value before
// recordHeaders redacts the credentials, so no redaction it writes is scrubbed again. A credential's value is
// redacted whole, and is not scrubbed first: its length is the value's own.
func (x *secrets) recorded(headers []wire.Header) [][2]string {
	raw := slices.Clone(headers)
	for _, h := range raw {
		x.scrub.RecallValue(h.Value) // an earlier run's token, met whole, is a secret in every header
	}
	for i, h := range raw {
		switch {
		case credential.Header(h.Name, nil):
		case strings.Trim(h.Value, "0123456789") == "": // a length or a count, not the common number that a password is
			raw[i].Value = x.scrub.String(h.Value)
		default:
			raw[i].Value = x.clean(h.Value)
		}
	}
	out := recordHeaders(raw)
	for i := range out {
		out[i][0] = x.scrub.String(out[i][0])
	}
	return out
}

// issue makes the scrub replace the token a login's head issues, from the line the login writes on, and keeps its
// digests for the journal, so a resume knows it too, in place of the oldest it has no room for.
func (x *secrets) issue(token string) {
	if token == "" {
		return
	}
	x.scrub.Add(token)
	x.taken = append(x.taken, token)
	ds := x.digests(token)
	if ds == nil {
		return // a policy stop
	}
	x.issued = append(x.issued, ds)
	for len(x.issued) > journal.MaxSecrets || lengths(x.issued) > journal.MaxLengths {
		x.issued, x.issuedOut = x.issued[1:], x.issuedOut+1
	}
}

// learn makes the scrub replace each credential that a head's fields hold, such as a cookie, as the lines redact them where
// they stand: those echoed says, but one within paths, which the run keys on. It returns how many it had no room for.
func (x *secrets) learn(fields []wire.Header, paths ...string) (left int) {
	for _, h := range fields {
		for _, v := range credential.Secrets(h.Name, h.Value, nil) {
			switch {
			case !echoed(v) || slices.Contains(x.taken, v) ||
				slices.ContainsFunc(paths, func(p string) bool { return strings.Contains(p, v) }):
			case len(v) > maxToken || len(x.taken) >= maxTaken:
				left++
			default:
				x.scrub.Add(v)
				x.taken = append(x.taken, v)
				x.note(v)
			}
		}
	}
	return left
}

// note keeps v's digests for the journal where it has room beside the tokens', which are worth more to a resume.
func (x *secrets) note(v string) {
	ds := x.digests(v)
	if ds == nil {
		return
	}
	if with := append(slices.Clone(x.issued), ds); len(with) <= journal.MaxSecrets && lengths(with) <= journal.MaxLengths {
		x.issued = with
		return
	}
	x.issuedOut++
}

// digests are those the journal may hold of the secret v: none where they would check a guess at the password, which v
// holds, or at v, being short.
func (x *secrets) digests(v string) []journal.Digest {
	if x.guessable(v) || !tokenLength(v) {
		return nil
	}
	return []journal.Digest{stored(x.key.Digest(v))}
}

// echoed says whether a header's credential is looked for in all the BMC sends, as the sanitizer looks for one: a value of
// eight characters or more, a letter and a digit among them, or of many digits alone, that is no setting. Others are as
// likely a word of the BMC's own data, as a cookie's language or path is. The sanitizer's echoed is another: it knows such a
// word by the vocabulary of its rules, which a capture has not read.
func echoed(v string) bool {
	if strings.Trim(v, "0123456789") == "" {
		return len(v) >= minToken
	}
	_, err := strconv.ParseFloat(v, 64)
	return err != nil && utf8.RuneCountInString(v) >= 8 && strings.ContainsAny(v, "0123456789") &&
		strings.ContainsFunc(v, unicode.IsLetter) && !rules.Setting(v)
}

// lengths is how many lengths the digests of tokens hold among them.
func lengths(tokens [][]journal.Digest) int {
	seen := map[int]bool{}
	for _, ds := range tokens {
		for _, d := range ds {
			seen[d.Len] = true
		}
	}
	return len(seen)
}

// tokenLength says whether a token's length is one the run takes.
func tokenLength(token string) bool { return len(token) >= minToken && len(token) <= maxToken }

const (
	minToken = 16
	maxToken = 4 << 10
	// maxTaken bounds the credentials the scrub looks for: each costs a search of every body in each of its forms.
	maxTaken = 32
)

// hiddenPath is the session path d is the digest of, when it is the member id less any trailing slash. None is the
// digest of a path with one: a login's guard refuses such a path, and a path read back from a line is scrubbed, so
// holds no secret to hide.
func (x *secrets) hiddenPath(d journal.Digest, id string) string {
	if bare := strings.TrimSuffix(id, "/"); x.key.Matches(digestsOf([]journal.Digest{d})[0], bare) {
		return bare
	}
	return ""
}

// scrubbed is c with what it holds of the BMC's scrubbed of the run's secrets: the paths it names, the host states
// and the certificate's names.
func (x *secrets) scrubbed(c capdir.Capture) capdir.Capture {
	states := func(m map[string]string) map[string]string {
		if m == nil {
			return nil
		}
		out := make(map[string]string, len(m))
		for k, v := range m {
			out[x.clean(k)] = x.clean(v)
		}
		return out
	}
	c.HostState.Start, c.HostState.End = states(c.HostState.Start), states(c.HostState.End)
	c.TLS = x.scrubbedTLS(c.TLS)
	c.Caps = slices.Clone(c.Caps)
	for i := range c.Caps {
		c.Caps[i].Collection = x.clean(c.Caps[i].Collection)
	}
	return c
}

// scrubbedTLS is t with the certificate's names scrubbed of the run's secrets.
func (x *secrets) scrubbedTLS(t capdir.TLSFacts) capdir.TLSFacts {
	t.Subject, t.Issuer = x.clean(t.Subject), x.clean(t.Issuer)
	return t
}

// fitted is the token digests and hidden sessions a journal holds, within its bound on the lengths among all of
// them: the oldest tokens are dropped first, then the latest hidden sessions, each counted.
func fitted(tokens [][]journal.Digest, hidden []journal.Digest) (_ [][]journal.Digest, _ []journal.Digest, out, lost int) {
	for lengths(append(slices.Clone(tokens), hidden)) > journal.MaxLengths {
		if len(tokens) > 0 {
			tokens, out = tokens[1:], out+1
			continue
		}
		hidden, lost = hidden[:len(hidden)-1], lost+1
	}
	return tokens, hidden, out, lost
}

// stored is d as a journal holds it.
func stored(d credential.Digest) journal.Digest {
	return journal.Digest{Len: d.Len, MAC: hex.EncodeToString(d.MAC[:])}
}

// digestsOf is ds as the scrub takes them; the reader checked each.
func digestsOf(ds []journal.Digest) []credential.Digest {
	out := make([]credential.Digest, len(ds))
	for i, d := range ds {
		mac, _ := hex.DecodeString(d.MAC)
		out[i] = credential.Digest{Len: d.Len, MAC: [16]byte(mac)}
	}
	return out
}
