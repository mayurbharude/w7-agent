package ondemand

import (
	"context"
	"testing"
)

func TestParsePasswdAndGroups(t *testing.T) {
	groups, groupIDs, err := parseGroups("root:x:0:\nsudo:x:27:alice\nusers:x:100:\n")
	if err != nil {
		t.Fatalf("parseGroups() error = %v", err)
	}
	users, err := parsePasswd("root:x:0:0:root:/root:/bin/bash\nalice:x:1000:27:Alice:/home/alice:/bin/zsh\nbob:x:1001:100:Bob:/home/bob:/bin/sh\n", groups, groupIDs)
	if err != nil {
		t.Fatalf("parsePasswd() error = %v", err)
	}
	if len(users) != 3 {
		t.Fatalf("got %d users, want 3", len(users))
	}
	if users[0].Username != "root" || !users[0].IsAdmin || users[0].UID != 0 {
		t.Fatalf("root user = %#v", users[0])
	}
	if users[1].Username != "alice" || !users[1].IsAdmin || users[1].Home != "/home/alice" || users[1].Shell != "/bin/zsh" {
		t.Fatalf("alice user = %#v", users[1])
	}
	if users[2].IsAdmin {
		t.Fatalf("bob unexpectedly admin: %#v", users[2])
	}
}

func TestParseLast(t *testing.T) {
	raw := "alice    pts/1        host.example.com Mon Dec 21 10:15:00 2026 - still logged in\nbob      pts/2        192.0.2.2         Sun Dec 20 09:00:00 2026 - Sun Dec 20 10:00:00 2026 (01:00)\nwtmp begins Mon Dec  1 00:00:00 2026\n"
	logins := parseLast(raw)
	if len(logins) != 2 {
		t.Fatalf("got %d logins, want 2", len(logins))
	}
	if logins[0].User != "alice" || logins[0].TTY != "pts/1" || logins[0].From != "host.example.com" || !logins[0].StillLoggedIn {
		t.Fatalf("first login = %#v", logins[0])
	}
	if logins[1].User != "bob" || logins[1].From != "192.0.2.2" || logins[1].StillLoggedIn {
		t.Fatalf("second login = %#v", logins[1])
	}
}

func TestUsersDisabled(t *testing.T) {
	t.Setenv("W7_ENABLE_USERS", "")
	response := New("version").Dispatch(context.Background(), Request{ID: "u1", Op: "users"})
	if response.OK || response.Error != "disabled" {
		t.Fatalf("response = %#v, want disabled failure", response)
	}
}
