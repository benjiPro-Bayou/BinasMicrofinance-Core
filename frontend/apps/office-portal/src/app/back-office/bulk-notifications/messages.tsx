'use client';

import { useEffect, useState } from 'react';
import { Button, Card, Chip, Details, Fields, Figures, FindField, Note, SelectField, Table, TextField, type Choice, type Tone } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { amount } from '@binas/staff-web/amounts';
import { clientsOf, findGroups, officeOf } from '@binas/staff-web/clients/find';
import { core } from '@binas/staff-web/core';
import { corrected, keyAfter } from '@binas/staff-web/correcting';
import { findOffices, useForm, useFresh, useLoad, useSaving } from '@binas/staff-web/data';
import { useRights } from '@binas/staff-web/me';
import { newId } from '@binas/staff-web/new-id';
import { Form, fullTime, Went } from '@binas/staff-web/parts';
import { reasonText } from '../../../shared/messages';
import { count, purposes, Results, wayNames, Ways, Words, written, type Languages, type Text, type Way } from './words';

type Message = Schemas['BulkMessage'];
type Content = Schemas['BulkContent'];
const [send, hold, resume, test] = ['bulk.message.send', 'bulk.message.stop', 'bulk.message.resume', 'bulk.message.test'];
const states: Record<Message['state'], [tone: Tone, name: string]> = { waiting: ['wait', 'Waits for its time'], sending: ['info', 'Goes out'], paused: ['wait', 'Paused'], stopped: ['bad', 'Stopped'], done: ['good', 'Done'] };
const State = ({ of: m }: { of: Message }) => <><Chip tone={states[m.state][0]}>{states[m.state][1]}</Chip>{m.reason && <small> {m.reason}</small>}{m.waits && <small> Request {m.waits.number} waits</small>}</>;
const who = (m: Message) => (m.content.to === 'everyone' ? 'All clients' : (m.content.to === 'offices' ? m.office_names : m.group_names)?.join(', '));

/** A moment as the field for a date and a time wants it. One that is over begins empty. */
const localTime = (at?: string) => {
  const moment = new Date(at ?? 0);
  return moment.getTime() > Date.now() ? new Date(moment.getTime() - moment.getTimezoneOffset() * 60_000).toISOString().slice(0, 16) : '';
};

export function Messages() {
  const { makes } = useRights();
  const list = useLoad('bulk messages', (signal) => core.GET('/bulk-messages', { signal }));
  useFresh(list.again);
  const sent = corrected(send);
  const [chosen, setChosen] = useState<string | undefined>(() => sent && keyAfter(sent.address, 'bulk-messages'));
  const [shown, setShown] = useState<string>();
  const { again } = list;
  // What became of a message is counted some seconds after the last one left.
  const moving = list.data?.items.some((m) => m.state === 'sending' || m.state === 'waiting' || (m.state === 'done' && (!m.results.length || m.results.some((r) => r.waiting > 0))));
  useEffect(() => {
    if (!moving) return;
    const look = setInterval(again, 5000);
    return () => clearInterval(look);
  }, [moving, again]);
  const close = () => { setChosen(undefined); list.again(); };
  const of = list.data?.items.find((m) => m.id === shown);
  return (
    <>
      {makes(send) && !chosen && <div className="row"><Button look="main" onClick={() => { setShown(undefined); setChosen('new'); }}>Write a message</Button></div>}
      {chosen && list.data && <Write key={chosen} id={chosen} languages={list.data.languages} close={close} />}
      {of && !chosen && <One key={of.id} of={of} languages={list.data!.languages} again={list.again} close={() => setShown(undefined)} />}
      <Table label="Messages to many clients" rows={list.data?.items} rowKey={(m) => m.id} problem={list.problem?.text} empty="No message to many clients yet." columns={[
        { name: 'Message', cell: (m) => <>{m.content.name}<small> {fullTime(m.start_at)}</small></> },
        { name: 'To', cell: who },
        { name: 'Ways', cell: (m) => ['app' as const, ...m.content.ways].map((w) => wayNames[w]).join(', ') },
        { name: 'Reached', right: true, cell: (m) => `${count(m.reached)} of ${count(m.people)}` },
        { name: 'SMS cost at most', right: true, cell: (m) => `${m.currency} ${amount(m.cost)}` },
        { name: 'Status', cell: (m) => <State of={m} /> },
        { name: '', cell: (m) => <Button aria-label={`Look at ${m.content.name}`} onClick={() => setShown(m.id)}>Look</Button> },
      ]} />
    </>
  );
}

function One({ of: m, languages, again, close }: { of: Message; languages: Languages; again: () => void; close: () => void }) {
  const { makes } = useRights();
  const [how, setHow] = useState<'pause' | 'stop'>();
  const go = useSaving(resume);
  const on = { params: { path: { id: m.id } } };
  const runs = m.state === 'sending' || m.state === 'waiting';
  return (
    <>
      <Card title={m.content.name} right={<Button onClick={close}>Close</Button>}>
        <Details items={[
          ['Status', <State key="state" of={m} />], ['To', who(m)], ['Kind', purposes.find((p) => p.value === m.content.purpose)?.name], ['Starts', fullTime(m.start_at)], ...(m.ended_at ? [['Ended', fullTime(m.ended_at)] as [string, string]] : []),
          ['Counted before', `${count(m.people)} clients, ${count(m.sms)} SMS parts, ${m.currency} ${amount(m.cost)} at most`], ['Reached', `${count(m.reached)} clients`],
          ...m.content.texts.map((t) => [languages.find((l) => l.language === t.language)?.name ?? t.language, <span key={t.language} lang={t.language}><strong>{t.title}</strong> {t.body}</span>] as [string, React.ReactNode]),
        ]} />
        <Results name={m.content.name} rows={m.results} />
        <Went saving={go} />
        {!how && (
          <div className="row">
            {runs && makes(hold) && <Button onClick={() => setHow('pause')}>Pause</Button>}
            {(runs || m.state === 'paused') && makes(hold) && <Button onClick={() => setHow('stop')}>Stop for good</Button>}
            {m.state === 'paused' && !m.waits && makes(resume) && <Button look="main" disabled={go.busy} onClick={async () => {
              const body = { version: m.version };
              await go.save({ id: m.id, ...body }, (header) => core.POST('/bulk-messages/{id}/go-on', { params: { ...on.params, header }, body }));
              again();
            }}>Ask to go on</Button>}
          </div>
        )}
      </Card>
      {how && <Hold key={how} of={m} stop={how === 'stop'} done={() => { setHow(undefined); again(); }} cancel={() => setHow(undefined)} />}
    </>
  );
}

function Hold({ of: m, stop, done, cancel }: { of: Message; stop: boolean; done: () => void; cancel: () => void }) {
  const { f, set } = useForm({ reason: '' });
  const saving = useSaving();
  return (
    <Form title={`${stop ? 'Stop' : 'Pause'} ${m.content.name}`} right={hold} atOnce action={stop ? 'Stop it now' : 'Pause it now'} saving={saving} fields={['reason']} onCancel={cancel} onSave={async () => {
      if (!f.reason.trim()) return saving.miss('reason');
      const body = { version: m.version, stop, reason: f.reason };
      if (await saving.save({ id: m.id, ...body }, (header) => core.POST('/bulk-messages/{id}/hold', { params: { path: { id: m.id }, header }, body }))) done();
    }}>
      <Fields><TextField label="Reason" required wide maxLength={300} value={f.reason} onChange={(e) => set('reason', e.target.value)} problem={saving.at('reason')} /></Fields>
      <Note>{stop ? 'It ends here and cannot go on.' : 'It can go on later, and nobody gets it twice.'} What left already cannot come back. A second person looks at this afterwards.</Note>
    </Form>
  );
}

function Write({ id: first, languages, close }: { id: string; languages: Languages; close: () => void }) {
  const [id] = useState(() => (first === 'new' ? newId() : first));
  const before = first === 'new' ? undefined : corrected(send)?.content as Partial<Schemas['BulkMessageInput']> | undefined;
  const c = before?.content;
  const { f, set, setForm } = useForm({ name: c?.name ?? '', purpose: c?.purpose ?? 'notice' as Content['purpose'], to: c?.to ?? 'everyone' as Content['to'], ways: c?.ways ?? [] as Way[], texts: c?.texts ?? [] as Text[], start: localTime(before?.start_at) });
  const [places, setPlaces] = useState<Choice[]>([]);
  useEffect(() => {
    let here = true;
    const names = async () => (c?.to === 'groups' ? clientsOf(c.groups, true) : (await Promise.all((c?.offices ?? []).map(officeOf))).filter((o) => !!o));
    void names().then((found) => { if (here && found.length) setPlaces(found); });
    return () => { here = false; };
  }, [c]);
  const saving = useSaving();
  const counting = useSaving();
  const content: Content = { name: f.name, purpose: f.purpose, to: f.to, offices: f.to === 'offices' ? places.map((p) => p.id) : [], groups: f.to === 'groups' ? places.map((p) => p.id) : [], ways: f.ways, texts: written(f.texts) };
  const now = JSON.stringify(content);
  const [counted, setCounted] = useState<{ of: string; is: Schemas['BulkCount'] }>();
  const is = counted?.of === now ? counted.is : undefined;
  // The newest answer counts, of the count or of the sending.
  const [last, setLast] = useState<'count' | 'send'>('count');
  const wrong = last === 'send' ? saving : counting;
  const look = async () => {
    setLast('count');
    const empty = !f.name.trim() ? 'name' : f.to !== 'everyone' && !places.length ? f.to : undefined;
    if (empty) return counting.miss(empty);
    await counting.save(content, async () => {
      const got = await core.POST('/bulk-messages/count', { body: content });
      if (got.data) setCounted({ of: now, is: got.data });
      return got;
    });
  };
  const shared = { ...wrong, sent: saving.sent, busy: saving.busy, saved: false, note: saving.note, setNote: saving.setNote, begin: saving.begin };
  return (
    <>
      <Form title="Message to many clients" right={send} saving={shared} hideSend={!is} fields={['name', 'offices', 'groups', 'ways', 'texts', 'title', 'body', 'start_at']} onCancel={close} onSave={async () => {
        if (!is) return;
        setLast('send');
        const body = { content, people: is.people, sms: is.sms, cost: is.cost, currency: is.currency, start_at: f.start ? new Date(f.start).toISOString() : undefined };
        if (await saving.save({ id, ...body }, (header) => core.PUT('/bulk-messages/{id}', { params: { path: { id }, header }, body }))) close();
      }}>
        <Fields>
          <TextField label="Name for staff" required maxLength={100} autoComplete="off" value={f.name} onChange={(e) => set('name', e.target.value)} problem={wrong.at('name')} hint="Clients do not see it" />
          <SelectField label="Kind" value={f.purpose} onChange={(e) => set('purpose', e.target.value as Content['purpose'])} options={purposes} />
          <SelectField label="To" value={f.to} onChange={(e) => { setPlaces([]); setForm({ ...f, to: e.target.value as Content['to'] }); }} options={[{ value: 'everyone', name: 'All clients' }, { value: 'offices', name: 'Clients of some offices' }, { value: 'groups', name: 'Members of some groups' }]} />
          {f.to !== 'everyone' && <FindField key={`${f.to}${places.length}`} label={f.to === 'offices' ? 'Add an office' : 'Add a group'} required={!places.length} value={undefined} onChange={(x) => { if (x && !places.some((p) => p.id === x.id)) setPlaces([...places, x]); }} find={f.to === 'offices' ? findOffices : findGroups('group')} problem={wrong.at(f.to)} hint={f.to === 'offices' ? 'With all offices below it' : undefined} />}
        </Fields>
        {f.to !== 'everyone' && places.length > 0 && <div className="row">{places.map((p) => <Button key={p.id} aria-label={`Leave out ${p.name}`} onClick={() => setPlaces(places.filter((x) => x.id !== p.id))}>{p.name} ×</Button>)}</div>}
        <Words languages={languages} value={f.texts} onChange={(x) => set('texts', x)} saving={wrong} />
        <Ways value={f.ways} onChange={(x) => set('ways', x)} saving={wrong} />
        <Fields><TextField label="Starts" type="datetime-local" value={f.start} onChange={(e) => set('start', e.target.value)} problem={wrong.at('start_at')} hint="Empty: as soon as the second person agrees" /></Fields>
        <div className="row"><Button look={is ? 'plain' : 'main'} disabled={counting.busy} onClick={() => void look()}>{counting.busy ? 'Counting' : is ? 'Count again' : 'Count people and cost'}</Button></div>
        {is && (
          <>
            <Figures items={[{ name: 'Clients who get it', value: count(is.people) }, { name: 'Parts of SMS at most', value: count(is.sms), note: f.ways.includes('sms') ? `${count(is.phones)} with a phone number` : 'No SMS chosen' }, { name: 'SMS cost at most', value: `${is.currency} ${amount(is.cost)}` }, { name: 'Emails', value: count(f.ways.includes('email') ? is.emails : 0) }]} />
            <Note>Nothing leaves before a second person agrees. That person sees the same figures.</Note>
          </>
        )}
      </Form>
      {!saving.sent && <Try texts={content.texts} languages={languages} ways={f.ways} />}
    </>
  );
}

/** Sends the words to who writes them, so that nobody tries them on clients. */
function Try({ texts, languages, ways }: { texts: Text[]; languages: Languages; ways: Way[] }) {
  const { makes } = useRights();
  const [language, setLanguage] = useState('');
  const [answer, setAnswer] = useState<Schemas['ConnectionTested']>();
  const saving = useSaving();
  const text = texts.find((t) => t.language === language) ?? texts[0];
  if (!makes(test) || !text) return null;
  const go = async (way: Way) => {
    setAnswer(undefined);
    const body = { way, text };
    await saving.save(body, async (header) => {
      const got = await core.POST('/bulk-messages/test', { params: { header }, body });
      setAnswer(got.data);
      return got;
    });
  };
  return (
    <Card title="Try it on yourself">
      <Fields><SelectField label="Language of the test" value={text.language} onChange={(e) => setLanguage(e.target.value)} options={texts.map((t) => ({ value: t.language, name: languages.find((l) => l.language === t.language)?.name ?? t.language }))} /></Fields>
      <div className="row">{(ways.length ? ways : ['sms', 'email'] as const).map((w) => <Button key={w} disabled={saving.busy} onClick={() => void go(w)}>{w === 'sms' ? 'SMS to my phone' : 'Email to me'}</Button>)}</div>
      {saving.problem && <Note tone="bad">{saving.problem.text}</Note>}
      {answer && !answer.ok && <Note tone="bad">The test failed. {reasonText(answer.problem ?? '')}.</Note>}
      {answer?.ok && <Note tone="good">{answer.test ? 'The test sender took this text. Nothing was sent.' : 'The service took the test. Look if it arrives.'}<p><strong>{answer.text}</strong></p></Note>}
    </Card>
  );
}
