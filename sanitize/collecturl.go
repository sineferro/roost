// SPDX-License-Identifier: BSD-3-Clause

package sanitize

import (
	"iter"
	"regexp"
	"strings"

	"github.com/sineferro/libhootl/redact/texturl"
	"github.com/sineferro/roost/identity"
	"github.com/sineferro/roost/internal/rules"
)

// noScheme is a URL without its scheme and //.
func noScheme(u string) string {
	if i := strings.Index(u, "://"); i >= 0 {
		return u[i+3:]
	}
	return u
}

// urls collects the hosts of the URLs a text holds and their credentials and query values, a password unless it
// is too common to sweep and any other when strong, and says whether it holds any URL part. Of what may be a login, what would be
// the password is collected when strong.
func (c *collector) urls(v string) (bool, error) {
	url := false
	err := c.logins.readings(v, func(parts iter.Seq[texturl.Part]) error {
		for p := range withoutKept(v, parts) {
			url = true
			switch p.Kind {
			case texturl.Host:
				o, ok := hostOriginal(v[p.Start:p.End])
				if !ok {
					continue
				}
				c.named[strings.ToLower(o.Value)] = true
				add := c.addUnskipped
				if c.short(o) {
					add = c.add
				}
				if err := add(o); err != nil {
					return err
				}
			case texturl.Password:
				in := p.Value(v)
				c.secretIf(in, !tooCommon(in, c.vocab))
			case texturl.User, texturl.Value:
				c.secret(p.Value(v))
			case texturl.Unclear:
				if _, password, ok := strings.Cut(p.Value(v), ":"); ok {
					c.secret(password)
				}
			}
		}
		return nil
	})
	return url, err
}

// monitor collects the last segment of a task monitor's URL's path as a session, which is its token; a short
// segment, a number or a word is the monitor's name.
func (c *collector) monitor(v string, at int) error {
	if i := strings.IndexAny(v, "?#;"); i >= 0 {
		v = v[:i]
	}
	v = strings.TrimRight(v, "/")
	seg := v[strings.LastIndexByte(v, '/')+1:]
	if len(seg) < 16 || strings.Trim(seg, "0123456789") == "" || c.vocab.HasFold(seg) {
		return nil
	}
	return c.addAt(identity.Original{Class: identity.Session, Value: seg, Shaped: true}, at)
}

var leadingIPv4 = regexp.MustCompile(`^([0-9]{1,3}\.[0-9]{1,3}\.[0-9]{1,3}\.[0-9]{1,3})(:[0-9]{1,5})?/`)

// image collects what a VirtualMedia Image value names: its path as a name drawn in the shape of an image's, and
// with no scheme the address, with or without a port, or the user and the host before a colon that start it, as
// its host. Redfish links and the hosts of public publishers are left alone.
func (c *collector) image(typ, member, v string, at int) error {
	first, _, _ := strings.Cut(v, "/")
	if typ != "VirtualMedia" || member != "Image" || v == "" || strings.HasPrefix(v, "/redfish/") || rules.PublicHost(first) {
		return nil
	}
	return c.logins.readings(v, func(parts iter.Seq[texturl.Part]) error {
		if at < 0 {
			// The second reading, of a text that is hidden. Its host comes first, as the path may hold it as a part.
			if _, err := c.urls(v); err != nil {
				return err
			}
		}
		err := c.imagePath(withoutLogin(v, parts), at)
		at = -1
		return err
	})
}

// imagePath is image for a value without a login.
func (c *collector) imagePath(v string, at int) error {
	var path string
	switch {
	case strings.Contains(v, "://"):
		rest := v[strings.Index(v, "://")+3:]
		host, p, _ := strings.Cut(rest, "/")
		if rules.PublicHost(rules.Host(v)) || rules.PublicHost(host) {
			return nil
		}
		path = p
	case strings.HasPrefix(v, "//"):
		_, path, _ = strings.Cut(v[2:], "/")
	case strings.Contains(v, ":/"):
		rest, err := c.imageHost(v)
		if err != nil {
			return err
		}
		if path = strings.TrimPrefix(rest, "/"); rest == v {
			path = v[strings.Index(v, ":/")+2:]
		}
	default:
		var err error
		if path, err = c.imageHost(v); err != nil {
			return err
		}
	}
	if i := strings.IndexAny(path, "?;"); i >= 0 {
		path = path[:i]
	}
	if path == "" {
		return nil
	}
	c.named[strings.ToLower(path)] = true
	if o := (identity.Original{Class: identity.Name, Value: path, Shaped: true, Image: true}); !c.set.Skip(o.Class, o.Value) {
		return c.addAt(o, at)
	}
	return nil
}

// withoutLogin is v with the login of the URL that it starts with, or what may be one, cut out. parts are those of v.
func withoutLogin(v string, parts iter.Seq[texturl.Part]) string {
	start, end := -1, 0
	for p := range parts {
		switch p.Kind {
		case texturl.User, texturl.Password, texturl.Unclear:
			if start < 0 {
				start = p.Start
			}
			end = p.End
			continue
		case texturl.Host:
			if start < 0 {
				start = p.Start
				continue
			}
		}
		break
	}
	if end == 0 {
		return v
	}
	at := strings.IndexByte(v[end:], '@') // which follows a login, and does not where the value was cut off
	return v[:start] + v[end+at+1:]
}

// imageHost collects the host that starts an image value with no scheme, and returns the path after it: an
// address and its port, or a user and a host of at least two labels before a colon. With neither the value is
// all path.
func (c *collector) imageHost(v string) (string, error) {
	if m := leadingIPv4.FindStringSubmatch(v); m != nil {
		if a, _, _, ok := identity.ParseAddr(m[1]); ok && !identity.Kept(a) {
			return v[len(m[0]):], c.add(identity.Original{Class: identity.IP, Value: m[1]})
		}
		return v, nil
	}
	login, path, ok := strings.Cut(v, ":")
	user, host, hasUser := strings.Cut(login, "@")
	if !hasUser {
		user, host = "", login
	}
	o, isHost := hostOriginal(host)
	if !ok || strings.Contains(login, "/") || !strings.Contains(host, ".") || !isHost {
		return v, nil
	}
	c.named[strings.ToLower(o.Value)] = true
	if err := c.addUnskipped(o); err != nil {
		return "", err
	}
	if user != "" && !c.set.Skip(identity.Account, user) {
		if err := c.add(identity.Original{Class: identity.Account, Value: user}); err != nil {
			return "", err
		}
	}
	return path, nil
}

func (c *collector) host(target string) error {
	t := rules.Host(target)
	if t == "" {
		return nil
	}
	if a, _, _, ok := identity.ParseAddr(t); ok {
		if identity.Kept(a) {
			return nil
		}
		return c.add(identity.Original{Class: identity.IP, Value: t})
	}
	if c.set.Skip(identity.Name, t) && !c.set.Short(t) {
		return nil
	}
	c.named[strings.ToLower(t)] = true
	return c.add(identity.Original{Class: identity.Name, Value: t})
}
