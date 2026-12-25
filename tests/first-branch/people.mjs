// People who sign in and work through the same doors as the screens do.
import { randomBytes } from 'node:crypto';

export const at = process.env.BINAS_AT ?? 'http://localhost:8080';

export function newID() {
  const b = randomBytes(16);
  b.writeUIntBE(Date.now(), 0, 6);
  b[6] = (b[6] & 0x0f) | 0x70;
  b[8] = (b[8] & 0x3f) | 0x80;
  return b.toString('hex').replace(/^(.{8})(.{4})(.{4})(.{4})/, '$1-$2-$3-$4-');
}

const pause = (ms) => new Promise((done) => setTimeout(done, ms));

export class Person {
  constructor(username, password) {
    Object.assign(this, { username, password, cookies: new Map() });
  }

  // says is who looks at what this person asks for, the first who may.
  checkedBy(...others) {
    this.others = others;
    return this;
  }

  async send(method, path, body, type = 'application/json') {
    const headers = { 'Request-Number': newID(), Cookie: [...this.cookies].map(([k, v]) => `${k}=${v}`).join('; ') };
    if (body !== undefined) headers['Content-Type'] = type;
    const content = body === undefined || typeof body === 'string' || Buffer.isBuffer(body) ? body : JSON.stringify(body);
    // The same request number twice changes nothing twice.
    for (let turn = 1; ; turn++) {
      let answer;
      try {
        answer = await fetch(`${at}/v1${path}`, { method, headers, body: content });
      } catch (lost) {
        if (turn === 5) throw lost;
      }
      if (answer && (![429, 502, 503, 504].includes(answer.status) || turn === 5)) {
        for (const cookie of answer.headers.getSetCookie()) {
          const [, name, value] = cookie.match(/^([^=]+)=([^;]*)/);
          this.cookies.set(name, value);
        }
        const text = await answer.text();
        let said = text;
        try {
          said = JSON.parse(text);
        } catch {
          // a file
        }
        return { status: answer.status, said };
      }
      await pause(turn * 1000);
    }
  }

  async signIn() {
    this.cookies.clear();
    const first = await this.send('POST', '/sign-in', { username: this.username, password: this.password });
    if (first.status !== 200 || !first.said.test_code) throw new Error(`${this.username} cannot sign in: ${JSON.stringify(first)}`);
    const second = await this.send('POST', '/sign-in/code', { code: first.said.test_code });
    if (second.status !== 200) throw new Error(`${this.username}: ${JSON.stringify(second)}`);
    return this;
  }

  // begins is the first day of somebody: a password, and codes for a lost phone.
  async begins(code) {
    const done = await this.send('POST', '/password/new', { username: this.username, code, password: this.password });
    if (done.status !== 200) throw new Error(`${this.username}, first password: ${JSON.stringify(done)}`);
    await this.signIn();
    await this.send('POST', '/me/recovery-codes', {});
    this.id = (await this.read('/me')).id;
    return this;
  }

  async asks(method, path, body, type) {
    let answer = await this.send(method, path, body, type);
    if (answer.status === 401) {
      await this.signIn();
      answer = await this.send(method, path, body, type);
    }
    return answer;
  }

  async read(path) {
    const { status, said } = await this.asks('GET', path);
    if (status !== 200) throw new Error(`${this.username} GET ${path}: ${status} ${JSON.stringify(said)}`);
    return said;
  }

  async all(path) {
    const items = [];
    for (let next = ''; next !== undefined; ) {
      const page = await this.read(path + (next && `${path.includes('?') ? '&' : '?'}cursor=${encodeURIComponent(next)}`));
      items.push(...page.items);
      next = page.next;
    }
    return items;
  }

  // changes something, and somebody else says yes where the rules ask for it.
  async changes(method, path, body) {
    const { status, said } = await this.asks(method, path, body);
    if (status === 200) return said;
    if (status !== 202) throw new Error(`${this.username} ${method} ${path}: ${status} ${JSON.stringify(said)}\n${JSON.stringify(body)?.slice(0, 1500)}`);
    const refused = [];
    for (const other of this.others ?? []) {
      const answer = await other.asks('POST', `/requests/${said.request_id}/answer`, { answer: 'approve' });
      if (answer.status === 200 && answer.said.state === 'approved') return answer.said;
      refused.push(`${other.username}: ${answer.status} ${JSON.stringify(answer.said)}`);
    }
    throw new Error(`nobody said yes to ${method} ${path} of ${this.username}\n${refused.join('\n')}\n${JSON.stringify(body)?.slice(0, 1500)}`);
  }

  put(path, body) {
    return this.changes('PUT', path, body);
  }

  does(path, body) {
    return this.changes('POST', path, body);
  }

  async upload(path, name, content) {
    const { status, said } = await this.asks('POST', `${path}?name=${encodeURIComponent(name)}`, content, 'application/octet-stream');
    if (status !== 200) throw new Error(`${this.username} ${name}: ${status} ${JSON.stringify(said)}`);
    return said;
  }
}

export async function until(what, seconds, ready) {
  for (const end = Date.now() + seconds * 1000; Date.now() < end; await pause(400)) {
    const got = await ready();
    if (got) return got;
  }
  throw new Error(`after ${seconds} seconds still not: ${what}`);
}
