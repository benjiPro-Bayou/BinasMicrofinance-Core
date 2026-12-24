// The entry for the browser tests, instead of HAProxy: one address, /v1 goes to
// the core and everything else to the portal.
import http from 'node:http';

http.createServer((request, answer) => {
  const port = request.url.startsWith('/v1/') ? 3102 : 3100;
  const further = http.request({ host: '127.0.0.1', port, path: request.url, method: request.method, headers: request.headers }, (got) => {
    answer.writeHead(got.statusCode, got.headers);
    got.pipe(answer);
  });
  further.on('error', () => answer.writeHead(502).end());
  request.pipe(further);
}).listen(3101, '127.0.0.1');
