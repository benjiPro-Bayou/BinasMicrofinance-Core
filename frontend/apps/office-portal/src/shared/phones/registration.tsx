'use client';

import Link from 'next/link';
import { useState } from 'react';
import { Card, Chip, Details, Fields, Figures, Note, PageHead, SelectField, Table, Tabs, TextField } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { money } from '@binas/staff-web/amounts';
import { FilesField, Picture, type FileFacts } from '@binas/staff-web/clients/files';
import { placeOfClient } from '@binas/staff-web/clients/find';
import { core } from '@binas/staff-web/core';
import { corrected, correctedHere } from '@binas/staff-web/correcting';
import { useForm, useFresh, useLoad, useSaving } from '@binas/staff-web/data';
import { useRights } from '@binas/staff-web/me';
import { Form, fullDay, fullTime, Loaded, SentForApproval } from '@binas/staff-web/parts';
import { PhoneTable, usePhones } from './of-client';
import { blocks, checks, ends, Number, options, PhoneState, phones, proofs, results, safetyOf, systemOf, uses } from './words';

type Full = Schemas['PhoneRegistrationFull'];
type Known = { of: Full; done: () => void };

/** One phone of one client. */
export function PhonePage({ id }: { id: string }) {
  const one = useLoad(id, (signal) => core.GET('/phone-registrations/{id}', { params: { path: { id } }, signal }));
  useFresh(one.again);
  return <Loaded from={one}>{(p) => <One key={p.registration.version} of={p} done={one.again} />}</Loaded>;
}

const tabOf: Record<string, string> = { 'devices.registration.decide': 'Decide', 'devices.registration.open': 'Open again' };

function One({ of, done }: Known) {
  const { makes, sees } = useRights();
  const r = of.registration;
  const free = !r.waits;
  const tabs = [
    ...(free && r.state === 'waiting' && makes('devices.registration.decide') ? [{ name: 'Decide', content: <Decide of={of} done={done} /> }] : []),
    ...(free && r.state === 'blocked' && makes('devices.registration.open') ? [{ name: 'Open again', content: <Open of={of} done={done} /> }] : []),
    ...(r.state !== 'blocked' && r.state !== 'refused' && makes('devices.registration.block') ? [{ name: 'Block', content: <Block of={of} done={done} /> }] : []),
    { name: 'Use', content: <Use of={of} /> },
    { name: 'All phones', content: <Others client={r.client.id} /> },
  ];
  const [open, setOpen] = useState(() => Math.max(0, tabs.findIndex((t) => t.name === tabOf[correctedHere()?.action ?? ''])));
  const [safe, tone] = safetyOf(r);
  const client = placeOfClient({ kind: 'person', id: r.client.id });
  return (
    <>
      <PageHead title={`${r.kind === 'web' ? 'Online banking' : 'Phone'} of ${r.client.name}`} crumb={<><Link href="/back-office/clients">Clients</Link> / <Link href={client}>{r.client.name}</Link> / Phone</>}><PhoneState of={r} /></PageHead>
      <Figures items={[
        { name: 'Phone', value: r.model, note: r.kind === 'web' ? systemOf(of) : `${systemOf(of)}, app ${of.app_version}` },
        { name: 'Last use', value: fullTime(r.last_at) },
        { name: 'Clients on it', value: String(of.clients), note: r.crowded ? 'More than the rule allows' : undefined },
      ]} />
      {r.waits && <Note tone="wait"><SentForApproval of={r.waits} /></Note>}
      {r.state === 'waiting' && <Note tone="wait">{r.crowded ? 'More clients use this phone than the rule allows, so staff decide. ' : ''}{r.visit ? 'The client was asked to come to a branch with the ID.' : r.proof === 'branch' ? 'The client comes to a branch with the ID.' : 'The client waits for an answer.'}</Note>}
      {r.reason && r.ended_at && <Note tone={r.state === 'blocked' ? 'bad' : 'wait'}>{ends[r.reason]}, {fullTime(r.ended_at)}.{of.checked_by && ` Checked with: ${checks[of.checked_by].toLowerCase()}.`}</Note>}
      {of.lower_until && r.state === 'active' && <Note tone="wait">A lower limit counts for payments from this phone until {fullDay(of.lower_until)}.</Note>}
      {of.perhaps_same && <Note>Probably the same phone as one before, with the app installed again. It is checked like every new phone.</Note>}
      <Card title="Phone">
        <Details items={[
          ['Number', sees('devices.phone.view') ? <Link key="n" href={`${phones}/${r.phone_id}`}><Number last4={r.last4} /></Link> : <Number key="n" last4={r.last4} />],
          ['Safety check', <Chip key="s" tone={tone}>{safe}</Chip>], ['Office', r.office.name], ['First seen', fullTime(of.first_at)],
          ['Registered', `${fullTime(r.started_at)}, ${r.kind === 'web' ? 'for online banking' : r.kind === 'join' ? 'to join the app' : 'as a new phone'}`],
          ...(r.proof ? [['Proof', proofs[r.proof]] as [string, string]] : []), ...(r.active_at ? [['In use since', fullTime(r.active_at)] as [string, string]] : []),
          ...(of.decided_by ? [['Decided by', of.decided_by.name] as [string, string]] : []), ...(of.note ? [['Note', of.note] as [string, string]] : []),
        ]} />
      </Card>
      {of.files.length > 0 && (
        <Card title="Pictures of the ID and the face">
          <div className="row pictures">{of.files.map((f) => <figure key={f.id}><Picture from={{ phone: r.id }} file={f} alt={f.name} large /><figcaption>{f.name}</figcaption></figure>)}</div>
          <p className="soft">Compare them with the <Link href={client}>photo and the papers of the client</Link>. The audit trail keeps who looked at them.</p>
        </Card>
      )}
      <Tabs label="Phone" open={Math.min(open, tabs.length - 1)} onOpen={setOpen} items={tabs} />
    </>
  );
}

const Use = ({ of }: { of: Full }) => (
  <Table label="Use" rows={of.uses} rowKey={(u) => u.id} empty="This phone was not used yet." columns={[
    { name: 'Time', cell: (u) => fullTime(u.at) }, { name: 'What', cell: (u) => u.text ? `${uses[u.what]}: ${u.text}` : uses[u.what] },
    { name: 'Amount', right: true, cell: (u) => (u.amount && u.currency ? money({ amount: u.amount, currency: u.currency }) : '') },
    { name: 'Result', cell: (u) => <Chip tone={results[u.result][1]}>{results[u.result][0]}</Chip> },
  ]} />
);

function Others({ client }: { client: string }) {
  return <Loaded from={usePhones(client)}>{(p) => <PhoneTable of={p.items} />}</Loaded>;
}

/** The ID and the face, when somebody saw the client. */
function usePapers(right: string) {
  const [front, setFront] = useState<FileFacts[]>(() => sent(right).slice(0, 1));
  const [face, setFace] = useState<FileFacts[]>(() => sent(right).slice(1, 2));
  const fields = (problem?: string, required = true) => (
    <>
      <FilesField label="Photo of the ID" picture required={required} value={front} onChange={setFront} problem={problem} />
      <FilesField label="Photo of the client" picture required={required} value={face} onChange={setFace} />
    </>
  );
  return { files: [...front, ...face].map((f) => f.id), fields };
}
const sent = (right: string) => { const back = corrected(right); return ((back?.content.files ?? []) as string[]).flatMap((id) => back!.files.filter((f) => f.id === id)); };

const decide = 'devices.registration.decide';
const decisions: Record<Schemas['PhoneDecision']['decision'], string> = { allow: 'Allow', refuse: 'Refuse', visit: 'Ask for a branch visit' };
function Decide({ of, done }: Known) {
  const { id, version, proof } = of.registration;
  const { f, set } = useForm({ decision: '' as keyof typeof decisions | '', note: '' }, decide);
  const papers = usePapers(decide);
  const saving = useSaving(decide);
  const needs = f.decision === 'allow' && proof !== 'old_phone' && of.files.length < 2;
  return (
    <Form right={decide} saving={saving} fields={['decision', 'note', ...(needs ? ['files'] : [])]} onSave={async () => {
      if (!f.decision) return saving.miss('decision');
      if (!f.note.trim()) return saving.miss('note');
      const body = { version, decision: f.decision, note: f.note.trim(), files: needs ? papers.files : undefined };
      if (await saving.save(body, (header) => core.POST('/phone-registrations/{id}/decision', { params: { path: { id }, header }, body }))) done();
    }}>
      <Fields>
        <SelectField label="Decision" required value={f.decision} onChange={(e) => set('decision', e.target.value as typeof f.decision)} options={[{ value: '', name: 'Choose' }, ...options(decisions)]} problem={saving.at('decision')} />
        <TextField label="Reason" wide required maxLength={300} value={f.note} onChange={(e) => set('note', e.target.value)} problem={saving.at('note')} />
        {needs && papers.fields(saving.within('files'))}
      </Fields>
      {f.decision === 'allow' && <p className="soft">The phone that the client used before is signed out. A lower limit counts for the first days.</p>}
      {f.decision === 'refuse' && <p className="soft">The client hears by SMS that this phone was refused.</p>}
      {f.decision === 'visit' && <p className="soft">The client gets an SMS and comes with the ID. The registration waits here until then.</p>}
    </Form>
  );
}

const open = 'devices.registration.open';
function Open({ of, done }: Known) {
  const { id, version } = of.registration;
  const { f, set } = useForm({ note: '' }, open);
  const papers = usePapers(open);
  const saving = useSaving(open);
  return (
    <Form right={open} saving={saving} fields={['files', 'note']} onSave={async () => {
      const body = { version, files: papers.files, note: f.note.trim() || undefined };
      if (body.files.length < 2) return saving.miss('files');
      if (await saving.save(body, (header) => core.POST('/phone-registrations/{id}/open', { params: { path: { id }, header }, body }))) done();
    }}>
      <Note>Only after you saw the client and the ID. Another phone that the client uses now is signed out when this one opens.</Note>
      <Fields>{papers.fields(saving.within('files'))}<TextField label="Note" wide maxLength={300} value={f.note} onChange={(e) => set('note', e.target.value)} problem={saving.at('note')} /></Fields>
    </Form>
  );
}

const block = 'devices.registration.block';
function Block({ of, done }: Known) {
  const { id, version } = of.registration;
  const { f, set } = useForm({ reason: '' as keyof typeof blocks | '', checked_by: '' as Schemas['PhoneChecked'] | '', note: '' }, block);
  const saving = useSaving(block);
  return (
    <>
      <Form right={block} atOnce action="Block this phone" saving={saving} fields={['reason', 'checked_by', 'note']} onSave={async () => {
        if (!f.reason) return saving.miss('reason');
        if (!f.checked_by) return saving.miss('checked_by');
        const body = { version, reason: f.reason, checked_by: f.checked_by, note: f.note.trim() || undefined };
        if (await saving.save(body, (header) => core.POST('/phone-registrations/{id}/block', { params: { path: { id }, header }, body }))) done();
      }}>
        <Note tone="wait">Works at once, because it protects the client. A second person looks at it afterwards. The client is signed out on this phone.</Note>
        <Fields>
          <SelectField label="What happened" required value={f.reason} onChange={(e) => set('reason', e.target.value as typeof f.reason)} options={[{ value: '', name: 'Choose' }, ...options(blocks)]} problem={saving.at('reason')} />
          <SelectField label="How the client was checked" required value={f.checked_by} onChange={(e) => set('checked_by', e.target.value as typeof f.checked_by)} options={[{ value: '', name: 'Choose' }, ...options(checks)]} problem={saving.at('checked_by')} />
          <TextField label="Note" wide maxLength={300} value={f.note} onChange={(e) => set('note', e.target.value)} problem={saving.at('note')} />
        </Fields>
      </Form>
      <Card title="What still works after the block"><Details items={[['Sign in and payments in the app', 'No'], ['Money that comes in', 'Yes'], ['Everything at a branch', 'Yes']]} /></Card>
    </>
  );
}
