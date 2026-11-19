import { request } from 'node:http';
import type { IncomingMessage, ServerResponse } from 'node:http';
import type { Plugin, ViteDevServer } from 'vite';

export const loopback = '127.0.0.1';
export const fixturePort = 4174;

function servesFixture(req: IncomingMessage): boolean {
  const path = (req.url ?? '/').split('?')[0];
  if (req.method !== 'GET') return true;
  // /usage is both a plain-text read and an app document navigation.
  if (path === '/usage') {
    return !req.headers.accept?.split(',').some(value => value.split(';')[0].trim().toLowerCase() === 'text/html');
  }
  if (/^\/(?:api|static|log|status|usage)(?:\/|$)/.test(path)) return true;
  return /^\/(?:events|run|visual|manifest\.webmanifest|push-worker\.js|icon-\d+\.png|favicon\.ico)$/.test(path);
}

function forward(req: IncomingMessage, res: ServerResponse, port: number) {
  const browserHost = req.headers.host;
  const frontPort = req.socket.localPort;
  if (browserHost !== `${loopback}:${frontPort}` && browserHost !== `localhost:${frontPort}`) {
    res.writeHead(403).end('Forbidden host');
    return;
  }
  const host = `${loopback}:${port}`;
  const headers = { ...req.headers, host };
  // Foreign Origin must reach the fixture's own request checks unchanged.
  if (headers.origin === `http://${browserHost}`) headers.origin = `http://${host}`;
  const upstream = request({ host: loopback, port, path: req.url, method: req.method, headers }, reply => {
    res.writeHead(reply.statusCode ?? 502, reply.headers);
    reply.on('error', error => res.destroy(error));
    reply.pipe(res);
  });
  res.once('close', () => upstream.destroy());
  upstream.on('error', error => {
    if (res.headersSent) res.destroy(error);
    else res.writeHead(502, { 'Content-Type': 'text/plain; charset=utf-8' }).end(`Fixture ${host}: ${error.message}`);
  });
  req.pipe(upstream);
}

export function fixtureProxy(port: number): Plugin {
  const install = ({ middlewares }: Pick<ViteDevServer, 'middlewares'>) => {
    middlewares.use((req, res, next) => {
      if (servesFixture(req)) forward(req, res, port);
      else next();
    });
  };
  return { name: 'theora-fixture', configureServer: install, configurePreviewServer: install };
}
