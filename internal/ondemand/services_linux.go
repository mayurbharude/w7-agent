//go:build linux

package ondemand

import (
	"context"
	"errors"
	"os/exec"
)

func handleServices(ctx context.Context, _ []byte) (any, error) {
	cmd := exec.CommandContext(ctx, "systemctl", "list-units", "--type=service", "--all", "--no-legend", "--plain", "--no-pager")
	output, err := cmd.Output()
	if err != nil {
		var execErr *exec.Error
		if errors.As(err, &execErr) {
			return nil, errors.New("systemctl_not_found")
		}
		return nil, err
	}
	return parseServices(string(output)), nil
}
