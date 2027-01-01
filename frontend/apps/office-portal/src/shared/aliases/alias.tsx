'use client';

import Link from 'next/link';
import { useState } from 'react';
import { Button, Card, CheckField, Details, Fields, Figures, Note, PageHead, SelectField, Table, Tabs, TextField } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { placeOfClient } from '@binas/staff-web/clients/find';
import { core } from '@binas/staff-web/core';
import { corrected, correctedHere } from '@binas/staff-web/correcting';
import { useForm, useFresh, useLoad, useSaving } from '@binas/staff-web/data';
import { useRights } from '@binas/staff-web/me';
import { Form, fullDay, fullTime, Loaded, SentForApproval } from '@binas/staff-web/parts';
import { problemOf, type Problem } from '@binas/staff-web/problems';
import { usePaysInto } from './fields';
import { AliasState, kinds, Listed, listed, options, steps, type Alias } from './words';

const right = 'aliases.alias.save';
type Known = { of: Alias; done: () => void };

/** One alias of a client: where it pays, its proof, and what happened with it. */
export function AliasPage({ id }: { id: string }) {
  const one = useLoad(id, (signal) => core.GET('/aliases/{id}', { params: { path: { id } }, signal }));
  useFresh(one.again);
  return <Loaded from={one}>{(a) => <One key={`${a.alias.version} ${a.alias.listed?.state}`} full={a} done={one.again} />}</Loaded>;
}

function One({ full, done }: { full: Schemas['AliasFull']; done: () => void }) {
  const { makes, sees } = useRights();
  const a = full.alias;
  const known = { of: a, done };
  const back = correctedHere()?.address ?? '';
  const free = !a.waits && a.state !== 'deleted' && makes(right);
  const tabs = [
    { name: 'History', content: <Steps of={full.steps} /> },
    ...(free ? [{ name: 'Pay into', content: <Change {...known} /> }, { name: 'Pause or delete', content: <State {...known} /> }] : []),
    ...(free && a.listed?.state === 'problem' ? [{ name: 'National list', content: <Again {...known} /> }] : []),
  ];
  const [open, setOpen] = useState(() => Math.max(0, tabs.findIndex((t) => t.name === (back.endsWith('/state') ? 'Pause or delete' : back.endsWith('/listing') ? 'National list' : back ? 'Pay into' : ''))));
  return (
    <>
      <PageHead title={a.shown} crumb={<><Link href="/back-office/clients">Clients</Link> / <Link href={placeOfClient({ kind: 'person', id: a.client.id })}>{a.client.name}</Link> / Alias</>}><AliasState of={a} /></PageHead>
      <Figures items={[
        { name: 'Type', value: kinds[a.kind] },
        { name: 'Pays into', value: a.accounts.map((x) => x.currency).join(', ') || 'Nothing', note: a.accounts[0]?.account.number },
        { name: 'Other banks find it', value: a.wide ? 'Yes' : 'No', note: a.listed && a.wide ? listed[a.listed.state][0] : undefined },
      ]} />
      {a.waits && <Note tone="wait"><SentForApproval of={a.waits} /></Note>}
      {a.reason && <Note tone={a.state === 'paused' ? 'wait' : 'info'}>{a.reason}.{a.state === 'paused' && a.paused_until && ` The client can open it again in the app from ${fullDay(a.paused_until)}. At a branch it can be opened before, with the ID.`}</Note>}
      {a.listed?.why && <Note tone={a.listed.state === 'problem' ? 'bad' : 'wait'}>National list: {a.listed.why}</Note>}
      {a.state === 'waiting' && sees('aliases.alias.prove') && <Prove {...known} />}
      <Card title="Alias">
        <Details items={[
          ['Client', a.client.name], ['Office', a.office.name], ['Given', fullTime(a.made_at)], ['Proved', a.proved ? 'Yes' : 'No'], ['National list', <Listed key="l" of={a} />],
          ...(a.listed?.told_at ? [['Told last', fullTime(a.listed.told_at)] as [string, string]] : []), ...(a.listed?.compared_at ? [['Compared last', fullTime(a.listed.compared_at)] as [string, string]] : []),
        ]} />
        {a.accounts.length > 1 && <Details items={a.accounts.map((x) => [x.currency, `${x.account.number}, ${x.account.name}`])} />}
      </Card>
      <Tabs label="Alias" open={open} onOpen={setOpen} items={tabs} />
    </>
  );
}

const Steps = ({ of }: { of: Schemas['AliasStep'][] }) => (
  <Table label="What happened" rows={of} rowKey={(s) => `${s.at}${s.what}`} columns={[
    { name: 'Time', cell: (s) => fullTime(s.at) }, { name: 'What', cell: (s) => steps[s.what] }, { name: 'More', cell: (s) => s.about ?? '' }, { name: 'By', cell: (s) => (s.by_client ? 'Client' : s.what === 'listed' || s.what === 'taken_off' || s.what === 'not_listed' || s.what === 'elsewhere' ? 'National list' : 'Staff') },
  ]} />
);

/** The code goes to the phone or the email itself, and the client says it. So it needs no second person. */
function Prove({ of: a, done }: Known) {
  const [sent, setSent] = useState<Schemas['AliasCodeSent']>();
  const [code, setCode] = useState('');
  const [problem, setProblem] = useState<Problem>();
  const [busy, setBusy] = useState(false);
  const params = { path: { id: a.id } };
  async function ask<T>(work: () => Promise<{ data?: T; error?: unknown }>, then: (data: T) => void) {
    setBusy(true);
    setProblem(undefined);
    let answer: { data?: T; error?: unknown };
    try { answer = await work(); } catch { answer = { error: {} }; }
    setBusy(false);
    if (answer.data) then(answer.data); else setProblem(problemOf(answer.error));
  }
  return (
    <Card title="Proof with a code">
      <p>A code goes to {a.shown}. The client tells it to you.</p>
      {sent?.test_code && <Note>Test copy: the code is <strong className="num">{sent.test_code}</strong></Note>}
      <div className="row"><Button look={sent ? 'plain' : 'main'} disabled={busy} onClick={() => ask(() => core.POST('/aliases/{id}/code', { params }), setSent)}>{sent ? 'Send another code' : 'Send the code'}</Button></div>
      {sent && (
        <form noValidate className="stack" onSubmit={(e) => { e.preventDefault(); void ask(() => core.POST('/aliases/{id}/proof', { params, body: { code: code.trim() } }), done); }}>
          <Fields><TextField label="Code" required inputMode="numeric" autoComplete="off" maxLength={12} value={code} onChange={(e) => setCode(e.target.value)} hint={`It can be used until ${fullTime(sent.until).split(', ')[1]}`} /></Fields>
          <div className="row"><Button look="main" type="submit" disabled={busy || code.trim().length < 4}>Check the code</Button></div>
        </form>
      )}
      {problem && <Note tone="bad">{problem.text}</Note>}
    </Card>
  );
}

function Change({ of: a, done }: Known) {
  const { f, set } = useForm({ wide: a.wide }, right);
  const [into, setInto] = useState((corrected(right)?.content as Schemas['AliasInput'] | undefined)?.accounts ?? a.accounts.map((x) => x.account.id));
  const saving = useSaving(right);
  const choose = usePaysInto(a.client.id, into, setInto, saving.within('accounts'));
  return (
    <Form right={right} saving={saving} fields={['accounts', 'accounts.', 'wide']} onSave={async () => {
      if (!into.length) return saving.miss('accounts');
      const body = { version: a.version, client_id: a.client.id, kind: a.kind, accounts: into, wide: f.wide };
      if (await saving.save({ id: a.id, ...body }, (header) => core.PUT('/aliases/{id}', { params: { path: { id: a.id }, header }, body }))) done();
    }}>
      <Fields>{choose}</Fields>
      <CheckField label="The client agrees that other banks find it in the national list" checked={f.wide} onChange={(e) => set('wide', e.target.checked)} />
      {saving.at('wide') && <span className="field-problem" role="alert">{saving.at('wide')}</span>}
    </Form>
  );
}

function State({ of: a, done }: Known) {
  const address = `${a.id}/state`;
  const possible: Partial<Record<Schemas['AliasStateInput']['state'], string>> = { ...(a.state === 'paused' ? { active: 'Open again' } : a.state === 'active' ? { paused: 'Pause' } : {}), deleted: 'Delete' };
  const { f, set } = useForm({ state: Object.keys(possible)[0] as Schemas['AliasStateInput']['state'], reason: '' }, right, address);
  const saving = useSaving(right, address);
  return (
    <Form right={right} saving={saving} fields={['reason']} onSave={async () => {
      const body = { version: a.version, state: f.state, reason: f.reason.trim() };
      if (!body.reason) return saving.miss('reason');
      if (await saving.save({ id: a.id, ...body }, (header) => core.POST('/aliases/{id}/state', { params: { path: { id: a.id }, header }, body }))) done();
    }}>
      <Fields>
        <SelectField label="What to do" value={f.state} onChange={(e) => set('state', e.target.value as typeof f.state)} options={options(possible as Record<string, string>)} />
        <TextField label="Why" required maxLength={300} value={f.reason} onChange={(e) => set('reason', e.target.value)} problem={saving.at('reason')} />
      </Fields>
      {f.state === 'deleted' && <Note tone="wait">This cannot be taken back. The national list is told too, and for some time nobody else can have this alias.</Note>}
      {f.state === 'active' && !a.proved && <Note>The client has to prove it with a code again after that.</Note>}
    </Form>
  );
}

function Again({ of: a, done }: Known) {
  const address = `${a.id}/listing`;
  const { f, set } = useForm({ move: false }, right, address);
  const saving = useSaving(right, address);
  return (
    <Form right={right} saving={saving} fields={[]} onSave={async () => {
      const body = { version: a.version, move: f.move };
      if (await saving.save({ id: a.id, ...body }, (header) => core.POST('/aliases/{id}/listing', { params: { path: { id: a.id }, header }, body }))) done();
    }}>
      <p>The list did not take this alias. Often the client has it at another institution.</p>
      <CheckField label="The client wants to take it over from the other institution" checked={f.move} onChange={(e) => set('move', e.target.checked)} />
    </Form>
  );
}
