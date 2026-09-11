// Run `node web/serve-list-test.mjs`, open the printed URL, and use the regression
// button at desktop and 320px viewports. The fixture never calls a real backend.
import http from 'node:http';
import { readFile } from 'node:fs/promises';

http.createServer(async (request, response) => {
  const name = new URL(request.url, 'http://localhost').pathname.slice(1) || 'test-list.html';
  if (!/^[a-zA-Z0-9.-]+\.(html|js|css)$/.test(name)) {
    response.writeHead(404).end(); return;
  }
  try {
    const bytes = await readFile(new URL(name, import.meta.url));
    response.setHeader('Content-Type', name.endsWith('.js') ? 'text/javascript' : name.endsWith('.css') ? 'text/css' : 'text/html');
    response.end(bytes);
  } catch { response.writeHead(404).end(); }
}).listen(4175, '127.0.0.1', () => console.log('http://127.0.0.1:4175/test-list.html'));
