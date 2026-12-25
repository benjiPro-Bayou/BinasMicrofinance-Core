'use client';

import { useState } from 'react';
import { Fields, FindField, Note, SelectField, TextArea, type Choice } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { findClients } from '@binas/staff-web/clients/find';
import { risks } from '@binas/staff-web/clients/words';
import { core } from '@binas/staff-web/core';
import { useForm, useSaving } from '@binas/staff-web/data';
import { ExceptionForm, SpecialForm } from '@binas/staff-web/limits/forms';
import { Form, fullDay } from '@binas/staff-web/parts';
import type { Action } from '../../../../shared/clients/actions';
import { ToNewDeath } from '../../../../shared/deaths/form';
import type { Known } from './client';

/** What is done only with persons and companies. */
export function useOwnActions(known: Known): Action[] {
  const { status, id, name } = known.c.client;
  const client = { id, name };
  const open = status === 'active' || status === 'pending';
  return [
    ...(status === 'active' ? [
      ['clients.look.save', 'Checked again', <Look key="look" {...known} />], ['limits.special.save', 'Ask for a special limit', <SpecialForm key="special" client={client} done={known.again} />],
      ['limits.exception.save', 'Ask for an exception', <ExceptionForm key="exception" client={client} done={known.again} />],
    ] as Action[] : []),
    ...(open ? [['clients.risk.set', 'Set the risk', <Risk key="risk" {...known} />], ['clients.record.merge', 'Join two records', <Join key="join" {...known} />]] as Action[] : []),
    ...(status === 'active' && known.c.client.kind === 'person' ? [['deaths.case.record', 'The client died', <ToNewDeath key="death" id={id} />]] as Action[] : []),
  ];
}

function Look({ c, again }: Known) {
  const right = 'clients.look.save';
  const { id, check_on } = c.client;
  const { f, set } = useForm({ note: '' }, right);
  const saving = useSaving();
  return (
    <Form title="The data and papers were checked again" right={right} saving={saving} fields={['note']} onSave={async () => {
      const body = { version: c.version, note: f.note };
      if (await saving.save({ id, what: 'look', ...body }, (header) => core.POST('/clients/{id}/look', { params: { path: { id }, header }, body }))) again();
    }}>
      <Note>{check_on ? `The next check is due on ${fullDay(check_on)}. ` : ''}Compare the data with the papers first and change what is different. The day of the next check follows from the risk.</Note>
      <TextArea label="What was checked" required maxLength={500} value={f.note} onChange={(e) => set('note', e.target.value)} problem={saving.at('note')} hint="For example: visited the shop, new ID card, same phone" />
    </Form>
  );
}

function Risk({ c, again }: Known) {
  const right = 'clients.risk.set';
  const { id, risk } = c.client;
  const { f, set } = useForm({ risk: '', reason: '' }, right);
  const saving = useSaving();
  return (
    <Form title="Set the risk" right={right} saving={saving} fields={['reason', 'risk']} onSave={async () => {
      const body = { version: c.version, risk: (f.risk || undefined) as Schemas['RiskLevel'] | undefined, reason: f.reason };
      if (await saving.save({ id, what: 'risk', ...body }, (header) => core.POST('/clients/{id}/risk', { params: { path: { id }, header }, body }))) again();
    }}>
      <Fields>
        <SelectField label="Risk" value={f.risk} onChange={(e) => set('risk', e.target.value)} problem={saving.at('risk')} hint={risk && `Now: ${risks[risk][0]}${c.risk_by_hand ? ', set by hand' : ''}`}
          options={[{ value: '', name: 'What the rules say' }, ...Object.entries(risks).map(([value, [name]]) => ({ value, name }))]} />
      </Fields>
      <TextArea label="Reason" required maxLength={500} value={f.reason} onChange={(e) => set('reason', e.target.value)} problem={saving.at('reason')} />
    </Form>
  );
}

function Join({ c, again }: Known) {
  const right = 'clients.record.merge';
  const { id, name, number, kind } = c.client;
  const { f, set } = useForm({ reason: '' }, right);
  const [into, setInto] = useState<Choice>();
  const saving = useSaving();
  return (
    <Form title="Join two records of the same client" right={right} saving={saving} fields={['into', 'reason']} onSave={async () => {
      const body = { version: c.version, into: into?.id ?? '', reason: f.reason };
      if (await saving.save({ id, what: 'merge', ...body }, (header) => core.POST('/clients/{id}/merge', { params: { path: { id }, header }, body }))) again();
    }}>
      <Note tone="wait">This record, {name}, {number}, ends. Its papers, notes, groups and accounts go to the record that stays, and its number leads there. This cannot be taken back.</Note>
      <Fields><FindField label="Record that stays" required value={into} onChange={setInto} find={findClients(kind === 'company' ? 'company' : 'person')} problem={saving.at('into')} placeholder="Name, number or phone" /></Fields>
      <TextArea label="Reason" required maxLength={200} value={f.reason} onChange={(e) => set('reason', e.target.value)} problem={saving.at('reason')} />
    </Form>
  );
}
