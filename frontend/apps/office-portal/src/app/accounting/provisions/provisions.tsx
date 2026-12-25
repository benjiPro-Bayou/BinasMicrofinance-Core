'use client';

import Link from 'next/link';
import { useState } from 'react';
import { CheckField, Chip, Fields, Note, PageHead, SelectField, Table, Tabs, type Tone } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { amount } from '@binas/staff-web/amounts';
import { core } from '@binas/staff-web/core';
import { correctedHere } from '@binas/staff-web/correcting';
import { useForm, useLoad, usePages, useSaving } from '@binas/staff-web/data';
import { CurrencyField, useCurrencies } from '@binas/staff-web/ledger';
import { useRights } from '@binas/staff-web/me';
import { Form, fullDay, Loaded, NewestFirst } from '@binas/staff-web/parts';

export type Month = Schemas['ProvisionMonth'];
export type Way = Schemas['ProvisionWay'];
export const home = '/accounting/provisions';
export const ways: Record<Way, string> = { regulator: 'By days late, as the regulator says', own: 'Expected loss, the own estimate (IFRS 9)' };
const save = 'provisions.rule.save';

const states: Record<Month['state'], [string, Tone]> = { working: ['Being worked out', 'info'], ready: ['Not booked yet', 'wait'], booked: ['Booked', 'good'] };
export const StateOf = ({ of }: { of: Month }) => <Chip tone={states[of.state][1]}>{states[of.state][0]}</Chip>;

export function Provisions() {
  const { sees } = useRights();
  const [open, setOpen] = useState(() => (correctedHere()?.action === save ? 1 : 0));
  return (
    <>
      <PageHead title="Provisions" crumb="Period end" />
      <Tabs label="Provisions" open={open} onOpen={setOpen} items={[
        { name: 'Months', content: <Months /> },
        ...(sees('provisions.rule.view') ? [{ name: 'What is booked', content: <Rule /> }] : []),
      ]} />
    </>
  );
}

function Months() {
  const [chosen, setCurrency] = useState('');
  const currencies = useCurrencies();
  const currency = chosen || currencies.items[0]?.code || '';
  const pages = usePages(currency);
  const list = useLoad<Schemas['ProvisionMonthList']>(`provisions ${currency} ${pages.cursor}`, async (signal) => (currency ? core.GET('/provisions/months', { params: { query: { currency, cursor: pages.cursor } }, signal }) : {}));
  return (
    <>
      <Note>Money is put aside for loans that may not be paid back. At the end of each month the day end works it out in two ways. One of them is booked after two people looked at it.</Note>
      {currencies.items.length > 1 && <Fields><CurrencyField of={currencies} value={currency} onChange={setCurrency} /></Fields>}
      <Table label="Provisions by month" rows={list.data?.items} rowKey={(m) => m.id} problem={list.problem?.text} empty="No month yet. The first one comes with the day end of the last day of a month." columns={[
        { name: 'End of the month', cell: (m) => <Link href={`${home}/${m.id}?currency=${currency}`}>{fullDay(m.ends_on)}</Link> },
        { name: 'State', cell: (m) => <StateOf of={m} /> },
        { name: 'Loans', right: true, cell: (m) => amount(String(m.loans)) },
        { name: 'Principal', right: true, cell: (m) => amount(m.balance) },
        { name: 'By days late', right: true, cell: (m) => amount(m.regulator) },
        { name: 'Expected loss', right: true, cell: (m) => amount(m.own) },
        { name: 'What was booked', cell: (m) => m.way && (m.way === 'own' ? 'Expected loss' : 'By days late') },
        { name: 'Booked on', cell: (m) => m.booked_on && fullDay(m.booked_on) },
      ]} />
      <NewestFirst pages={pages} next={list.data?.next} />
    </>
  );
}

function Rule() {
  const rule = useLoad('provision rule', (signal) => core.GET('/provisions/rule', { signal }));
  return <Loaded from={rule}>{(r) => <RuleForm key={r.version} of={r} done={rule.again} />}</Loaded>;
}

function RuleForm({ of: r, done }: { of: Schemas['ProvisionSetting']; done: () => void }) {
  const { f, set } = useForm({ way: r.way, take_back: r.take_back, calendar: r.calendar }, save);
  const saving = useSaving();
  return (
    <Form right={save} title="What is booked, and when" saving={saving} fields={['way', 'calendar']} onSave={async () => {
      const body = { ...f, version: r.version };
      if (await saving.save(body, (header) => core.PUT('/provisions/rule', { params: { header }, body }))) done();
    }}>
      <Fields>
        <SelectField label="What goes into the books" value={f.way} onChange={(e) => set('way', e.target.value as Way)} problem={saving.at('way')} hint="The other one is only shown" options={Object.entries(ways).map(([value, name]) => ({ value, name }))} />
        <SelectField label="Whose months end" value={f.calendar} onChange={(e) => set('calendar', e.target.value as typeof f.calendar)} problem={saving.at('calendar')} hint="The last day of the year always counts"
          options={[{ value: 'gregorian', name: 'Gregorian calendar' }, { value: 'ethiopian', name: 'Ethiopian calendar' }]} />
      </Fields>
      <CheckField label="Take the entry back on the first day of the next month" checked={f.take_back} onChange={(e) => set('take_back', e.target.checked)} />
      <Note>{f.take_back ? 'Each month the whole sum is booked, and taken back one day later.' : 'Each month only the change since the last month is booked.'} The percentages and stages are in the <Link href="/administration/all-products/provisioning">provisioning criteria</Link>.</Note>
    </Form>
  );
}
