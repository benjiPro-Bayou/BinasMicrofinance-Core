// The entry for clients in the browser tests, instead of HAProxy: the program
// for clients behind /app and online banking behind /online. Everything else is
// the app of the clients in a browser. On a phone there is no such page. The
// second door is the one of the field officers: the core behind /field, and
// their app in a browser.
import { createReadStream, existsSync } from 'node:fs';
import http from 'node:http';
import { extname, join, normalize } from 'node:path';

const types = { '.html': 'text/html; charset=utf-8', '.js': 'text/javascript', '.json': 'application/json', '.ttf': 'font/ttf', '.png': 'image/png', '.ico': 'image/x-icon' };

const door = (listen, app, behind) => http.createServer((request, answer) => {
  const folder = new URL(`../apps/${app}/dist/web`, import.meta.url).pathname;
  const port = behind(request.url);
  if (port) {
    const further = http.request({ host: '127.0.0.1', port, path: request.url, method: request.method, headers: request.headers }, (got) => {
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
}).listen(listen, '127.0.0.1');
door(3107, 'field-app', (url) => (url.startsWith('/field/') ? 3102 : 0));
door(3105, 'client-app', (url) => (/^\/online(\/|\?|$)/.test(url) ? 3106 : url.startsWith('/app/') ? 3104 : 0));
