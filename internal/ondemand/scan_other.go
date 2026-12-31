//go:build !linux

package ondemand

import (
	"context"
	"errors"
)

type scanManager struct{}

func newScanManager() *scanManager {
	return &scanManager{}
}

func (m *scanManager) supported() bool {
	return false
}

func (m *scanManager) start(context.Context, []byte) (any, error) {
	return scanSnapshot{State: "unsupported"}, nil
}

func (m *scanManager) status(context.Context, []byte) (any, error) {
	return scanSnapshot{State: "unsupported"}, nil
}

func (m *scanManager) result(context.Context, []byte) (any, error) {
	return nil, errors.New("unsupported")
}

func (m *scanManager) close() {}
