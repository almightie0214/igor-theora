package testdir

import (
	"encoding/json"
	"net/http"
	"testing"
)

// Upstream installs a local parent proxy for real srt sessions in this test.
func Upstream(t *testing.T, handler http.HandlerFunc) {
	t.Helper()
	url := Server(t, handler)
	t.Setenv("HTTP_PROXY", url)
	t.Setenv("HTTPS_PROXY", url)
	t.Setenv("NO_PROXY", "localhost,127.0.0.1")
}

// FetchHosts returns a Node program which concurrently requests /sample at each host through srt.
func FetchHosts(hosts ...string) string {
	list, _ := json.Marshal(hosts)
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
Promise.all(` + string(list) + `.map(get)).then(results => console.log(results.join('|')));`
}
