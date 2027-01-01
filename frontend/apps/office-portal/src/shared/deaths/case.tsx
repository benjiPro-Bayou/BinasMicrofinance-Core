'use client';

import Link from 'next/link';
import { useState } from 'react';
import { Card, Chip, Details, Figures, Note, PageHead, Table, Tabs } from '@binas/ui-web';
import { FileList } from '@binas/staff-web/clients/files';
import { placeOfClient } from '@binas/staff-web/clients/find';
import { core } from '@binas/staff-web/core';
import { correctedHere } from '@binas/staff-web/correcting';
import { useFresh, useLoad } from '@binas/staff-web/data';
import { placeOfLoan, some } from '@binas/staff-web/loans/words';
import { useRights } from '@binas/staff-web/me';
import { fullDay, fullTime, Loaded, SentForApproval } from '@binas/staff-web/parts';
import { Accounts } from './accounts';
import { Finish, Mistake } from './end';
import { Loans } from './loans';
import { home, stateOfLoan, states, type Full, type Known } from './words';

export function DeathPage({ id }: { id: string }) {
  const one = useLoad(id, (signal) => core.GET('/deaths/{id}', { params: { path: { id } }, signal }));
  useFresh(one.again);
  return <Loaded from={one}>{(d) => <One key={d.version} d={d} done={one.again} />}</Loaded>;
}

/** Which tab a request that was sent back belongs to. */
const tabOf = (address: string) => (address.includes('/loans/') ? 'Loans' : address.includes('/accounts/') ? 'Accounts' : address.endsWith('/end') ? 'Finish' : address.endsWith('/withdrawal') ? 'It was a mistake' : 'About');

function One({ d, done }: Known) {
  const { makes } = useRights();
  const { death } = d;
  const open = death.state === 'open';
  const may = open && !d.waits;
  const left = d.loans.filter((l) => l.loan.status === 'active').length;
  const tabs = [
    ...(d.loans.length ? [{ name: 'Loans', content: <Loans d={d} may={may} done={done} /> }] : []),
    ...(d.accounts.length ? [{ name: 'Accounts', content: <Accounts d={d} may={may} done={done} /> }] : []),
    ...(d.guarantees.length ? [{ name: 'Stood for others', content: <Guarantees d={d} /> }] : []),
    { name: 'About', content: <About d={d} /> },
    ...(may && makes('deaths.case.record') ? [{ name: 'Finish', content: <Finish d={d} done={done} /> }, ...(d.went ? [] : [{ name: 'It was a mistake', content: <Mistake d={d} done={done} /> }])] : []),
  ];
  const [tab, setTab] = useState(() => { const back = correctedHere(); return Math.max(0, back ? tabs.findIndex((t) => t.name === tabOf(back.address)) : 0); });
  return (
    <>
      <PageHead title={death.client.name} crumb={<><Link href={home}>Deaths</Link> / {death.office.name}</>}><Chip tone={states[death.state][1]}>{states[death.state][0]}</Chip></PageHead>
      <Figures items={[
        { name: 'Died on', value: fullDay(death.died_on), note: `Family: ${[d.family, d.relation].filter(Boolean).join(', ')}` },
        ...(open ? [{ name: 'Loans still open', value: String(left) }, { name: 'Accounts still here', value: String(d.accounts.length) }] : []),
      ]} />
      {d.waits && <Note tone="wait"><SentForApproval of={d.waits} /></Note>}
      {open && !d.waits && <Next d={d} />}
      {death.state === 'withdrawn' && <Note tone="wait">This was a mistake, and everything goes on as before. {d.reason}</Note>}
      <Tabs label="Death of a client" open={Math.min(tab, tabs.length - 1)} onOpen={setTab} items={tabs} />
    </>
  );
}

/** What comes next, in the order in which it can be done. */
function Next({ d }: { d: Full }) {
  const open = d.loans.filter((l) => l.loan.status === 'active');
  const nobody = open.filter((l) => stateOfLoan(l)[1] === 'bad').length, asked = open.filter((l) => l.claim?.state === 'asked').length;
  const steps = [
    ...(nobody ? [`Say who pays ${some(nobody, 'loan')}.`] : []),
    ...(asked ? [`Write down the answer of the insurer for ${some(asked, 'loan')}.`] : []),
    ...(open.length > nobody + asked ? [`${some(open.length - nobody - asked, 'loan')} must still be paid.`] : []),
    ...(d.guarantees.length ? [`${some(d.guarantees.length, 'loan')} of other clients ${d.guarantees.length === 1 ? 'needs' : 'need'} another guarantor.`] : []),
    ...(d.accounts.length ? [`Give ${some(d.accounts.length, 'account')} to the family or to the other owners.`] : []),
  ];
  return <Note tone={steps.length ? 'wait' : 'good'}>{steps.length ? steps.join(' ') : d.holds.length ? `Before the client is closed: ${d.holds.join(', ')}.` : 'Everything is done. The client can be closed under Finish.'}</Note>;
}

const Guarantees = ({ d }: { d: Full }) => (
  <>
    <p className="soft">The client stood for these loans. Find somebody else, and write it down on the page of the loan.</p>
    <Table label="Loans of others" rows={d.guarantees} rowKey={(g) => g.loan_id} columns={[
      { name: 'Loan', cell: (g) => <Link className="num" href={placeOfLoan(g.loan_id)}>{g.number}</Link> }, { name: 'Client', cell: (g) => <Link href={placeOfClient({ kind: 'person', id: g.client.id })}>{g.client.name}</Link> },
    ]} />
  </>
);

const About = ({ d }: { d: Full }) => (
  <Card title="About">
    <Details items={[
      ['Client', <Link key="client" href={placeOfClient({ kind: 'person', id: d.death.client.id })}>{d.death.client.name}</Link>],
      ['Died on', fullDay(d.death.died_on)], ['Who told us', d.told_by], ['Speaks for the family', [d.family, d.relation].filter(Boolean).join(', ')],
      ['Office', d.death.office.name], ['Written down', fullTime(d.death.written_at)], ...(d.note ? [['Note', d.note] as [string, string]] : []),
    ]} />
    <FileList from={{ death: d.death.id }} files={d.files} />
  </Card>
);
