'use client';

import Link from 'next/link';
import type { ReactNode } from 'react';
import { Button, Card, Details, Fields, FindField, PageHead, TextField, type Choice } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { core } from '@binas/staff-web/core';
import { amount, minus, money, sides, typed } from '@binas/staff-web/amounts';
import { findStaff, useForm, useLoad, useSaving } from '@binas/staff-web/data';
import { AccountField, takes, useChart, type Account } from '@binas/staff-web/ledger';
import { Can } from '@binas/staff-web/me';
import { Form, fullDay, Loaded } from '@binas/staff-web/parts';
import { some } from '@binas/staff-web/requests';
import { directions, StateOf, type Item } from '../suspense';

type Props = { of: Item; done: () => void };
const entry = (e: Schemas['LedgerBooked']) => <Link href={`/accounting/entries/${e.id}`}>Entry {e.number}</Link>;
const known = (name: string, value?: ReactNode): [string, ReactNode][] => (value ? [[name, value]] : []);

export function OneItem({ id }: { id: string }) {
  const item = useLoad(id, (signal) => core.GET('/ledger/suspense/{id}', { params: { path: { id } }, signal }));
  const chart = useChart();
  return (
    <Loaded from={item}>{(i) => (
      <>
        <PageHead title={money(i)} crumb={<Link href="/accounting/suspense">Suspense</Link>} />
        <Card title="Money not matched yet" right={<StateOf of={i} />}>
          <Details items={[
            ['What is known', i.known], ['Direction', directions[i.direction]], ['Office', i.office.name], ...known('Reference number', i.reference),
            [i.direction === 'in' ? 'Where the money lies' : 'Where the money went from', i.from_account.name], ['Since', fullDay(i.received_on)], [i.solved_on ? 'Waited' : 'Waits', some(i.days, 'day')],
            ['Looks after it', i.owner.name], ['Last day', fullDay(i.due_on)], ['Booked', entry(i.entry)],
            ...known('Matched on', i.solved_on && fullDay(i.solved_on)), ...known('What it was', i.solution), ...known('Moved', i.solved_entry && entry(i.solved_entry)),
          ]} />
        </Card>
        {!i.solved_on && (
          <>
            <Can make="ledger.suspense.solve"><Loaded from={chart}>{({ items }) => <Solve key={i.version} of={i} accounts={items} done={item.again} />}</Loaded></Can>
            <Can make="ledger.suspense.save"><Change key={i.version} of={i} done={item.again} /></Can>
          </>
        )}
      </>
    )}</Loaded>
  );
}

const line: Schemas['LedgerPart'] = { account_id: '', amount: '' };

function Solve({ of: i, accounts, done }: Props & { accounts: Account[] }) {
  const { f, set } = useForm({ parts: [{ ...line, amount: i.amount }], comment: '' }, 'ledger.suspense.solve');
  const saving = useSaving();
  const { at } = saving;
  const decimals = i.amount.split('.')[1]?.length ?? 0;
  const sum = sides(f.parts.map((p) => p.amount), [i.amount], decimals);
  return (
    <Form right="ledger.suspense.solve" title="Move it to where it belongs" saving={saving} fields={['comment', ...f.parts.flatMap((_, n) => [`parts.${n}.account_id`, `parts.${n}.amount`])]} onSave={async () => {
      const wrong = f.parts.findIndex((p) => !p.account_id);
      if (wrong >= 0) return saving.miss(`parts.${wrong}.account_id`);
      const body = { version: i.version, parts: f.parts.map((p) => ({ ...p, amount: typed(p.amount) })), comment: f.comment };
      if (await saving.save({ id: i.id, ...body }, (header) => core.POST('/ledger/suspense/{id}/solve', { params: { path: { id: i.id }, header }, body }))) done();
    }}>
      {f.parts.map((p, n) => {
        const change = (more: Partial<typeof line>) => set('parts', f.parts.map((x, k) => (k === n ? { ...x, ...more } : x)));
        const name = f.parts.length > 1 ? ` ${n + 1}` : '';
        return (
          <div key={n} className="entry-line">
            <AccountField label={`Account${name}`} required accounts={accounts.filter(takes(i.direction === 'in' ? 'credit' : 'debit'))} value={p.account_id} onChange={(id) => change({ account_id: id ?? '' })} problem={at(`parts.${n}.account_id`)} />
            <TextField label={`Amount${name}`} required inputMode="decimal" autoComplete="off" value={p.amount} onChange={(e) => change({ amount: e.target.value })} problem={at(`parts.${n}.amount`)} />
            {f.parts.length > 1 && <Button onClick={() => set('parts', f.parts.filter((_, k) => k !== n))} aria-label={`Take out line ${n + 1}`}>Take out</Button>}
          </div>
        );
      })}
      <div className="row"><Button onClick={() => set('parts', [...f.parts, line])}>Divide the amount</Button></div>
      <p aria-live="polite" className="soft">{sum.equal ? `The parts are the whole amount of ${i.currency} ${amount(i.amount)}.` : `The parts are ${i.currency} ${sum.debit}, so ${minus(i.amount, sum.debit, decimals)} is still open.`}</p>
      <Fields><TextField label="What it was" wide required maxLength={300} value={f.comment} onChange={(e) => set('comment', e.target.value)} problem={at('comment')} /></Fields>
    </Form>
  );
}

function Change({ of: i, done }: Props) {
  const { f, set } = useForm({ owner: i.owner as Choice | undefined, due_on: i.due_on, known: i.known }, 'ledger.suspense.save');
  const saving = useSaving();
  const { at } = saving;
  return (
    <Form right="ledger.suspense.save" title="Who looks after it" saving={saving} fields={['owner_id', 'due_on', 'known']} onSave={async () => {
      if (!f.owner) return saving.miss('owner_id');
      const body = { version: i.version, owner_id: f.owner.id, due_on: f.due_on, known: f.known };
      if (await saving.save({ id: i.id, ...body }, (header) => core.PUT('/ledger/suspense/{id}', { params: { path: { id: i.id }, header }, body }))) done();
    }}>
      <Fields>
        <FindField label="Looks after it" required value={f.owner} onChange={(c) => set('owner', c)} find={findStaff} problem={at('owner_id')} hint="From the office or one above it" />
        <TextField label="Last day" type="date" required value={f.due_on} onChange={(e) => set('due_on', e.target.value)} problem={at('due_on')} />
        <TextField label="What is known" wide required maxLength={300} value={f.known} onChange={(e) => set('known', e.target.value)} problem={at('known')} />
      </Fields>
    </Form>
  );
}
