import { No } from '@binas/client-parts';
import { merge, type Clash, type Plain } from './merge';

/** waits: on this phone only. sent: the office has it. asked: the office has it, and somebody there says yes or no. refused, clash: the officer must look. */
export type State = 'waits' | 'sent' | 'asked' | 'refused' | 'clash';
export type Kind = 'collection' | 'visit' | 'client' | 'change' | 'note' | 'paper' | 'group' | 'meeting' | 'application' | 'opening' | 'contact';
export type Entry = {
  id: string; /** The request number: the office answers the same number once. */ number: string; kind: Kind; state: State; at: string;
  title: string; sub: string; method: 'PUT' | 'POST'; path: string; body: Plain;
  /** Pictures that go first. In the body stands `file:<key>` until the office gave its number. */
  files: { key: string; name: string; id?: string }[];
  /** The client whom it is about, and the new client who must be there first. */
  client?: string; needs?: string;
  money?: { amount: string; currency: string; receipt: string; counted: boolean };
  /** What the phone saw before the change, and where to read it again. */
  seen?: Plain; from?: string; clashes?: Clash[]; theirs?: Plain;
  error?: string; field?: string; done_at?: string;
  /** The request at the office, while somebody there looks at it. */
  request?: string;
};
export type Way = {
  /** Gives the request when a second person has to agree first. Throws No. */
  send: (e: Entry) => Promise<string | null>;
  upload: (key: string, name: string, number: string) => Promise<string>;
  /** Reads the record that changed: its version and the same fields as `seen`. */
  again: (e: Entry) => Promise<{ version: number; now: Plain }>;
  /** Whether the client is known at the office by now. */
  known: (client: string) => Promise<boolean>;
  keep: (e: Entry) => Promise<void>;
  newNumber: () => string;
};
/** These say nothing about the entry. It goes again later, with the same number. */
const LATER = ['no_connection', 'later', 'too_many_requests', 'not_readable', 'not_signed_in', 'signed_out', 'shut'];
const isLater = (code: string) => LATER.includes(code);

const filled = (v: unknown, ids: Record<string, string>): unknown => {
  if (typeof v === 'string') return v.startsWith('file:') ? ids[v] ?? v : v;
  if (Array.isArray(v)) return v.map((x) => filled(x, ids));
  return v && typeof v === 'object' ? Object.fromEntries(Object.entries(v).map(([k, x]) => [k, filled(x, ids)])) : v;
};
export const sameShape = (e: Entry, now: Plain): Plain => (e.kind === 'meeting' ? { members: Object.entries(now).map(([id, came]) => ({ id, came })) } : now);
const shape = (e: Entry): Plain => {
  const { version: _, ...rest } = e.body;
  // What the office only shows in part, and the officer left alone, is not a change.
  if (e.kind === 'change') return Object.fromEntries(Object.entries({ ...rest, ...Object.fromEntries(HIDDEN.map((k) => [k, rest[k] ?? e.seen?.[k]])) }).filter(([, v]) => v !== undefined));
  return e.kind === 'meeting' ? Object.fromEntries((rest.members as { id: string; came: string }[]).map((m) => [m.id, m.came])) : rest;
};
/** The office shows the phone number and the email of a client only in part, such as f•••@example.com. It is enough to see that somebody changed them. It is never sent back. */
const HIDDEN = ['mobile', 'email'];
const withoutHidden = (body: Plain): Plain => Object.fromEntries(Object.entries(body).filter(([k, v]) => !(HIDDEN.includes(k) && typeof v === 'string' && v.includes('•'))));

/** Sends what waits, one after another and in the order in which it was written. Each step is kept before the next one begins. */
export async function sendAll(list: () => Entry[], way: Way): Promise<'done' | 'stopped'> {
  for (const { id } of list().filter((e) => e.state === 'waits')) {
    let e = list().find((x) => x.id === id);
    if (!e || e.state !== 'waits') continue;
    const change = async (c: Partial<Entry>) => { e = { ...e!, ...c }; await way.keep(e); };
    try {
      if (e.needs) {
        const first = list().find((x) => x.id === e!.needs);
        if (first && (first.state === 'refused' || first.state === 'waits' || first.state === 'clash')) continue;
        if (!await way.known(e.client ?? '')) continue;
      }
      for (const f of e.files) {
        if (f.id) continue;
        const given = await way.upload(f.key, f.name, f.key);
        await change({ files: e.files.map((x) => (x.key === f.key ? { ...x, id: given } : x)) });
      }
      const ids = Object.fromEntries(e.files.map((f) => [`file:${f.key}`, f.id ?? '']));
      for (let tries = 0; ; tries++) {
        try {
          const request = await way.send({ ...e, body: withoutHidden(filled(e.body, ids) as Plain) });
          await change({ state: request ? 'asked' : 'sent', request: request ?? undefined, done_at: new Date().toISOString(), error: undefined, clashes: undefined });
          break;
        } catch (no) {
          if (!(no instanceof No) || no.code !== 'changed_meanwhile' || !e.seen || tries > 2) throw no;
          const { version, now } = await way.again(e);
          const { merged, clashes } = merge(e.seen, shape(e), now);
          // Another body is another request, so it gets a number of its own.
          if (clashes.length) { await change({ state: 'clash', clashes, theirs: merged, seen: now, body: { ...sameShape(e, merged), version }, number: way.newNumber() }); break; }
          await change({ body: { ...sameShape(e, merged), version }, seen: now, number: way.newNumber() });
        }
      }
    } catch (no) {
      const code = no instanceof No ? no.code : 'later';
      if (isLater(code)) return 'stopped';
      await change({ state: 'refused', error: code, field: (no as { field?: string }).field });
    }
  }
  return 'done';
}
