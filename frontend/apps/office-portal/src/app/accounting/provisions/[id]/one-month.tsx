'use client';

import Link from 'next/link';
import { useSearchParams } from 'next/navigation';
import { useState } from 'react';
import { Button, Card, Chip, Details, Fields, Figures, FindField, Note, PageHead, SelectField, Table, Tabs, type Choice } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { amount, change, isNothing, plus } from '@binas/staff-web/amounts';
import { core } from '@binas/staff-web/core';
import { correctedHere } from '@binas/staff-web/correcting';
import { findOffices, useLoad, usePages, useSaving } from '@binas/staff-web/data';
import { CurrencyField, useCurrencies } from '@binas/staff-web/ledger';
import { useRights } from '@binas/staff-web/me';
import { Form, fullDay, Loaded, NewestFirst, SentForApproval } from '@binas/staff-web/parts';
import { home, StateOf, ways, type Way } from '../provisions';

type Full = Schemas['ProvisionMonthFull'];
type Group = Schemas['ProvisionGroup'];
type Asked = { id: string; currency: string; below?: string };
const book = 'provisions.entry.make';
const again = 'provisions.month.again';

const stages: Record<string, string> = { 1: 'Stage 1, as expected', 2: 'Stage 2, more risk', 3: 'Stage 3, in default' };
const groupName = (way: Way, name = '') => (!name ? 'Without a rule' : way === 'own' ? stages[name] ?? name : name);
const days = (g: Group) => (g.from === undefined ? '' : g.to === undefined ? `${g.from} and more` : `${g.from} to ${g.to}`);
const signed = (text: string) => (isNothing(text) || text.startsWith('-') ? amount(text) : `+${amount(text)}`);

const inTheWay: Record<Full['problems'][number], string> = {
  working: 'The loans are being worked out. Look again in some minutes.',
  without: 'For some loans no rule says what is put aside. Add them to the provisioning criteria, then work the month out again.',
  later_booked: 'A later month is booked already, so this one stays as it is.',
};

export function OneMonth({ id }: { id: string }) {
  const currencies = useCurrencies();
  const [chosen, setCurrency] = useState(useSearchParams().get('currency') ?? '');
  const [below, setBelow] = useState<Choice>();
  const currency = chosen || currencies.items[0]?.code || '';
  const asked = { id, currency, below: below?.id };
  const month = useLoad<Full>(`provisions ${JSON.stringify(asked)}`, async (signal) => (currency ? core.GET('/provisions/months/{id}', { params: { path: { id }, query: { currency, below: below?.id } }, signal }) : {}));
  return (
    <>
      <PageHead title={month.data ? `Provisions, ${fullDay(month.data.month.ends_on)}` : 'Provisions'} crumb={<Link href={home}>Provisions</Link>} />
      <Fields>
        <FindField label="Office" placeholder="All offices of your role" value={below} onChange={setBelow} find={findOffices} hint="With all offices below it" />
        {currencies.items.length > 1 && <CurrencyField of={currencies} value={currency} onChange={setCurrency} />}
      </Fields>
      <Loaded from={month}>{(m) => <Whole key={m.month.version} of={m} asked={asked} done={month.again} />}</Loaded>
    </>
  );
}

function Whole({ of: m, asked, done }: { of: Full; asked: Asked; done: () => void }) {
  const { makes, sees } = useRights();
  const { month } = m;
  const [ask, setAsk] = useState<typeof book | typeof again | undefined>(() => {
    const back = correctedHere()?.action;
    return back === book || back === again ? back : undefined;
  });
  const [open, setOpen] = useState(0);
  const [loansOf, setLoansOf] = useState<{ way: Way; group?: string }>({ way: month.way ?? m.setting.way });
  const show = (way: Way) => (g: Group) => { setLoansOf({ way, group: g.name }); setOpen(3); };
  const way = month.way ?? m.setting.way;
  const booked = month.state === 'booked';
  return (
    <>
      <Figures items={[
        { name: 'Principal of all loans', value: amount(month.balance), note: `${amount(String(month.loans))} loans` },
        { name: 'By days late', value: amount(month.regulator), note: way === 'regulator' ? 'Goes into the books' : 'Only shown' },
        { name: 'Expected loss', value: amount(month.own), note: way === 'own' ? 'Goes into the books' : 'Only shown' },
        { name: booked ? 'Was booked' : 'To book', value: signed(m.to_book), note: `Before: ${amount(m.before)}` },
      ]} />
      <Card title="The entry" right={<StateOf of={month} />}>
        <Details items={[
          ['What goes into the books', ways[way]],
          ['On the first day of the next month', (month.taken_back ?? m.setting.take_back) ? 'The whole sum is taken back' : 'Nothing. The next month books only its change'],
          ...(month.booked_on ? [['Booked on', fullDay(month.booked_on)] as [string, string]] : []),
        ]} />
        {m.waits ? <Note tone="wait"><SentForApproval of={m.waits} /></Note> : !booked && (
          <>
            {m.problems.map((p) => <Note key={p} tone="wait">{inTheWay[p]}{p === 'without' && sees('products.risk.view') && <> <Link href="/administration/all-products/provisioning">Look at the criteria</Link></>}</Note>)}
            {!ask && month.state === 'ready' && (
              <div className="row">
                {makes(book) && m.problems.length === 0 && <Button look="main" onClick={() => setAsk(book)}>Book the provisions</Button>}
                {makes(again) && <Button onClick={() => setAsk(again)}>Work out again</Button>}
              </div>
            )}
          </>
        )}
      </Card>
      {ask && !booked && !m.waits && <Ask key={ask} what={ask} of={m} currency={asked.currency} close={() => { setAsk(undefined); done(); }} />}
      <Tabs label="Provisions of this month" open={open} onOpen={setOpen} items={[
        { name: 'By days late', content: <Groups way="regulator" rows={m.by_days} compared={m.compared_with} show={show('regulator')} /> },
        { name: 'Expected loss', content: <Groups way="own" rows={m.by_stage} compared={m.compared_with} show={show('own')} /> },
        { name: 'Offices', content: <Offices of={m} way={way} /> },
        { name: 'Loans', content: <Loans key={JSON.stringify([asked, loansOf])} asked={asked} of={m} first={loansOf} /> },
      ]} />
    </>
  );
}

function Ask({ what, of: { month, setting, to_book: sum }, currency, close }: { what: typeof book | typeof again; of: Full; currency: string; close: () => void }) {
  const saving = useSaving();
  const booking = what === book;
  return (
    <Form right={what} title={booking ? 'Book the provisions' : 'Work out again'} saving={saving} fields={[]} onCancel={close} onSave={async () => {
      const body = { version: month.version };
      const to = (header: Parameters<Parameters<typeof saving.save>[1]>[0]) => ({ params: { path: { id: month.id }, header }, body });
      if (await saving.save({ what, id: month.id, ...body }, (header) => (booking ? core.POST('/provisions/months/{id}/book', to(header)) : core.POST('/provisions/months/{id}/again', to(header))))) close();
    }}>
      {booking
        ? <p>All offices and all currencies are booked together on {fullDay(month.ends_on)}: {ways[setting.way].toLowerCase().replace('ifrs', 'IFRS')}. In {currency}, the offices shown here change by {signed(sum)}. A month is booked once and cannot be undone. The next month corrects it.</p>
        : <p>The loans stay as they were on {fullDay(month.ends_on)}. Only the rules of today are used on them. Do this after the provisioning criteria changed.</p>}
    </Form>
  );
}

function Groups({ way, rows, compared, show }: { way: Way; rows: Group[]; compared?: string; show: (g: Group) => void }) {
  const zero = '0.00';
  const all = (of: (g: Group) => string) => rows.reduce((sum, g) => plus(sum, of(g)), rows[0] ? change(of(rows[0]), of(rows[0])) : zero);
  const regulator = way === 'regulator';
  return (
    <>
      <Note>{regulator ? 'A percentage of what the client still owes, by the days that the loan is late. Security is taken off only when the criteria say so.' : 'What the institution expects to lose: one year ahead in stage 1, the whole life of the loan in stages 2 and 3. Interest that is in the books counts too.'}</Note>
      <Table label={ways[way]} rows={rows} rowKey={(g) => `${g.name} ${g.from}`} empty="No loan in these offices." columns={[
        { name: regulator ? 'Category' : 'Stage', cell: (g) => <button type="button" className="text-button" onClick={() => show(g)}>{groupName(way, g.name)}</button> },
        ...(regulator ? [{ name: 'Days late', cell: days }, { name: 'Percent', right: true, cell: (g: Group) => g.rate && `${g.rate}%` }] : []),
        { name: 'Loans', right: true, cell: (g) => amount(String(g.loans)) },
        { name: regulator ? 'Principal' : 'With interest', right: true, cell: (g) => amount(g.balance) },
        { name: 'Security', right: true, cell: (g) => amount(g.security) },
        { name: 'Put aside', right: true, cell: (g) => amount(g.amount) },
        { name: compared ? `Since ${fullDay(compared)}` : 'Change', right: true, cell: (g) => signed(g.change) },
      ]} total={['Total', ...(regulator ? ['', ''] : []), amount(String(rows.reduce((n, g) => n + g.loans, 0))), amount(all((g) => g.balance)), amount(all((g) => g.security)), amount(all((g) => g.amount)), signed(all((g) => g.change))]} />
    </>
  );
}

function Offices({ of: { offices, month }, way }: { of: Full; way: Way }) {
  return (
    <Table label="Provisions by office" rows={offices} rowKey={(o) => o.office.id} empty="No loan in these offices." columns={[
      { name: 'Office', cell: (o) => o.office.name },
      { name: 'Loans', right: true, cell: (o) => amount(String(o.loans)) },
      { name: 'Principal', right: true, cell: (o) => amount(o.balance) },
      { name: 'By days late', right: true, cell: (o) => (way === 'regulator' ? <strong>{amount(o.regulator)}</strong> : amount(o.regulator)) },
      { name: 'Expected loss', right: true, cell: (o) => (way === 'own' ? <strong>{amount(o.own)}</strong> : amount(o.own)) },
      ...(month.state === 'booked' ? [{ name: 'Entry', cell: (o: Full['offices'][number]) => (o.entry ? <Link href={`/accounting/entries/${o.entry.id}`}>Entry {o.entry.number}</Link> : 'No change') }] : []),
    ]} />
  );
}

function Loans({ asked: { id, currency, below }, of: m, first }: { asked: Asked; of: Full; first: { way: Way; group?: string } }) {
  const { sees } = useRights();
  const [way, setWay] = useState(first.way);
  const [group, setGroup] = useState(first.group);
  const groups = way === 'own' ? m.by_stage : m.by_days;
  const query = { currency, below, way, group };
  const key = JSON.stringify(query);
  const pages = usePages(key);
  const list = useLoad(`provision loans ${id} ${key} ${pages.cursor}`, (signal) => core.GET('/provisions/months/{id}/loans', { params: { path: { id }, query: { ...query, cursor: pages.cursor } }, signal }));
  return (
    <>
      <Fields>
        <SelectField label="Worked out" value={way} onChange={(e) => { setWay(e.target.value as Way); setGroup(undefined); }} options={Object.entries(ways).map(([value, name]) => ({ value, name }))} />
        <SelectField label={way === 'own' ? 'Stage' : 'Category'} value={group === undefined ? 'all' : `=${group}`} onChange={(e) => setGroup(e.target.value === 'all' ? undefined : e.target.value.slice(1))}
          options={[{ value: 'all', name: 'All loans' }, ...groups.map((g) => ({ value: `=${g.name}`, name: groupName(way, g.name) }))]} />
      </Fields>
      <Table label="Loans behind the sum" rows={list.data?.items} rowKey={(l) => l.id} problem={list.problem?.text} empty="No loan fits." columns={[
        { name: 'Loan', cell: (l) => (sees('loans.account.view') ? <Link href={`/back-office/loans/${l.id}`}>{l.number}</Link> : l.number) },
        { name: 'Office', cell: (l) => l.office.name },
        { name: 'Product', cell: (l) => l.product.name },
        { name: 'Days late', right: true, cell: (l) => String(l.late_days) },
        { name: way === 'own' ? 'Stage' : 'Category', cell: (l) => (l.group ? groupName(way, l.group) : <Chip tone="bad">Without a rule</Chip>) },
        ...(way === 'own' ? [] : [{ name: 'Percent', right: true, cell: (l: Schemas['ProvisionLoan']) => l.rate && `${l.rate}%` }]),
        { name: way === 'own' ? 'With interest' : 'Principal', right: true, cell: (l) => amount(l.balance) },
        { name: 'Security', right: true, cell: (l) => amount(l.security) },
        { name: 'Put aside', right: true, cell: (l) => amount(l.amount) },
      ]} />
      <NewestFirst pages={pages} next={list.data?.next} order="The oldest loans first" />
    </>
  );
}
