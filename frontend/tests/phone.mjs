// The entry for clients in the browser tests, instead of HAProxy: the program
// for clients behind /app and online banking behind /online. Everything else is
// the app of the clients in a browser. On a phone there is no such page.
import { createReadStream, existsSync } from 'node:fs';
import http from 'node:http';
import { extname, join, normalize } from 'node:path';

const folder = new URL('../apps/client-app/dist/web', import.meta.url).pathname;
const types = { '.html': 'text/html; charset=utf-8', '.js': 'text/javascript', '.json': 'application/json', '.ttf': 'font/ttf', '.png': 'image/png', '.ico': 'image/x-icon' };

http.createServer((request, answer) => {
  const online = /^\/online(\/|\?|$)/.test(request.url);
  if (online || request.url.startsWith('/app/')) {
    const further = http.request({ host: '127.0.0.1', port: online ? 3106 : 3104, path: request.url, method: request.method, headers: request.headers }, (got) => {
      answer.writeHead(got.statusCode, got.headers);
      got.pipe(answer);
    });
    further.on('error', () => answer.writeHead(502).end());
    request.pipe(further);
    return;
  }
  const path = normalize(decodeURIComponent(new URL(request.url, 'http://x').pathname));
  const file = join(folder, path === '/' ? 'index.html' : path);
  if (!file.startsWith(folder) || !existsSync(file)) { answer.writeHead(404).end(); return; }
  answer.writeHead(200, { 'Content-Type': types[extname(file)] ?? 'application/octet-stream' });
  createReadStream(file).pipe(answer);
}).listen(3105, '127.0.0.1');
