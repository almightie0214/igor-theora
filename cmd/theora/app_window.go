package main

import "net/url"

func appWindowTarget(uri string) (inside, external bool) {
	u, err := url.Parse(uri)
	if err != nil {
		return false, false
	}
	inside = u.Scheme == "http" && u.Host == "127.0.0.1:7470"
	return inside, !inside && (u.Scheme == "http" || u.Scheme == "https")
}
