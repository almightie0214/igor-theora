package main

import (
	"net"
	"net/http"
	"strings"
)

// The external origin is determined by the accepted Host, not the backend connection.
func pushOrigin(r *http.Request) string {
	origin := "https://" + strings.ToLower(r.Host)
	if pushOriginValid(origin) {
		return origin
	}
	return ""
}

func pushPath(path string) bool {
	switch path {
	case "/api/push", "/api/notices", "/settings/push/subscribe", "/settings/push/unsubscribe", "/settings/push/test":
		return true
	}
	return false
}

func pushRequestAllowed(r *http.Request) bool {
	origins, present := r.Header["Origin"]
	if !present {
		return true
	}
	if len(origins) != 1 {
		return false
	}
	if origin := pushOrigin(r); origin != "" {
		return origins[0] == origin
	}
	_, port, err := net.SplitHostPort(r.Host)
	return err == nil && (origins[0] == "http://127.0.0.1:"+port || origins[0] == "http://localhost:"+port)
}
