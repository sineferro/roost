# Security

## Reporting

Report a vulnerability privately, through GitHub's private vulnerability reporting: "Report a vulnerability" on the
repository's Security tab. Please do not open a public issue for one.

If you find real data in an output of roost or in this repository, report it the same way. Say where it is, what class it
is (a serial, an address, a credential, a name), its length and its shape. Never include the value: a report that quotes it
spreads it.

## Supported versions

Only the latest release is supported. A fix goes into the next release.

## Scope

roost talks to BMCs and handles what they hold: credentials, serials, addresses, names. [The security
page](docs/security.md) says what it protects and how.

A BMC is taken to be malfunctioning, not hostile. These are vulnerabilities:

- A real secret that survives into a sanitized capture or trace of realistic BMC output.
- A malfunctioning BMC exhausting or hanging a capture or record run: huge or endless bodies, malformed responses, hangs.
- `roost capture` or `roost record` checking a BMC's certificate less than their flags say.

Input crafted to defeat the sanitizer is not one.

A vulnerability of a served node, or of its operator API, is [tyto](https://github.com/sineferro/tyto)'s.
