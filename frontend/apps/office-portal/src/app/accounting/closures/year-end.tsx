'use client';

import Link from 'next/link';
import type { ReactNode } from 'react';
import { Card, Chip, Details, Fields, Note, Table, TextField } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { core } from '@binas/staff-web/core';
import { money } from '@binas/staff-web/amounts';
import { useForm, useLoad, useSaving } from '@binas/staff-web/data';
import { accountName } from '@binas/staff-web/ledger';
import { Form, fullDay, Loaded } from '@binas/staff-web/parts';

type Year = Schemas['LedgerYear'];
type Step = Schemas['LedgerYearStep'];
const right = 'ledger.year.close';

const steps: Record<Step['step'], { name: string; todo: (y: Year) => ReactNode }> = {
  over: { name: 'The year is over', todo: (y) => `The business date must be after ${fullDay(y.ends_on)}.` },
  account: { name: 'There is an account for the results of old years', todo: () => <Link href="/accounting/activity-mappings">Choose it in the activity mappings</Link> },
  offices: { name: 'Every office is closed until the last day', todo: (y) => <Link href={`/accounting/closures?before=${y.ends_on}`}>Show the open offices</Link> },
  balanced: { name: 'Debit and credit are equal in every office', todo: () => 'An administrator must look at the check of the ledger.' },
  between: { name: 'Money between branches is zero over all', todo: () => <Link href="/accounting/suspense?tab=between">Look at the money between branches</Link> },
  provisions: { name: 'The provisions of the last day are booked', todo: () => <Link href="/accounting/provisions">Look at the provisions</Link> },
  suspense: { name: 'No money waits to be matched', todo: () => <Link href="/accounting/suspense">Look at the suspense items</Link> },
};
const sums = (y: Year) => y.results.map(money).join(', ') || 'Nothing was earned or spent';

export function YearEnd() {
  const years = useLoad('ledger years', (signal) => core.GET('/ledger/years', { signal }));
  return (
    <Loaded from={years}>{({ items, next, steps: needs }) => (
      <>
        {next ? <Next year={next} needs={needs} done={years.again} /> : <Note>No year can end yet. The first year begins with the first entry.</Note>}
        <Table label="Years that ended" rows={items} rowKey={(y) => y.ends_on} empty="No year ended yet." columns={[
          { name: 'Year', cell: (y) => `${fullDay(y.starts_on)} to ${fullDay(y.ends_on)}` },
          { name: 'Result', right: true, cell: sums },
          { name: 'Moved to', cell: (y) => accountName(y.account) },
          { name: 'Asked by', cell: (y) => y.by },
          { name: 'Comment', cell: (y) => y.comment },
        ]} />
      </>
    )}</Loaded>
  );
}

function Next({ year, needs, done }: { year: Year; needs: Step[]; done: () => void }) {
  const { f, set } = useForm({ comment: '' }, right);
  const saving = useSaving();
  const ready = needs.every((s) => s.done);
  return (
    <>
      <Card title="The next year to end"><Details items={[['Year', `${fullDay(year.starts_on)} to ${fullDay(year.ends_on)}`], ['Result until now', sums(year)], ...(year.account ? [['Goes to', accountName(year.account)] as [string, string]] : [])]} /></Card>
      <Table label="What the year needs before it can end" rows={needs} rowKey={(s) => s.step} columns={[
        { name: 'What the year needs', cell: (s) => steps[s.step].name },
        { name: 'State', cell: (s) => (s.done ? <Chip tone="good">Done</Chip> : <Chip tone="wait">{s.count > 0 ? `${s.count} in the way` : 'Not yet'}</Chip>) },
        { name: 'What to do', cell: (s) => !s.done && <>{s.names.length > 0 && `${s.names.join(', ')}. `}{steps[s.step].todo(year)}</> },
      ]} />
      <Form right={right} title="End the year" saving={saving} wrong={!ready} fields={['comment']} onSave={async () => {
        const body = { ends_on: year.ends_on, comment: f.comment };
        if (await saving.save(body, (header) => core.POST('/ledger/years', { params: { header }, body }))) done();
      }}>
        <p>Income and expense of every office start again at zero, and the result goes to the account for the results of old years. A year that ended is never opened again.</p>
        <Fields><TextField label="Comment" required maxLength={300} value={f.comment} onChange={(e) => set('comment', e.target.value)} problem={saving.at('comment')} /></Fields>
      </Form>
    </>
  );
}
