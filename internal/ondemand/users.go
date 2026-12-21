package ondemand

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"strconv"
	"strings"
	"time"
)

const (
	maxUsers          = 500
	maxUserLogins     = 200
	maxActiveSessions = 200
)

type User struct {
	Username string `json:"username"`
	UID      uint32 `json:"uid"`
	GID      uint32 `json:"gid"`
	Home     string `json:"home"`
	Shell    string `json:"shell"`
	IsAdmin  bool   `json:"is_admin"`
}

type Login struct {
	User          string `json:"user"`
	TTY           string `json:"tty"`
	From          string `json:"from"`
	Time          string `json:"time"`
	StillLoggedIn bool   `json:"still_logged_in"`
}

type UsersResult struct {
	Users          []User  `json:"users"`
	Logins         []Login `json:"logins"`
	ActiveSessions []Login `json:"active_sessions"`
}

func parsePasswd(raw string, groups map[string]map[string]struct{}, groupIDs map[uint32]string) ([]User, error) {
	var users []User
	for lineNo, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Split(line, ":")
		if len(fields) != 7 {
			return nil, fmt.Errorf("invalid passwd entry on line %d", lineNo+1)
		}
		uid, err := strconv.ParseUint(fields[2], 10, 32)
		if err != nil {
			return nil, fmt.Errorf("invalid uid on passwd line %d", lineNo+1)
		}
		gid, err := strconv.ParseUint(fields[3], 10, 32)
		if err != nil {
			return nil, fmt.Errorf("invalid gid on passwd line %d", lineNo+1)
		}
		groupName := groupIDs[uint32(gid)]
		_, primaryAdminGroup := adminGroupNames[groupName]
		_, explicitAdmin := groups[groupName][fields[0]]
		isAdmin := uid == 0 || primaryAdminGroup || explicitAdmin
		for groupName, members := range groups {
			if _, admin := adminGroupNames[groupName]; admin {
				if _, member := members[fields[0]]; member {
					isAdmin = true
					break
				}
			}
		}
		users = append(users, User{
			Username: fields[0],
			UID:      uint32(uid),
			GID:      uint32(gid),
			Home:     fields[5],
			Shell:    fields[6],
			IsAdmin:  isAdmin,
		})
		if len(users) == maxUsers {
			break
		}
	}
	return users, nil
}

var adminGroupNames = map[string]struct{}{
	"sudo":  {},
	"wheel": {},
	"admin": {},
}

func parseGroups(raw string) (map[string]map[string]struct{}, map[uint32]string, error) {
	groups := make(map[string]map[string]struct{})
	groupIDs := make(map[uint32]string)
	for lineNo, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Split(line, ":")
		if len(fields) != 4 {
			return nil, nil, fmt.Errorf("invalid group entry on line %d", lineNo+1)
		}
		gid, err := strconv.ParseUint(fields[2], 10, 32)
		if err != nil {
			return nil, nil, fmt.Errorf("invalid gid on group line %d", lineNo+1)
		}
		groupIDs[uint32(gid)] = fields[0]
		members := make(map[string]struct{})
		for _, member := range strings.Split(fields[3], ",") {
			if member = strings.TrimSpace(member); member != "" {
				members[member] = struct{}{}
			}
		}
		groups[fields[0]] = members
	}
	return groups, groupIDs, nil
}

func parseLast(raw string) []Login {
	var logins []Login
	for _, line := range strings.Split(raw, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 3 || isLastPreamble(fields[0]) {
			continue
		}
		user, tty := fields[0], fields[1]
		from := ""
		if len(fields) > 2 {
			from = fields[2]
		}
		timeStart := -1
		for i := 2; i < len(fields); i++ {
			if isWeekday(fields[i]) {
				timeStart = i
				break
			}
		}
		if timeStart < 0 {
			continue
		}
		start := strings.Index(line, fields[timeStart])
		if start < 0 {
			continue
		}
		loginTime := strings.TrimSpace(line[start:])
		stillLoggedIn := strings.Contains(strings.ToLower(loginTime), "still logged in")
		if end := strings.Index(loginTime, " - "); end >= 0 {
			loginTime = strings.TrimSpace(loginTime[:end])
		} else if stillLoggedIn {
			loginTime = strings.TrimSpace(strings.TrimSuffix(loginTime, "still logged in"))
		}
		if timeStart == 2 {
			from = ""
		}
		logins = append(logins, Login{
			User:          user,
			TTY:           tty,
			From:          from,
			Time:          loginTime,
			StillLoggedIn: stillLoggedIn,
		})
		if len(logins) == maxUserLogins {
			break
		}
	}
	return logins
}

func parseWho(raw string) []Login {
	var sessions []Login
	for _, line := range strings.Split(raw, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 4 {
			continue
		}
		from := ""
		if open := strings.LastIndex(line, "("); open >= 0 {
			if close := strings.Index(line[open+1:], ")"); close >= 0 {
				from = line[open+1 : open+1+close]
			}
		}
		end := len(fields)
		if end > 5 {
			end = 5
		}
		sessions = append(sessions, Login{
			User:          fields[0],
			TTY:           fields[1],
			From:          from,
			Time:          strings.Join(fields[2:end], " "),
			StillLoggedIn: true,
		})
		if len(sessions) == maxActiveSessions {
			break
		}
	}
	return sessions
}

func handleUsers(ctx context.Context, _ []byte) (any, error) {
	log.Printf("ondemand users request at %s", time.Now().Format(time.RFC3339Nano))
	if !strings.EqualFold(strings.TrimSpace(os.Getenv("W7_ENABLE_USERS")), "true") {
		return nil, errors.New("disabled")
	}
	return collectUsers(ctx)
}

func isWeekday(value string) bool {
	switch value {
	case "Mon", "Tue", "Wed", "Thu", "Fri", "Sat", "Sun":
		return true
	default:
		return false
	}
}

func isLastPreamble(value string) bool {
	switch strings.ToLower(value) {
	case "wtmp", "reboot", "shutdown", "runlevel", "system", "crash", "still":
		return true
	default:
		return false
	}
}
