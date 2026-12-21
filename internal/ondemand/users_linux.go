//go:build linux

package ondemand

import (
	"context"
	"os"
	"os/exec"
)

func collectUsers(ctx context.Context) (any, error) {
	passwdBytes, err := os.ReadFile("/etc/passwd")
	if err != nil {
		return nil, err
	}
	groupBytes, err := os.ReadFile("/etc/group")
	if err != nil {
		return nil, err
	}
	groups, groupIDs, err := parseGroups(string(groupBytes))
	if err != nil {
		return nil, err
	}
	users, err := parsePasswd(string(passwdBytes), groups, groupIDs)
	if err != nil {
		return nil, err
	}

	lastOutput, err := exec.CommandContext(ctx, "last", "-n", "200", "-F", "-w").Output()
	if err != nil {
		return nil, err
	}
	whoOutput, err := exec.CommandContext(ctx, "who").Output()
	if err != nil {
		return nil, err
	}
	return UsersResult{
		Users:          users,
		Logins:         parseLast(string(lastOutput)),
		ActiveSessions: parseWho(string(whoOutput)),
	}, nil
}
