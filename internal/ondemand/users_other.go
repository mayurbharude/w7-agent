//go:build !linux

package ondemand

import (
	"context"
	"errors"
)

func collectUsers(context.Context) (any, error) {
	return nil, errors.New("unsupported_os")
}
