// SPDX-License-Identifier: BSD-3-Clause

package identity

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
)

// Scheme is how this build draws pseudonyms.
const Scheme = 1

// Draw names how the pseudonyms of an output were drawn, as the output itself says.
type Draw struct {
	Scheme int `json:"scheme"`
}

// Named says whether d names a scheme, this one or one that a later build has.
func (d Draw) Named() bool { return d.Scheme >= 1 }

// KeyedDraw is a draw and the id of its key, of which the id tells nothing. Two outputs of one scheme and one key have the same
// pseudonym for the same original, but where a run was told to replace OUIs or to shift the time, or drew one again. It is for
// the report: in an output, the id would tell anyone who has two that one key made both.
type KeyedDraw struct {
	Scheme int    `json:"scheme"`
	KeyID  string `json:"keyId"`
}

// DrawOf is the draw of this build under key.
func DrawOf(key []byte) KeyedDraw { return KeyedDraw{Scheme, keyID(key)} }

// keyID names a key without showing it: a MAC under it, of a message no draw makes, as each of theirs starts with a digit.
func keyID(key []byte) string {
	h := hmac.New(sha256.New, key)
	h.Write([]byte("tyto-key-id"))
	return hex.EncodeToString(h.Sum(nil))
}
