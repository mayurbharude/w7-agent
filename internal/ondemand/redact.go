package ondemand

import "regexp"

var (
	credentialValuePattern = regexp.MustCompile(`(?i)(--password=|--pass=|password=|passwd=|token=|secret=|api_key=|apikey=)([^\s,;]+)`)
	shortPasswordPattern   = regexp.MustCompile(`(?i)(^|[[:space:]])(-p)([^\s,;]+)`)
	bearerTokenPattern     = regexp.MustCompile(`(?i)(authorization:\s*bearer\s+)([^\s,;]+)`)
)

func redact(s string) string {
	s = bearerTokenPattern.ReplaceAllString(s, "${1}***")
	s = credentialValuePattern.ReplaceAllString(s, "${1}***")
	return shortPasswordPattern.ReplaceAllString(s, "${1}${2}***")
}
