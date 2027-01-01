'use client';

import Link from 'next/link';
import { useState } from 'react';
import { Button, Card, Chip, Details, Fields, Note, PageHead, SelectField, Table, TextField } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { placeOfClient } from '@binas/staff-web/clients/find';
import { core } from '@binas/staff-web/core';
import { corrected } from '@binas/staff-web/correcting';
import { useForm, useFresh, useLoad, useSaving } from '@binas/staff-web/data';
import { useRights } from '@binas/staff-web/me';
import { Form, fullTime, Loaded, SentForApproval } from '@binas/staff-web/parts';
import { some } from '@binas/staff-web/requests';
import { problemOf } from '@binas/staff-web/problems';
import { blocks, Number, options, phones, PhoneState, placeOfPhone, safetyOf, systemOf } from './words';

type Full = Schemas['PhoneFull'];
const block = 'devices.phone.block';

/** One phone with everybody who uses it or wants to. */
export function SharedPhone({ id }: { id: string }) {
  const phone = useLoad(id, (signal) => core.GET('/client-phones/{id}', { params: { path: { id } }, signal }));
  useFresh(phone.again);
  return <Loaded from={phone}>{(p) => <One of={p} done={phone.again} />}</Loaded>;
}

function One({ of: p, done }: { of: Full; done: () => void }) {
  const { makes, sees } = useRights();
  const [stop, setStop] = useState(() => corrected(block) !== undefined);
  const using = new Set(p.items.filter((r) => r.state === 'active' || r.state === 'waiting').map((r) => r.client.id)).size;
  const waiting = p.items.some((r) => r.state === 'waiting');
  const clients = new Set(p.items.map((r) => r.client.id)).size;
  const inUse = p.items.some((r) => ['active', 'waiting', 'started'].includes(r.state));
  const [safe, tone] = safetyOf(p);
  return (
    <>
      <PageHead title={`Phone with ${some(clients, 'client')}`} crumb={<Link href={phones}>Client phones</Link>}>
        {inUse && !p.waits && !stop && makes(block) && <Button look="danger" onClick={() => setStop(true)}>Block for all clients</Button>}
      </PageHead>
      {p.waits && !stop && <Note tone="wait"><SentForApproval of={p.waits} /></Note>}
      {using > p.most && <Note tone="wait">More clients use this phone, or want to, than the rule allows ({p.most}).{waiting && ' A registration waits for a decision.'}</Note>}
      {stop && <BlockAll of={p} close={() => setStop(false)} done={() => { setStop(false); done(); }} />}
      <Table label="Clients on this phone" rows={p.items} rowKey={(r) => r.id} columns={[
        { name: 'Client', cell: (r) => <Link href={placeOfClient({ kind: 'person', id: r.client.id })}>{r.client.name}</Link> },
        { name: 'Office', cell: (r) => r.office.name },
        { name: 'Registered', cell: (r) => fullTime(r.started_at) },
        { name: 'Last use', cell: (r) => fullTime(r.last_at) },
        { name: 'Status', cell: (r) => <PhoneState of={r} /> },
        { name: '', cell: (r) => sees('devices.registration.view') && <Link href={placeOfPhone(r.id)} aria-label={`${r.state === 'waiting' ? 'Decide about' : 'Open'} the phone of ${r.client.name}`}>{r.state === 'waiting' ? 'Decide' : 'Open'}</Link> },
      ]} />
      <Card title="Phone">
        <Details items={[
          ['Number', <WholeNumber key="n" of={p} />], ['Model', p.model], ['System', systemOf(p)], ['App', p.app_version], ['Safety check', <Chip key="s" tone={tone}>{safe}</Chip>],
          ['First use', fullTime(p.first_at)], ['Last use', fullTime(p.last_at)],
        ]} />
        {p.erased && <Note>What was known of this phone was deleted, because nobody used it for a long time.</Note>}
        <p className="soft">Only clients of your offices are shown. Looking at the whole number is written in the audit trail.</p>
      </Card>
    </>
  );
}

function WholeNumber({ of: { id, last4 } }: { of: Full }) {
  const { sees } = useRights();
  const [shown, setShown] = useState<string>();
  const [problem, setProblem] = useState<string>();
  const show = async () => {
    try {
      const { data, error } = await core.GET('/client-phones/{id}/number', { params: { path: { id } } });
      if (data) setShown(data.number); else setProblem(problemOf(error).text);
    } catch { setProblem(problemOf({}).text); }
  };
  if (shown) return <span className="num">{shown}</span>;
  return <><Number last4={last4} /> {sees('devices.phone.number') && <button type="button" className="text-button" onClick={() => void show()}>Show the whole number</button>}{problem && <span role="alert" className="field-problem">{problem}</span>}</>;
}

function BlockAll({ of: { id }, close, done }: { of: Full; close: () => void; done: () => void }) {
  const { f, set } = useForm({ reason: '' as keyof typeof blocks | '', note: '' }, block);
  const saving = useSaving(block);
  return (
    <Form title="Block this phone for all clients" right={block} saving={saving} fields={['reason', 'note']} onCancel={close} onSave={async () => {
      if (!f.reason) return saving.miss('reason');
      if (!f.note.trim()) return saving.miss('note');
      const body = { reason: f.reason, note: f.note.trim() };
      if (await saving.save({ id, ...body }, (header) => core.POST('/client-phones/{id}/block', { params: { path: { id }, header }, body }))) done();
    }}>
      <Note tone="bad">Nobody can use the client app on this phone any more, also clients of other offices. Each of them hears it by SMS.</Note>
      <Fields>
        <SelectField label="What happened" required value={f.reason} onChange={(e) => set('reason', e.target.value as typeof f.reason)} options={[{ value: '', name: 'Choose' }, ...options(blocks)]} problem={saving.at('reason')} />
        <TextField label="Reason" wide required maxLength={300} value={f.note} onChange={(e) => set('note', e.target.value)} problem={saving.at('note')} />
      </Fields>
    </Form>
  );
}
