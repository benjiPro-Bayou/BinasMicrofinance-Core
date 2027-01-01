'use client';

import { useEffect, useState } from 'react';
import { aboutName, abouts, complaintState, dayText, momentText, newId, type About, type Branch, type Complaint, type Inbox, type Input, type Survey, type Surveys as Asked, type Ways } from '@binas/client-parts';
import { t } from '@binas/languages';
import { Button, Card, CheckField, Chip, Note, SearchBox, SelectField, Table, TextArea } from '@binas/ui-web';
import { Box, empty, Failed, Form, handed, loaded, Page, Pairs, Send, State, useMine, useWork } from '../shared/kit';
import { mine } from '../shared/state';

const useBranches = () => useMine<{ items: Branch[] }>('/branches');
const phoneLink = (phone: string) => `tel:${phone.replace(/[^\d+]/g, '')}`;

export function Help() {
  const list = useMine<{ items: Complaint[] }>('/complaints');
  const own = useBranches().data?.items.find((b) => b.own);
  const [open, setOpen] = useState('');
  const c = list.data?.items.find((x) => x.id === open);
  return (
    <Page title={t('Help')}>
      <Note tone="wait">{t('You lost your phone, or somebody knows your password? Call us at once. We never ask for your PIN, your password or a code.')}</Note>
      {own?.phone && <p>{t('Call my branch')}: {own.name}, <a href={phoneLink(own.phone)}>{own.phone}</a></p>}
      <div className="beside">
        <Write done={async (id) => { await list.again(); setOpen(id); }} />
        <div className="stack">
          {c && (
            <section className="card" aria-label={t('Report {number}', { number: c.number })}>
              <div className="card-head"><h2>{t('Report {number}', { number: c.number })}</h2><State of={complaintState(c)} /></div>
              {c.answer ? <><h3>{t('Our answer')}</h3><p>{c.answer}</p>{c.money_back && <Note>{t('You got {amount} back.', { amount: c.money_back })}</Note>}<p className="soft">{t('You do not agree? Your branch tells you who else can look at it.')}</p></> : <Note>{t('You get an answer until {when}.', { when: dayText(c.due_on) })}</Note>}
              <Pairs rows={[[t('About'), aboutName(c.about)], [t('Sent'), momentText(c.taken_at)], !!c.answered_on && [t('Answered on'), dayText(c.answered_on)], [t('Your words'), c.said]]} />
              <p><Button onClick={() => setOpen('')}>{t('Close')}</Button></p>
            </section>
          )}
          <Card title={t('Often asked')}>{[
            [t('I sent money to the wrong person.'), t('Report it here at once with the day and the amount. We ask the other person or bank to give it back. We cannot take it back alone.')],
            [t('Why does a payment ask for a code each time?'), t('So nobody else can pay with your money, also when this page stays open. Money between your own accounts needs no code.')],
            [t('My name or address is wrong.'), t('Open "My data" and tell us how it is right. A new mobile number needs a visit at a branch with your ID.')],
          ].map(([question, answer]) => <details key={question}><summary>{question}</summary><p>{answer}</p></details>)}</Card>
        </div>
      </div>
      {loaded(list, ({ items }) => <Table label={t('My reports')} rows={items} rowKey={(x) => x.id} empty={t('You have reported nothing.')} columns={[{ name: t('Number'), cell: (x) => <button type="button" className="text-button" onClick={() => setOpen(x.id)}>{x.number}</button> }, { name: t('About'), cell: (x) => aboutName(x.about) }, { name: t('Sent'), cell: (x) => dayText(x.taken_at) }, { name: t('State'), cell: (x) => <State of={complaintState(x)} /> }]} />)}
    </Page>
  );
}
function Write({ done }: { done: (id: string) => Promise<void> }) {
  const [id, setId] = useState(newId);
  const [first] = useState(() => handed.about ?? '');
  const [f, setF] = useState({ about: (first ? 'payment' : 'other') as About, said: first, call: false });
  const w = useWork();
  useEffect(() => { handed.about = undefined; }, []);
  return (
    <Card title={t('Report a problem')}>
      <Form label={t('Report a problem')} onSend={() => { if (f.said.trim().length >= 5) void w.run(async () => { await mine('POST', '/complaints', { id, about: f.about, said: f.said.trim(), call: f.call || undefined } satisfies Input['complaint']); await done(id); setId(newId()); setF({ about: 'other', said: '', call: false }); }); }}>
        <SelectField label={t('What is it about?')} required value={f.about} options={abouts().map((x) => ({ value: x.id, name: x.label }))} onChange={(e) => setF({ ...f, about: e.target.value as About })} />
        <TextArea label={t('What happened?')} required rows={5} maxLength={1000} value={f.said} hint={t('Write the day and the amount when it is about a payment. Never write your PIN.')} onChange={(e) => setF({ ...f, said: e.target.value })} />
        <CheckField label={t('Somebody should call me')} checked={f.call} onChange={(e) => setF({ ...f, call: e.target.checked })} />
        {f.about === 'person' && <Note>{t('Somebody else than this person reads it.')}</Note>}
        <Failed text={w.error} />
        <Send label={t('Send')} busy={w.busy} off={f.said.trim().length < 5} />
      </Form>
    </Card>
  );
}

export function Branches() {
  const branches = useBranches();
  const [find, setFind] = useState('');
  const word = find.trim().toLowerCase();
  return (
    <Page title={t('Branches')}>
      <div className="narrow"><SearchBox label={t('Name or place')} value={find} onChange={setFind} /></div>
      {loaded(branches, ({ items }) => {
        const found = items.filter((b) => !word || `${b.name} ${b.place ?? ''}`.toLowerCase().includes(word)).sort((a, b) => Number(b.own) - Number(a.own));
        return found.length ? (
          <>
            <div className="branches">{found.slice(0, 30).map((b) => (
              <section key={b.name} className="card" aria-label={b.name}>
                <div className="card-head"><h2>{b.name}</h2>{b.own && <Chip>{t('My branch')}</Chip>}</div>
                {b.place && <p>{b.place}</p>}
                <Pairs rows={b.services.map((s) => [s.name, s.open ? (s.opens && s.closes ? `${s.opens} – ${s.closes}` : t('Open')) : t('Closed')])} />
                <p className="row">{b.phone && <a href={phoneLink(b.phone)}>{b.phone}</a>}{b.latitude && b.longitude && <a target="_blank" rel="noopener noreferrer" href={`https://www.openstreetmap.org/?mlat=${b.latitude}&mlon=${b.longitude}#map=17/${b.latitude}/${b.longitude}`}>{t('Show on a map')}</a>}</p>
              </section>
            ))}</div>
            {found.length > 30 && empty(t('Write a name to see others.'))}
          </>
        ) : empty(t('No branch has this name.'));
      })}
    </Page>
  );
}

/** Every message for this client can be read again here, whatever way it took. */
export function Messages() {
  const box = useMine<Inbox>('/inbox');
  const [older, setOlder] = useState<{ items: Inbox['items']; next?: string }>();
  const w = useWork();
  const top = box.data?.items[0]?.id;
  const unread = box.data?.unread;
  // What was new stays marked while the page is open.
  const [fresh, setFresh] = useState<string[]>([]);
  useEffect(() => {
    if (!top || !unread) return;
    setFresh((now) => [...now, ...box.data!.items.filter((m) => !m.read).map((m) => m.id)]);
    void mine('POST', '/inbox/read', { until: top }).catch(() => {});
  }, [top, unread]); // eslint-disable-line react-hooks/exhaustive-deps
  const next = older ? older.next : box.data?.next;
  return (
    <Page title={t('Messages')}>
      <div className="beside">
        <section className="card" aria-label={t('Messages')}>
          {loaded(box, (d) => {
            const seen = new Set<string>();
            const items = [...d.items, ...(older?.items ?? [])].filter((m) => !seen.has(m.id) && seen.add(m.id));
            return items.length ? <ul className="messages">{items.map((m) => <li key={m.id}><strong>{m.title}</strong> {(!m.read || fresh.includes(m.id)) && <Chip>{t('New')}</Chip>}<p>{m.text}</p><small className="soft">{momentText(m.at)}</small></li>)}</ul> : empty(t('There are no messages yet.'));
          })}
          <Failed text={w.error} />
          {next && <p><Button disabled={w.busy} onClick={() => w.run(async () => { const got = await mine<Inbox>('GET', `/inbox?cursor=${encodeURIComponent(next)}`); setOlder({ items: [...(older?.items ?? []), ...got.items], next: got.next }); })}>{w.busy ? t('One moment') : t('Show older messages')}</Button></p>}
        </section>
        <HowTheyCome />
      </div>
    </Page>
  );
}
function HowTheyCome() {
  const ways = useMine<Ways>('/ways');
  const [now, setNow] = useState<Ways>();
  const w = useWork();
  const save = (next: Ways, before: Ways) => { setNow(next); void w.run(async () => { try { await mine('PUT', '/ways', next); } catch (e) { setNow(before); throw e; } }); };
  return (
    <Card title={t('How messages come')}>
      {loaded(ways, (kept) => { const c = now ?? kept; return <div className="stack"><p>{t('Here and in the app you can always read each message again.')}</p><CheckField label={t('SMS')} checked={c.sms} disabled={w.busy} onChange={(e) => save({ ...c, sms: e.target.checked }, c)} /><CheckField label={t('Email')} checked={c.email} disabled={w.busy} onChange={(e) => save({ ...c, email: e.target.checked }, c)} /></div>; })}
      <Failed text={w.error} />
      <p className="soft">{t('Codes and messages about your safety always come by SMS, also when it is off here.')}</p>
    </Card>
  );
}

/** What the institution wants to know from its clients. Nobody has to answer. */
export function Surveys() {
  const list = useMine<Asked>('/surveys');
  const [open, setOpen] = useState<Survey>();
  const [thanks, setThanks] = useState(false);
  return (
    <Page title={t('Questions to you')}>
      <p>{t('Your answers help us to do better. You do not have to answer, and it changes nothing for your accounts.')}</p>
      {thanks && <Note tone="good">{t('Thank you. Your answers are with us.')}</Note>}
      {loaded(list, ({ items }) => (items.length ? items.map((s) => <section key={s.id} className="card narrow" aria-label={s.name}><h2>{s.name}</h2>{s.text && <p>{s.text}</p>}<p><Button look="main" onClick={() => { setThanks(false); setOpen(s); }}>{t('Answer {n} questions', { n: s.questions.length })}</Button></p></section>) : empty(t('There is nothing to answer now.'))))}
      {open && <Answer of={open} onClose={() => setOpen(undefined)} done={async () => { setOpen(undefined); setThanks(true); await list.again(); }} />}
    </Page>
  );
}
function Answer({ of: s, done, onClose }: { of: Survey; done: () => Promise<void>; onClose: () => void }) {
  const [id] = useState(newId);
  const [answers, setAnswers] = useState<(number | undefined)[]>(() => s.questions.map(() => undefined));
  const w = useWork();
  const all = answers.filter((x): x is number => x !== undefined);
  return (
    <Box title={s.name} onClose={onClose}>
      <Form label={s.name} onSend={() => { if (all.length === s.questions.length) void w.run(async () => { await mine('POST', `/surveys/${s.id}`, { id, version: s.version, answers: all } satisfies Input['survey']); await done(); }); }}>
        {s.questions.map((q, n) => <fieldset key={n} className="stack"><legend>{q.question}</legend>{q.answers.map((a, i) => <label key={i} className="check"><input type="radio" name={`q${n}`} checked={answers[n] === i} onChange={() => setAnswers(answers.map((x, y) => (y === n ? i : x)))} /><span>{a}</span></label>)}</fieldset>)}
        <Failed text={w.error} />
        <Send label={t('Send')} busy={w.busy} off={all.length < s.questions.length} />
      </Form>
    </Box>
  );
}
