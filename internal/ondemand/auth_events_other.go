//go:build !linux

package ondemand

import (
	"context"
	"errors"
)

func handleAuthEvents(context.Context, []byte) (any, error) {
	return nil, errors.New("unsupported_os")
}
