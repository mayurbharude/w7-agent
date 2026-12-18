//go:build !linux

package main

import "context"

func startMetricsLoop(_ context.Context, _ *tunnelSession) {
	// Host metrics collection is only enabled on Linux agents.
}

