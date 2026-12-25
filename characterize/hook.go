// SPDX-License-Identifier: BSD-3-Clause

//go:build !testhooks

package characterize

import (
	"context"

	"github.com/sineferro/roost/characterize/quantity"
)

// stepHook is called once each step of a scaffold's read and plan is done, before the scaffold asks whether ctx has
// ended.
func stepHook(context.Context, string) {}

// signalBound is the most signals a scaffold binds.
func signalBound() int { return maxSignals }

// decodeBody is object, whose calls a test counts.
func decodeBody(body []byte) (Map, bool) { return object(body) }

// identitiesIn is quantity.ShownIn, whose calls a test counts.
func identitiesIn(rs []quantity.Resource) quantity.Shown { return quantity.ShownIn(rs) }
