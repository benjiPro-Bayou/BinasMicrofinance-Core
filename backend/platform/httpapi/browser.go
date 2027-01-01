package httpapi

import "strings"

// Browser names the browser and the system in words. It is only a help for
// people; anybody can claim another one.
func Browser(agent string) string {
	find := func(list ...string) string {
		for n := 0; n < len(list); n += 2 {
			if strings.Contains(agent, list[n]) {
				return list[n+1]
			}
		}
		return ""
	}
	browser := find("Edg", "Edge", "OPR/", "Opera", "SamsungBrowser", "Samsung Internet", "Firefox", "Firefox", "Chrome", "Chrome", "Safari", "Safari")
	system := find("Android", "Android", "iPhone", "iPhone", "iPad", "iPad", "Windows", "Windows", "Mac OS", "Mac", "Linux", "Linux")
	switch {
	case browser == "" && system == "":
		return "Unknown browser"
	case system == "":
		return browser
	case browser == "":
		return system
	}
	return browser + " on " + system
}
