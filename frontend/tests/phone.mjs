// The apps of the clients and of the loan officers, each in a browser. On a
// phone there is no such page. In the browser tests it stands in place of
// HAProxy, and deploy/docker/phones.Dockerfile puts it into the test copy for
// trying by hand. Behind the first door are the program for clients and online
// banking, behind the second one the core for the field app.
import { createReadStream, existsSync } from 'node:fs';
import http from 'node:http';
import { extname, join, normalize } from 'node:path';

const types = { '.html': 'text/html; charset=utf-8', '.js': 'text/javascript', '.json': 'application/json', '.ttf': 'font/ttf', '.png': 'image/png', '.ico': 'image/x-icon' };
// Where the programs are, and the name under which the institution knows them.
const { CLIENTS = '127.0.0.1:3104', ONLINE = '127.0.0.1:3106', CORE = '127.0.0.1:3102', NAME, LISTEN = '127.0.0.1' } = process.env;

const door = (listen, app, behind) => http.createServer((request, answer) => {
  const folder = new URL(`../apps/${app}/dist/web`, import.meta.url).pathname;
  const program = behind(request.url);
  if (program) {
    const [host, port] = program.split(':');
    const headers = { ...request.headers };
    if (NAME) { headers.host = NAME; delete headers.origin; }
    const further = http.request({ host, port, path: request.url, method: request.method, headers }, (got) => {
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
}).listen(listen, LISTEN);
door(3107, 'field-app', (url) => (url.startsWith('/field/') ? CORE : ''));
door(3105, 'client-app', (url) => (/^\/online(\/|\?|$)/.test(url) ? ONLINE : url.startsWith('/app/') ? CLIENTS : ''));
