package testdir

import (
	"encoding/json"
	"net/http"
	"testing"
)

// Upstream returns the environment for a local parent proxy for real srt sessions in this test.
func Upstream(t *testing.T, handler http.HandlerFunc) []string {
	t.Helper()
	url := Server(t, handler)
	return []string{"HTTP_PROXY=" + url, "HTTPS_PROXY=" + url, "NO_PROXY=localhost,127.0.0.1"}
}

// FetchHosts returns a Node program which requests /sample concurrently within each host group through srt.
func FetchHosts(groups ...[]string) string {
	list, _ := json.Marshal(groups)
	return `const http = require('node:http');
const proxy = new URL(process.env.HTTP_PROXY || process.env.http_proxy);
function get(host) {
  const credentials = decodeURIComponent(proxy.username) + ':' + decodeURIComponent(proxy.password);
  const headers = { host, 'Proxy-Authorization': 'Basic ' + Buffer.from(credentials).toString('base64') };
  const options = { hostname: proxy.hostname, port: proxy.port, path: 'http://' + host + '/sample', headers };
  return new Promise((resolve, reject) => {
    http.get(options, res => {
      let body = '';
      res.on('data', chunk => body += chunk);
      res.on('end', () => resolve(res.statusCode === 200 ? body : String(res.statusCode)));
    }).on('error', reject);
  });
}
async function main() {
  const results = [];
  for (const group of ` + string(list) + `) results.push(...await Promise.all(group.map(get)));
  console.log(results.join('|'));
}
main();`
}
