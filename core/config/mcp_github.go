package config

import (
	"net/url"
	"path"
	"regexp"
	"strings"
)

var companyMCP = regexp.MustCompile(`^copilot-api\.([a-z0-9-]+\.ghe\.com)$`)

// GitHub names the GitHub whose own MCP server this is, such as github.com, empty for any other server. Its address or its
// program tells: a person names servers as they like, and any server can offer tools of the same names.
func (s MCPServer) GitHub() string {
	if s.URL != "" {
		u, err := url.Parse(s.URL)
		if err != nil || u.Scheme != "https" {
			return ""
		}
		host := strings.ToLower(u.Host)
		if host == "api.githubcopilot.com" {
			return "github.com"
		}
		if company := companyMCP.FindStringSubmatch(host); company != nil {
			return company[1]
		}
		return ""
	}
	for _, arg := range s.Command {
		if strings.HasPrefix(path.Base(strings.ReplaceAll(arg, `\`, "/")), "github-mcp-server") {
			if u, err := url.Parse(s.Env["GITHUB_HOST"]); err == nil && u.Host != "" {
				return strings.ToLower(u.Host)
			}
			return "github.com"
		}
	}
	return ""
}
