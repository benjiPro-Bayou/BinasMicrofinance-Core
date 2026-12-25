'use client';

import { useState } from 'react';
import { Button, Fields, FindField, Note, Table, TextField, type Choice } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { typed } from '@binas/staff-web/amounts';
import { sum } from '@binas/staff-web/accounts/words';
import { officeOf } from '@binas/staff-web/clients/find';
import { core } from '@binas/staff-web/core';
import { corrected, keyAfter } from '@binas/staff-web/correcting';
import { findOffices, useForm, useLoad, useSaving } from '@binas/staff-web/data';
import { Can } from '@binas/staff-web/me';
import { newId } from '@binas/staff-web/new-id';
import { Form, Loaded } from '@binas/staff-web/parts';

const right = 'counter.rule.save';
type Rule = Schemas['CounterRule'];

/** Up to which amounts the counter works without a second person, for all offices or for one. */
export function AtTheCounter() {
  const rules = useLoad('counter rules', async (signal) => {
    const [list, office] = await Promise.all([core.GET('/counter/rules', { signal }), officeOf(corrected(right)?.content.office_id as string | undefined)]);
    return { error: list.error, data: list.data && { ...list.data, office } };
  });
  return <Loaded from={rules}>{(r) => <Rules {...r} again={rules.again} />}</Loaded>;
}

function Rules({ currency, items, office, again }: Schemas['CounterRuleList'] & { office?: Choice; again: () => void }) {
  const sent = corrected(right);
  const [edit, setEdit] = useState<Rule | 'new' | undefined>(() => (sent && !sent.address.endsWith('/end') ? items.find((r) => r.id === keyAfter(sent.address, 'rules')) ?? 'new' : undefined));
  const [end, setEnd] = useState<Rule | undefined>(() => (sent?.address.endsWith('/end') ? items.find((r) => r.id === keyAfter(sent.address, 'rules')) : undefined));
  const close = () => { setEdit(undefined); setEnd(undefined); };
  const done = () => { close(); again(); };
  return (
    <>
      <p className="soft">Everything at the counter needs a second person. Only a cash withdrawal goes without one, up to this amount for one client in a day. The supervisor reads the list of these withdrawals every day.</p>
      {!edit && !end && <Can make={right}><div className="row"><Button onClick={() => setEdit('new')}>Rule for one office</Button></div></Can>}
      {edit && <Edit key={edit === 'new' ? 'new' : edit.id} rule={edit === 'new' ? undefined : edit} office={office} currency={currency} close={close} done={done} />}
      {end && <End key={end.id} rule={end} close={close} done={done} />}
      <Table label="Amounts of the counter" rows={items} rowKey={(r) => r.id} empty="Nobody has set an amount yet, so every withdrawal needs a second person." columns={[
        { name: 'Offices', cell: (r) => r.office?.name ?? 'All' },
        { name: 'Without a second person', right: true, cell: (r) => sum(currency, r.alone) },
        { name: 'Clients of other branches', right: true, cell: (r) => sum(currency, r.elsewhere) },
        { name: 'Reason', cell: (r) => <>{r.reason}{r.waits && <small> Request {r.waits.number} waits</small>}</> },
        { name: '', cell: (r) => <Can make={right}><div className="row"><Button aria-label={`Change the amounts for ${r.office?.name ?? 'all offices'}`} onClick={() => { close(); setEdit(r); }}>Change</Button>{r.office && <Button aria-label={`End the rule for ${r.office.name}`} onClick={() => { close(); setEnd(r); }}>End</Button>}</div></Can> },
      ]} />
      <Note>The nearest office counts: a rule for a branch comes before the one of its district, and that comes before the one for all. Withdrawals in other currencies always need a second person.</Note>
    </>
  );
}

function Edit({ rule, office: before, currency, close, done }: { rule?: Rule; office?: Choice; currency: string; close: () => void; done: () => void }) {
  const [id] = useState(() => rule?.id ?? newId());
  const [office, setOffice] = useState<Choice | undefined>(rule ? rule.office : before);
  const { f, set } = useForm({ alone: rule?.alone ?? '', elsewhere: rule?.elsewhere ?? '', reason: '' }, right, rule?.id);
  const saving = useSaving();
  const { at } = saving;
  const where = rule ? rule.office?.name ?? 'all offices' : undefined;
  return (
    <Form title={where ? `Amounts for ${where}` : 'Rule for one office'} right={right} saving={saving} fields={['office_id', 'alone', 'elsewhere', 'reason']} onCancel={close} onSave={async () => {
      if (!rule && !office) return saving.miss('office_id');
      const body = { version: rule?.version ?? 0, office_id: office?.id, alone: typed(f.alone), elsewhere: typed(f.elsewhere), reason: f.reason.trim() };
      if (await saving.save({ id, ...body }, (header) => core.PUT('/counter/rules/{id}', { params: { path: { id }, header }, body }))) done();
    }}>
      <Fields>
        {!rule && <FindField label="Branch or district" required value={office} onChange={setOffice} find={findOffices} problem={at('office_id')} />}
        <TextField label={`Without a second person, in ${currency}`} required inputMode="decimal" autoComplete="off" value={f.alone} onChange={(e) => set('alone', e.target.value)} problem={at('alone')} hint="Cash for one client in a day. Zero: always a second person" />
        <TextField label={`Clients of other branches, in ${currency}`} required inputMode="decimal" autoComplete="off" value={f.elsewhere} onChange={(e) => set('elsewhere', e.target.value)} problem={at('elsewhere')} hint="What one client can take out here in a day. Zero: nothing" />
        <TextField label="Reason" required maxLength={300} value={f.reason} onChange={(e) => set('reason', e.target.value)} problem={at('reason')} />
      </Fields>
    </Form>
  );
}

function End({ rule, close, done }: { rule: Rule; close: () => void; done: () => void }) {
  const { f, set } = useForm({ reason: '' }, right, rule.id);
  const saving = useSaving();
  return (
    <Form title={`End the rule for ${rule.office?.name}`} right={right} saving={saving} fields={['reason']} onCancel={close} onSave={async () => {
      const body = { version: rule.version, reason: f.reason.trim() };
      if (await saving.save({ end: rule.id, ...body }, (header) => core.PUT('/counter/rules/{id}/end', { params: { path: { id: rule.id }, header }, body }))) done();
    }}>
      <Fields><TextField label="Reason" required maxLength={300} value={f.reason} onChange={(e) => set('reason', e.target.value)} problem={saving.at('reason')} /></Fields>
      <Note>Then the amounts of the office above count here.</Note>
    </Form>
  );
}
