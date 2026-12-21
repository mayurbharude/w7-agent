package ondemand

import "strings"

type Service struct {
	Name        string `json:"name"`
	Load        string `json:"load"`
	Active      string `json:"active"`
	Sub         string `json:"sub"`
	Description string `json:"description"`
}

func parseServices(raw string) []Service {
	var services []Service
	for _, line := range strings.Split(raw, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 4 {
			continue
		}
		service := Service{
			Name:   fields[0],
			Load:   fields[1],
			Active: fields[2],
			Sub:    fields[3],
		}
		if len(fields) > 4 {
			service.Description = strings.Join(fields[4:], " ")
		}
		services = append(services, service)
		if len(services) == 500 {
			break
		}
	}
	return services
}
