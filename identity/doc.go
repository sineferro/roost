// SPDX-License-Identifier: BSD-3-Clause

// Package identity classifies identifiers, derives HMAC pseudonyms, and reads and writes a MAC address, a GUID or a UUID in any
// of its notations: the digits of one (Digits), the one in a text (In), and one as another is written (WriteAs). CardAddress
// is the one rule of how far two addresses of a card are apart and which GUID is made from which.
//
// It owns the vocabulary of classes. The table in classes.go lists each class once, with how a value is written, how its
// pseudonym is drawn, and what a pseudonym of it looks like. The table of package facts, below this one, holds how short a
// value is no identifier, whether a map carries it, and which scan shapes find it. A fact belongs in one of the two when it
// is about the class, even if one consumer alone reads it; what a consumer does with a class is that consumer's behaviour
// and stays there, in a map over Classes that a test holds complete. A class not in the table is refused: Parse for a text
// from outside, and a panic for anything else. A class is added by its constant, its entry in each table, a draw function
// and the rule files that name properties of it.
//
// # Scheme
//
// How a pseudonym is drawn is Scheme, which every output names with the id of its key (Draw), since a reader cannot tell a
// pseudonym of another draw from one of another original. The bytes that scheme 1 draws never change, but for the
// GUIDs that docs/data-path.md lists. A draw that gives an
// original another pseudonym is scheme 2: it puts its number first in the message of every keyed hash (Message), so that the
// two share none under one key, and Scheme becomes 2. An identity map says its scheme too, 1 where it says none, and is carried
// into a run of that scheme alone. The options that only a simulator sets, WholeMAC and KeepDistances, are no part of a scheme,
// since what they draw goes into no output.
package identity
