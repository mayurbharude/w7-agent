//go:build !linux

package ondemand

import (
	"context"
	"errors"
)

func handleServices(context.Context, []byte) (any, error) {
	return nil, errors.New("unsupported_os")
}
