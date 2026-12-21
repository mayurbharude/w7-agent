package ondemand

import (
	"strings"
)

const maxAuthEvents = 500

type AuthEvent struct {
	Time   string `json:"time"`
	User   string `json:"user"`
	IP     string `json:"ip"`
	Result string `json:"result"`
	Method string `json:"method"`
}

func parseAuthEvents(lines []string) []AuthEvent {
	var events []AuthEvent
	for i := len(lines) - 1; i >= 0; i-- {
		event, ok := parseAuthEvent(lines[i])
		if !ok {
			continue
		}
		events = append(events, event)
		if len(events) == maxAuthEvents {
			break
		}
	}
	return events
}

func parseAuthEvent(line string) (AuthEvent, bool) {
	fields := strings.Fields(line)
	if len(fields) < 6 {
		return AuthEvent{}, false
	}
	sshdAt := -1
	for i, field := range fields {
		if strings.HasPrefix(field, "sshd[") && strings.HasSuffix(field, "]:") {
			sshdAt = i
			break
		}
	}
	if sshdAt < 0 || sshdAt+1 >= len(fields) {
		return AuthEvent{}, false
	}
	message := strings.Join(fields[sshdAt+1:], " ")
	event := AuthEvent{Time: strings.Join(fields[:3], " ")}

	switch {
	case strings.HasPrefix(message, "Failed password for "):
		event.Result = "failed"
		event.Method = "password"
		details := strings.TrimPrefix(message, "Failed password for ")
		if strings.HasPrefix(details, "invalid user ") {
			details = strings.TrimPrefix(details, "invalid user ")
		}
		user, ip, ok := authUserAndIP(details)
		if !ok {
			return AuthEvent{}, false
		}
		event.User, event.IP = user, ip
	case strings.HasPrefix(message, "Invalid user "):
		event.Result = "invalid_user"
		details := strings.TrimPrefix(message, "Invalid user ")
		user, ip, ok := authUserAndIP(details)
		if !ok {
			return AuthEvent{}, false
		}
		event.User, event.IP = user, ip
	case strings.HasPrefix(message, "Accepted "):
		event.Result = "accepted"
		details := strings.TrimPrefix(message, "Accepted ")
		methodEnd := strings.Index(details, " for ")
		if methodEnd <= 0 {
			return AuthEvent{}, false
		}
		event.Method = details[:methodEnd]
		user, ip, ok := authUserAndIP(details[methodEnd+len(" for "):])
		if !ok {
			return AuthEvent{}, false
		}
		event.User, event.IP = user, ip
	default:
		return AuthEvent{}, false
	}
	return event, true
}

func authUserAndIP(details string) (string, string, bool) {
	from := strings.LastIndex(details, " from ")
	if from <= 0 {
		return "", "", false
	}
	user := strings.TrimSpace(details[:from])
	rest := strings.Fields(details[from+len(" from "):])
	if user == "" || len(rest) == 0 {
		return "", "", false
	}
	return user, rest[0], true
}
