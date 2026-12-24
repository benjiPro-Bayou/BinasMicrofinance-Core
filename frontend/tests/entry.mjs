// The entry for the browser tests, instead of HAProxy: one address, /v1 goes to
// the core, /branch to the branch portal and everything else to the office portal.
import http from 'node:http';

const onward = (request) => ({
  host: '127.0.0.1', port: request.url.startsWith('/v1/') ? 3102 : /^\/branch(\/|\?|$)/.test(request.url) ? 3103 : 3100, path: request.url, method: request.method, headers: request.headers,
});

const entry = http.createServer((request, answer) => {
  const further = http.request(onward(request), (got) => {
    answer.writeHead(got.statusCode, got.headers);
    got.pipe(answer);
  });
  further.on('error', () => answer.writeHead(502).end());
  request.pipe(further);
});
// The connection for live updates.
entry.on('upgrade', (request, socket) => {
  const further = http.request(onward(request));
  further.on('response', () => socket.destroy()).on('error', () => socket.destroy());
  further.on('upgrade', (got, other, first) => {
    const lines = Object.entries(got.headers).map(([name, value]) => `${name}: ${value}`);
    socket.write(`HTTP/1.1 101 Switching Protocols\r\n${lines.join('\r\n')}\r\n\r\n`);
    other.write(first);
    socket.on('error', () => other.destroy()).pipe(other);
    other.on('error', () => socket.destroy()).pipe(socket);
  });
  further.end();
});
entry.listen(3101, '127.0.0.1');
