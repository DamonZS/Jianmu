package sessions

import "strings"

func devinModelEffort(id string) (string, string) {
	rest, tier := id, ""
	for _, suffix := range []string{"-fast", "_fast", "-priority", "_priority"} {
		if strings.HasSuffix(strings.ToLower(rest), suffix) {
			rest, tier = rest[:len(rest)-len(suffix)], rest[len(rest)-len(suffix):]
			break
		}
	}
	for _, level := range []string{"none", "xhigh", "minimal", "min", "low", "medium", "high", "max"} {
		for _, separator := range []string{"-", "_"} {
			if strings.HasSuffix(strings.ToLower(rest), separator+level) {
				effort := level
				if effort == "min" {
					effort = "minimal"
				}
				return rest[:len(rest)-len(level)-1] + tier, effort
			}
		}
	}
	return id, ""
}
