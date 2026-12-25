'use client';

import Link from 'next/link';
import { useState } from 'react';
import { Button, Card, Chip, Fields, Figures, FindField, Note, PageHead, Pager, Pills, SelectField, Table, Tabs, TextField, Tools, type Choice } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { core } from '@binas/staff-web/core';
import { corrected } from '@binas/staff-web/correcting';
import { checkersText } from '@binas/staff-web/checkers';
import { findOffices, findUsers, useForm, useLoad, usePages, useSaving } from '@binas/staff-web/data';
import { Can, useRights } from '@binas/staff-web/me';
import { newId } from '@binas/staff-web/new-id';
import { Form, fullDay, Loaded } from '@binas/staff-web/parts';
import { some } from '@binas/staff-web/requests';
import { NumberField } from '../../../shared/security';
import { AtTheCounter } from './counter';

export function MakerAndChecker() {
  const { sees } = useRights();
  const [at, setAt] = useState<number>();
  const items = [
    ...(sees('approvals.rule.view') ? [{ name: 'Who checks', content: <Checks /> }, { name: 'Stop first', content: <StopFirst /> }] : []),
    ...(sees('counter.rule.view') ? [{ name: 'At the counter', content: <AtTheCounter /> }] : []),
    ...(sees('approvals.times.view') ? [{ name: 'Waiting time', content: <Times /> }] : []),
    ...(sees('approvals.stand_in.view') ? [{ name: 'Stand in', content: <StandIns /> }] : []),
    ...(sees('approvals.report.view') ? [{ name: 'Report', content: <Report /> }] : []),
  ];
  // A request about the amounts of the counter is corrected in its own tab.
  const open = at ?? Math.max(0, corrected('counter.rule.save') ? items.findIndex((i) => i.name === 'At the counter') : 0);
  return (
    <>
      <PageHead title="Maker and checker" crumb="Users" />
      <Tabs label="Maker and checker" open={open} onOpen={setAt} items={items} />
    </>
  );
}

const useRules = () => useLoad('rules', (signal) => core.GET('/approval-rules', { signal }));

const Right = ({ check: c }: { check: Schemas['ApprovalCheck'] }) => (
  <>One person with the right to check {c.checkers === 0 ? <Chip tone="bad">Nobody has it</Chip> : <span className="soft">({c.checkers === 1 ? '1 person has it' : `${c.checkers} people have it`})</span>}</>
);

function Checks() {
  const rules = useRules();
  const [group, setGroup] = useState('');
  return (
    <>
      <p className="soft">Every action that changes data or moves money waits for a second person. That cannot be switched off. Here you decide who the second person is, and when it takes two or three. An action that a new release brings starts with a checker.</p>
      <Loaded from={rules}>{({ actions, rules: all }) => {
        const before = actions.filter((a) => a.check === 'before');
        const groups = [...new Set(before.map((a) => a.group))];
        const open = group || groups[0] || '';
        type Line = { check: Schemas['ApprovalCheck']; rule?: Schemas['ApprovalRule']; from: string; who?: Schemas['ApprovalWho'][] };
        const lines = before.filter((a) => a.group === open).flatMap((check): Line[] => {
          const own = all.filter((r) => r.action === check.action && r.counts).flatMap((rule) => rule.steps.map((s) => ({ check, rule, from: s.from_amount, who: s.who })));
          return own.some((l) => !l.rule.office) ? own : [{ check, from: '0' }, ...own];
        });
        return (
          <>
            <Pills label="Kinds of actions" value={open} onChange={setGroup} options={groups.map((g) => ({ value: g, name: g }))} />
            <Table label="Who checks" rows={lines} rowKey={(l) => `${l.check.action} ${l.rule?.id ?? ''} ${l.from}`} columns={[
              { name: 'Action', cell: (l) => l.check.text },
              { name: 'Checker', cell: (l) => l.who ? checkersText(l.who) : <Right check={l.check} /> },
              { name: 'From amount', cell: (l) => l.check.check === 'small' && !l.rule ? 'Above the amount that needs no checker' : l.check.money ? <span className="num">{l.from}</span> : 'Any' },
              { name: 'Offices', cell: (l) => l.rule?.office?.name ?? 'All' },
              { name: '', cell: (l) => <Link className="button" aria-label={`Change who checks: ${l.check.text}`} href={`/administration/maker-and-checker/${l.check.action}`}>Change</Link> },
            ]} />
          </>
        );
      }}</Loaded>
      <Note>The maker is set in the role matrix with the level &quot;Make&quot;, the checker with &quot;Check&quot;. Nobody checks the own work, also not with a second username.</Note>
    </>
  );
}

function StopFirst() {
  const rules = useRules();
  return (
    <>
      <p className="soft">What is dangerous stops at once. A second person looks at it afterwards. To open it again always needs an approval.</p>
      <Loaded from={rules}>{({ actions }) => (
        <>
          <Table label="Stop first" rows={actions.filter((a) => a.check === 'afterwards')} rowKey={(a) => a.action} columns={[{ name: 'Action', cell: (a) => a.text }, { name: 'Checked afterwards by', cell: (a) => <Right check={a} /> }]} />
          <Card title="With an own second person">
            <p>These have their own way, so they are not sent for approval a second time.</p>
            <ul className="changes">{actions.filter((a) => a.check === 'apart').map((a) => <li key={a.action}>{a.text}</li>)}</ul>
          </Card>
        </>
      )}</Loaded>
    </>
  );
}

function Times() {
  const times = useLoad('times', (signal) => core.GET('/approval-times', { signal }));
  return <Loaded from={times}>{(t) => <TimesForm key={t.version} saved={t} again={times.again} />}</Loaded>;
}

function TimesForm({ saved, again }: { saved: Schemas['ApprovalTimesSaved']; again: () => void }) {
  const { f, set } = useForm(saved.times, 'approvals.times.save');
  const saving = useSaving();
  return (
    <Form right="approvals.times.save" title="When nobody answers" saving={saving} fields={[]} onSave={async () => {
      const body = { version: saved.version, times: f };
      if (await saving.save(body, (header) => core.PUT('/approval-times', { params: { header }, body }))) again();
    }}>
      <Fields>
        <NumberField label="Reminder after" unit="minutes" least={5} most={1440} value={f.remind_minutes} onChange={(n) => set('remind_minutes', n)} />
        <NumberField label="Then a higher office may answer, after" unit="minutes" least={10} most={4320} value={f.higher_minutes} onChange={(n) => set('higher_minutes', n)} hint="From the start of the request" />
        <NumberField label="The request ends after" unit="working days" least={1} most={30} value={f.end_days} onChange={(n) => set('end_days', n)} hint="Then nothing is changed" />
        <NumberField label="A stop must be checked within" unit="minutes" least={10} most={1440} value={f.stop_minutes} onChange={(n) => set('stop_minutes', n)} hint="Then a higher office gets an alert" />
      </Fields>
    </Form>
  );
}

type StandIn = Schemas['StandIn'];

function StandIns() {
  const pages = usePages('stand-ins');
  const list = useLoad(`stand-ins${pages.cursor}`, (signal) => core.GET('/stand-ins', { params: { query: { cursor: pages.cursor, limit: 25 } }, signal }));
  const [edit, setEdit] = useState<StandIn | 'new'>();
  return (
    <>
      <p className="soft">Somebody checks for a person who is away, with that person&apos;s rights to check, for some days. Every answer shows both names.</p>
      {!edit && <Can make="approvals.stand_in.save"><div className="row"><Button onClick={() => setEdit('new')}>Add a stand in</Button></div></Can>}
      {edit && <StandInForm key={edit === 'new' ? 'new' : edit.id} standIn={edit === 'new' ? undefined : edit} cancel={() => setEdit(undefined)} done={() => { setEdit(undefined); list.again(); }} />}
      <Table label="Stand in" rows={list.data?.items} rowKey={(s) => s.id} problem={list.problem?.text} empty="Nobody checks for somebody else." columns={[
        { name: 'Away', cell: (s) => s.away.name }, { name: 'Checks for them', cell: (s) => s.user.name },
        { name: 'Days', cell: (s) => `${fullDay(s.starts_on)} to ${fullDay(s.ends_on)}` }, { name: 'Reason', cell: (s) => s.reason },
        { name: 'Status', cell: (s) => s.status === 'disabled' ? <Chip tone="off">Ended</Chip> : s.counts ? <Chip tone="good">Now</Chip> : <Chip>Not today</Chip> },
        { name: '', cell: (s) => <Can make="approvals.stand_in.save"><Button aria-label={`Edit the stand in for ${s.away.name}`} onClick={() => setEdit(s)}>Edit</Button></Can> },
      ]} />
      {(pages.previous || list.data?.next) && list.data && <Pager from={pages.page * 25 + 1} shown={list.data.items.length} thing="lines" onPrevious={pages.previous} onNext={pages.next(list.data.next)} />}
    </>
  );
}

function StandInForm({ standIn: s, cancel, done }: { standIn?: StandIn; cancel: () => void; done: () => void }) {
  const [id] = useState(() => s?.id ?? newId());
  const { f, set } = useForm({ away: s?.away as Choice | undefined, user: s?.user as Choice | undefined, starts_on: s?.starts_on ?? '', ends_on: s?.ends_on ?? '', reason: s?.reason ?? '', status: s?.status ?? ('active' as const) }, 'approvals.stand_in.save');
  const saving = useSaving();
  const { at } = saving;
  return (
    <Form right="approvals.stand_in.save" title={s ? 'Edit the stand in' : 'New stand in'} saving={saving} fields={['away_id', 'user_id', 'starts_on', 'ends_on', 'reason']} onCancel={cancel} onSave={async () => {
      const { away, user, ...rest } = f;
      const body = { ...rest, version: s?.version ?? 0, away_id: away?.id ?? '', user_id: user?.id ?? '' };
      if (await saving.save({ id, ...body }, (header) => core.PUT('/stand-ins/{id}', { params: { path: { id }, header }, body }))) done();
    }}>
      <Fields>
        <FindField label="Who is away" required value={f.away} onChange={(c) => set('away', c)} find={findUsers} problem={at('away_id')} />
        <FindField label="Who checks for them" required value={f.user} onChange={(c) => set('user', c)} find={findUsers} problem={at('user_id')} />
        <TextField label="From" type="date" required value={f.starts_on} onChange={(e) => set('starts_on', e.target.value)} problem={at('starts_on')} />
        <TextField label="Until" type="date" required value={f.ends_on} onChange={(e) => set('ends_on', e.target.value)} problem={at('ends_on')} hint="At most three months" />
        <TextField label="Reason" required maxLength={300} value={f.reason} onChange={(e) => set('reason', e.target.value)} problem={at('reason')} />
        {s && <SelectField label="Status" value={f.status} onChange={(e) => set('status', e.target.value as 'active')} options={[{ value: 'active', name: 'Active' }, { value: 'disabled', name: 'Ended' }]} />}
      </Fields>
    </Form>
  );
}

function Report() {
  const [from, setFrom] = useState('');
  const [until, setUntil] = useState('');
  const [below, setBelow] = useState<Choice>();
  const query = { from: from || undefined, until: until || undefined, below: below?.id };
  const report = useLoad(JSON.stringify(query), (signal) => core.GET('/approval-report', { params: { query }, signal }));
  return (
    <>
      <Tools>
        <FindField hideLabel label="Office" placeholder="All offices" value={below} onChange={setBelow} find={findOffices} />
      </Tools>
      <Fields>
        <TextField label="From" type="date" value={from} onChange={(e) => setFrom(e.target.value)} hint="Empty means the last 7 days" />
        <TextField label="Until" type="date" value={until} onChange={(e) => setUntil(e.target.value)} hint="Empty means today" />
      </Fields>
      <Loaded from={report}>{({ all, actions, pairs }) => (
        <>
          <Figures items={[
            { name: 'Requests', value: String(all.asked) }, { name: 'Approved', value: String(all.approved) }, { name: 'Rejected', value: String(all.rejected) },
            { name: 'Sent back', value: String(all.sent_back) }, { name: 'Half were answered within', value: all.middle_minutes === undefined ? 'None yet' : some(all.middle_minutes, 'minute') },
          ]} />
          <Table label="By action" rows={actions} rowKey={(a) => a.text} empty="No request in these days." columns={[
            { name: 'Action', cell: (a) => a.text }, ...([['Requests', 'asked'], ['Approved', 'approved'], ['Rejected', 'rejected'], ['Sent back', 'sent_back'], ['Taken back', 'taken_back'], ['Ended', 'ended'], ['Waiting', 'waiting']] as const)
              .map(([name, key]) => ({ name, right: true, cell: (a: (typeof actions)[number]) => a.counts[key] })),
          ]} />
          <Table label="Who checks whom" rows={pairs} rowKey={(p) => p.maker + p.checker} empty="No answer in these days." columns={[
            { name: 'Maker', cell: (p) => p.maker }, { name: 'Checker', cell: (p) => p.checker }, { name: 'Answers', right: true, cell: (p) => p.answers }, { name: 'Rejected or sent back', right: true, cell: (p) => p.refused },
          ]} />
        </>
      )}</Loaded>
    </>
  );
}
