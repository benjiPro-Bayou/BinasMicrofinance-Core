'use client';

import Link from 'next/link';
import { useState } from 'react';
import { Card, Chip, Details, Fields, FindField, Note, PageHead, SelectField, TextField, type Choice } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { core } from '@binas/staff-web/core';
import { amount, money } from '@binas/staff-web/amounts';
import { corrected } from '@binas/staff-web/correcting';
import { findStaff, useForm, useLoad, useSaving } from '@binas/staff-web/data';
import { AccountField, takes, useChart, type Account } from '@binas/staff-web/ledger';
import { Can } from '@binas/staff-web/me';
import { Form, fullDay, Loaded } from '@binas/staff-web/parts';
import { some } from '@binas/staff-web/requests';
import { nameOf, signed, type Line } from '../../[id]/one-source';
import { home } from '../../partner-matching';

type Props = { of: Line; done: () => void };
const book = 'matching.line.book';

export function OneLine({ id }: { id: string }) {
  const line = useLoad(id, (signal) => core.GET('/matching/lines/{id}', { params: { path: { id } }, signal }));
  const chart = useChart();
  return (
    <Loaded from={line}>{({ line: l, proposals }) => (
      <>
        <PageHead title={nameOf(l)} crumb={<Link href={`${home}/${l.source.id}`}>{l.source.name}</Link>} />
        <Card title={l.side === 'statement' ? 'On the statement' : 'In the books'} right={l.match_id ? <Chip tone="good">Matched</Chip> : l.late ? <Chip tone="bad">Late</Chip> : <Chip tone="wait">Open</Chip>}>
          <Details items={[
            ['Amount', money(l)], ['Direction', l.direction === 'in' ? 'Money came in' : 'Money went out'], ['Date', fullDay(l.date)], ['Reference', l.reference ?? 'None'], ['Text', l.description || 'None'], ['Office', l.office.name],
            ...(l.entry ? [['Entry', <Link key="entry" href={`/accounting/entries/${l.entry.id}`}>{l.entry.number}</Link>] as [string, React.ReactNode]] : []),
            ...(l.match_id ? [['Matched', <Link key="match" href={`${home}/matches/${l.match_id}`}>See both sides</Link>] as [string, React.ReactNode]]
              : [['Waits', some(l.days, 'day')], ['Looks after it', l.owner.name], ['Last day', fullDay(l.due_on)]] as [string, React.ReactNode][]),
          ]} />
        </Card>
        {!l.match_id && (
          <>
            <Can make="matching.match.add"><Proposals key={`match ${l.version}`} of={l} others={proposals} done={line.again} /></Can>
            {l.side === 'statement' && <Can make={book}><Loaded from={chart}>{({ items }) => <Book key={`book ${l.version}`} of={l} accounts={items} done={line.again} />}</Loaded></Can>}
            <Can make="matching.line.save"><Change key={`owner ${l.version}`} of={l} done={line.again} /></Can>
          </>
        )}
      </>
    )}</Loaded>
  );
}

function Proposals({ of: l, others, done }: Props & { others: Line[] }) {
  const { f, set } = useForm({ other: others[0]?.id ?? '', comment: '' });
  const saving = useSaving();
  if (!others.length) return <Note>No line on the other side has this amount. You can choose several lines together on the page of <Link href={`${home}/${l.source.id}`}>{l.source.name}</Link>.</Note>;
  return (
    <Form right="matching.match.add" title="Match it with a line of the same amount" saving={saving} fields={['comment']} onSave={async () => {
      const body = { source_id: l.source.id, lines: [l.id, f.other], comment: f.comment };
      if (await saving.save(body, (header) => core.POST('/matching/matches', { params: { header }, body }))) done();
    }}>
      <Fields>
        <SelectField label="The other line" wide value={f.other} onChange={(e) => set('other', e.target.value)} options={others.map((o) => ({ value: o.id, name: [nameOf(o), fullDay(o.date), amount(signed(o)), o.reference, o.description].filter(Boolean).join(', ') }))} />
        <TextField label="Why they belong together" wide required maxLength={300} value={f.comment} onChange={(e) => set('comment', e.target.value)} problem={saving.at('comment')} />
      </Fields>
    </Form>
  );
}

const ways = { account: 'I know what it is', aside: 'Nobody knows yet, keep it under Suspense' };

function Book({ of: l, accounts, done }: Props & { accounts: Account[] }) {
  const { f, set } = useForm({ account_id: '', comment: '' }, book);
  const [way, setWay] = useState<keyof typeof ways>(() => { const sent = corrected(book)?.content; return sent && !sent.account_id ? 'aside' : 'account'; });
  const saving = useSaving();
  const { at } = saving;
  return (
    <Form right={book} title="Book it, because the books do not have it" saving={saving} fields={['account_id', 'comment']} onSave={async () => {
      if (way === 'account' && !f.account_id) return saving.miss('account_id');
      const body: Schemas['MatchingBookInput'] = { version: l.version, account_id: way === 'account' ? f.account_id : undefined, comment: f.comment };
      if (await saving.save({ id: l.id, ...body }, (header) => core.POST('/matching/lines/{id}/book', { params: { path: { id: l.id }, header }, body }))) done();
    }}>
      <Fields>
        <SelectField label="What it is" value={way} onChange={(e) => setWay(e.target.value as keyof typeof ways)} options={Object.entries(ways).map(([value, name]) => ({ value, name }))} />
        {way === 'account' && <AccountField label="Other account" required accounts={accounts.filter(takes(l.direction === 'in' ? 'credit' : 'debit'))} value={f.account_id} onChange={(id) => set('account_id', id ?? '')} problem={at('account_id')} />}
        <TextField label={way === 'account' ? 'What it was' : 'What is known'} wide required maxLength={300} value={f.comment} onChange={(e) => set('comment', e.target.value)} problem={at('comment')} />
      </Fields>
    </Form>
  );
}

function Change({ of: l, done }: Props) {
  const { f, set } = useForm({ owner: l.owner as Choice | undefined, due_on: l.due_on }, 'matching.line.save');
  const saving = useSaving();
  return (
    <Form right="matching.line.save" title="Who looks after it" saving={saving} fields={['owner_id', 'due_on']} onSave={async () => {
      if (!f.owner) return saving.miss('owner_id');
      const body = { version: l.version, owner_id: f.owner.id, due_on: f.due_on };
      if (await saving.save({ id: l.id, ...body }, (header) => core.PUT('/matching/lines/{id}', { params: { path: { id: l.id }, header }, body }))) done();
    }}>
      <Fields>
        <FindField label="Looks after it" required value={f.owner} onChange={(c) => set('owner', c)} find={findStaff} problem={saving.at('owner_id')} hint="From the office or one above it" />
        <TextField label="Last day" type="date" required value={f.due_on} onChange={(e) => set('due_on', e.target.value)} problem={saving.at('due_on')} />
      </Fields>
    </Form>
  );
}
