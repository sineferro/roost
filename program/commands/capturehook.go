// SPDX-License-Identifier: BSD-3-Clause

//go:build !testhooks

package commands

import (
	"context"
	"net"

	"github.com/sineferro/libhootl/clock"
)

func phaseHook() {}

func stoppableHook(context.Context) (freed func()) { return func() {} }

func clockHook(real clock.Clock) clock.Clock { return real }

func dialHook(tcp func(ctx context.Context, network, addr string) (net.Conn, error)) func(ctx context.Context,
	network, addr string) (net.Conn, error) {
	return tcp
}
