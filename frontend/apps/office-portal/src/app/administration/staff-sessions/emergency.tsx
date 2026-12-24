'use client';

import { useState } from 'react';
import { Button, Chip, Confirm, Fields, FindField, Note, Pager, SelectField, Table, TextArea, type Choice, type Tone } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { core } from '../../../core';
import { useForm, useLoad, usePages, useSaving } from '../../../shared/data';
import { useRights } from '../../../shared/me';
import { newId } from '../../../shared/new-id';
import { Form, fullTime, Loaded } from '../../../shared/parts';
import { useMatrix } from '../../../shared/rights';
import { NumberField } from '../../../shared/security';

type Emergency = Schemas['Emergency'];
const states: Record<Emergency['state'], [string, Tone]> = { waiting: ['Waits for two people', 'wait'], active: ['Active', 'good'], over: ['Over', 'off'], refused: ['Refused', 'bad'], too_late: ['Not answered in time', 'off'] };

const findUsers = async (text: string, signal: AbortSignal): Promise<Choice[]> => {
  const { data } = await core.GET('/users', { params: { query: { search: text, state: 'active', limit: 8 } }, signal });
  if (!data) throw new Error('no answer');
  return data.items.map((u) => ({ id: u.id, name: u.name, note: `${u.username}, ${u.office.name}` }));
};

export function EmergencyAccess() {
  const pages = usePages('emergency');
  const list = useLoad(`emergency${pages.cursor}`, (signal) => core.GET('/emergency-access', { params: { query: { cursor: pages.cursor } }, signal }));
  const [asking, setAsking] = useState(false);
  const [ask, setAsk] = useState<{ of: Emergency; what: 'agree' | 'refuse' | 'end' }>();
  const saving = useSaving();
  const { makes } = useRights();
  const run = async () => {
    if (!ask) return;
    const path = { id: ask.of.id };
    await saving.save({ ...path, what: ask.what }, (header) => ask.what === 'end'
      ? core.POST('/emergency-access/{id}/end', { params: { path, header } })
      : core.POST('/emergency-access/{id}/answer', { params: { path, header }, body: { agree: ask.what === 'agree' } }));
    setAsk(undefined);
    list.again();
  };
  return (
    <>
      <Note>One right for a few hours, when something cannot wait. It starts when two other people agree, ends by itself, and everything done with it is in the audit trail.</Note>
      {makes('access.emergency.ask') && !asking && <div className="row"><Button onClick={() => setAsking(true)}>Ask for emergency access</Button></div>}
      {asking && <Ask done={() => { setAsking(false); list.again(); }} cancel={() => setAsking(false)} />}
      {saving.problem && <Note tone="bad">{saving.problem.text}</Note>}
      <Table label="Emergency access" rows={list.data?.items} rowKey={(e) => e.id} problem={list.problem?.text} empty="Nobody asked yet." columns={[
        { name: 'For', cell: (e) => e.user.name },
        { name: 'Right', cell: (e) => <>{e.action_text}<br /><span className="soft">{e.why}</span></> },
        { name: 'Asked', cell: (e) => <>{fullTime(e.asked_at)}<br /><span className="soft">{e.asked_by}</span></> },
        { name: 'Time', cell: (e) => e.starts_at && e.ends_at ? `${fullTime(e.starts_at)} to ${fullTime(e.ends_at)}` : `${e.hours} hours` },
        { name: 'Agreed', cell: (e) => e.agreed_by.join(', ') || 'Nobody yet' },
        { name: 'Used', right: true, cell: (e) => e.changes },
        { name: 'Status', cell: (e) => <Chip tone={states[e.state][1]}>{states[e.state][0]}</Chip> },
        { name: '', cell: (e) => (
          <div className="row">
            {e.may_answer && makes('access.emergency.agree') && <>
              <Button aria-label={`Agree for ${e.user.name}`} onClick={() => setAsk({ of: e, what: 'agree' })}>Agree</Button>
              <Button aria-label={`Refuse for ${e.user.name}`} onClick={() => setAsk({ of: e, what: 'refuse' })}>Refuse</Button>
            </>}
            {(e.state === 'active' || e.state === 'waiting') && makes('access.emergency.ask') && <Button look="danger" aria-label={`End for ${e.user.name}`} onClick={() => setAsk({ of: e, what: 'end' })}>End</Button>}
          </div>
        ) },
      ]} />
      {list.data && (pages.previous || list.data.next) && <Pager from={pages.page * 50 + 1} shown={list.data.items.length} thing="requests" onPrevious={pages.previous} onNext={pages.next(list.data.next)} />}
      <Confirm open={ask !== undefined} title={{ agree: 'Agree?', refuse: 'Refuse?', end: 'End it now?' }[ask?.what ?? 'end']} action={{ agree: 'Agree', refuse: 'Refuse', end: 'End it' }[ask?.what ?? 'end']}
        danger={ask?.what !== 'agree'} busy={saving.busy} onClose={() => setAsk(undefined)} onConfirm={() => void run()}>
        <p>{ask?.of.user.name}: {ask?.of.action_text}, {ask?.of.hours} hours. {ask?.of.why}</p>
      </Confirm>
    </>
  );
}

function Ask({ done, cancel }: { done: () => void; cancel: () => void }) {
  const matrix = useMatrix();
  const [id] = useState(newId);
  const { f, set } = useForm({ user: undefined as Choice | undefined, action: '', hours: 2, why: '' });
  const saving = useSaving();
  return (
    <Loaded from={matrix}>{(m) => (
      <Form right="access.emergency.ask" action="Ask two people" title="Ask for emergency access" saving={saving} fields={['user_id', 'action', 'why']} onCancel={cancel} onSave={async () => {
        const body = { user_id: f.user?.id ?? '', action: f.action, hours: f.hours, why: f.why };
        if (await saving.save({ id, ...body }, (header) => core.PUT('/emergency-access/{id}', { params: { path: { id }, header }, body }))) done();
      }}>
        <Fields>
          <FindField label="User" required value={f.user} onChange={(c) => set('user', c)} find={findUsers} problem={saving.at('user_id')} />
          <SelectField label="Right" required value={f.action} onChange={(e) => set('action', e.target.value)} problem={saving.at('action')} options={[{ value: '', name: 'Choose' }, ...m.actions.filter((a) => a.emergency).map((a) => ({ value: a.action, name: `${a.group}: ${a.text}` }))]} />
          <NumberField label="Hours" least={1} most={12} value={f.hours} onChange={(n) => set('hours', n)} />
          <TextArea label="Why" required maxLength={300} rows={2} value={f.why} onChange={(e) => set('why', e.target.value)} problem={saving.at('why')} />
        </Fields>
      </Form>
    )}</Loaded>
  );
}
