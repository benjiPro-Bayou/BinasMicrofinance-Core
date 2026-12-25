'use client';

import Link from 'next/link';
import { useState } from 'react';
import { Button, Card, Chip, Details, Figures, Note, PageHead, Table, Tabs } from '@binas/ui-web';
import { amount } from '@binas/staff-web/amounts';
import { FileList } from '@binas/staff-web/clients/files';
import { placeOfClient } from '@binas/staff-web/clients/find';
import { core } from '@binas/staff-web/core';
import { correctedHere } from '@binas/staff-web/correcting';
import { useFresh, useLoad } from '@binas/staff-web/data';
import { placeOfLoan, some } from '@binas/staff-web/loans/words';
import { useRights } from '@binas/staff-web/me';
import { fullDay, fullTime, Loaded, SentForApproval } from '@binas/staff-web/parts';
import { Contact, Decide, Letter } from './acts';
import { PromiseTable } from './list';
import { Court, Securities } from './security';
import { decisions, events, home, hows, letters, reasons, spoke, steps, ways, whos, type Full, type Known, type LateEvent } from './words';

export function LateLoanPage({ id }: { id: string }) {
  const one = useLoad(id, (signal) => core.GET('/late-loans/{id}', { params: { path: { id } }, signal }));
  useFresh(one.again);
  return <Loaded from={one}>{(a) => <One a={a} done={one.again} />}</Loaded>;
}

const tabOf: Record<string, string> = { 'recovery.letter.make': 'Letter', 'recovery.decision.make': 'Decision', 'recovery.court.save': 'Court', 'recovery.security.take': 'Security', 'recovery.security.sell': 'Security' };

function One({ a, done }: Known) {
  const { makes } = useRights();
  const { late: l, court } = a;
  const { loan } = l;
  const open = !l.waits;
  // What was sent is drawn again from the start when somebody did something else in between.
  const key = `${l.version} ${a.history.length}`;
  const tabs = [
    ...(makes('recovery.contact.make') ? [{ name: 'Contact', content: <Contact key={key} a={a} done={done} /> }] : []),
    { name: 'History', content: <History a={a} /> },
    ...(a.promises.length ? [{ name: 'Promises', content: <PromiseTable rows={a.promises} alone /> }] : []),
    ...(open && makes('recovery.letter.make') ? [{ name: 'Letter', content: <Letter key={key} a={a} done={done} /> }] : []),
    ...(open && makes('recovery.decision.make') ? [{ name: 'Decision', content: <Decide key={key} a={a} done={done} /> }] : []),
    ...(court || (open && makes('recovery.court.save')) ? [{ name: 'Court', content: <Court key={court?.version ?? 0} a={a} done={done} /> }] : []),
    ...(a.securities.length ? [{ name: 'Security', content: <Securities a={a} done={done} /> }] : []),
  ];
  const [tab, setTab] = useState(() => tabOf[correctedHere()?.action ?? ''] ?? tabs[0]!.name);
  const at = Math.max(0, tabs.findIndex((t) => t.name === tab));
  return (
    <>
      <div className="stack no-print">
        <PageHead title={loan.client.name} crumb={<><Link href={home}>Late loans</Link> / <span className="num">{loan.number}</span></>}>
          <Chip tone={l.lost || loan.late_days > 30 ? 'bad' : 'wait'}>{l.lost ? 'Written off' : some(loan.late_days, 'day') + ' late'}</Chip>
        </PageHead>
        <Figures items={[
          l.lost ? { name: 'Still owed', value: amount(l.owes ?? '0'), note: loan.currency } : { name: 'Past due', value: amount(loan.late), note: loan.currency },
          { name: 'Balance', value: amount(loan.balance), note: `Of a loan of ${amount(loan.amount)}` },
          { name: 'Next step', value: l.step ? steps[l.step.what] : 'None', note: l.step ? `${whos[l.step.who]}, ${l.step.from > a.day ? `from ${fullDay(l.step.from)}` : `until ${fullDay(l.step.before)}`}` : undefined },
          { name: 'Promises not kept', value: String(l.broken), note: l.promise ? `${amount(l.promise.amount)} promised for ${fullDay(l.promise.pay_on)}` : undefined },
        ]} />
        {l.waits && <Note tone="wait"><SentForApproval of={l.waits} /></Note>}
        {l.step && l.step.before < a.day && <Note tone="bad">The last day for the next step is over.</Note>}
        {l.complaint && <Note tone="wait">This client has an open complaint about a loan, so no letter goes out. <Link href="/back-office/complaints">Complaints</Link></Note>}
        <Card title="About"><Details items={[
          ['Client', <Link key="client" href={placeOfClient({ kind: 'person', id: loan.client.id })}>{loan.client.name}</Link>],
          ['Loan', <><Link key="loan" className="num" href={placeOfLoan(loan.id)}>{loan.number}</Link>, {loan.product.name}</>],
          ...(a.guarantors.length ? [['Stand for the loan', a.guarantors.map((g, n) => <span key={g.id}>{n > 0 && ', '}<Link href={placeOfClient({ kind: 'person', id: g.id })}>{g.name}</Link></span>)] as [string, React.ReactNode]] : []),
          ['Loan officer', loan.officer.name], ['Office', loan.office.name], ['Letters since it is late', String(a.letters)],
        ]} /></Card>
      </div>
      <Tabs label="Late loan" open={at} onOpen={(n) => setTab(tabs[n]!.name)} items={tabs} />
    </>
  );
}

function told(e: LateEvent): string {
  switch (e.what) {
    case 'contact': return [`${hows[e.how!]}${e.who ? `, ${spoke[e.who].toLowerCase()}` : ''}`, e.reason && reasons[e.reason]].filter(Boolean).join('. ');
    case 'letter': return `${letters[e.letter!]}, ${ways[e.way!]}`;
    case 'decision': return `${decisions[e.decision!]}${e.until ? ` until ${fullDay(e.until)}` : ''}`;
    default: return '';
  }
}

function History({ a }: { a: Full }) {
  const [letter, setLetter] = useState<LateEvent>();
  if (letter) {
    return (
      <>
        <article className="letter"><h2>{letter.title}</h2>{letter.to?.name}{'\n'}{fullDay(letter.on)}{'\n\n'}{letter.text}{letter.way === 'paper' && `\n\n\n\n${a.late.loan.office.name}`}</article>
        <div className="row no-print">{letter.way === 'paper' && <Button look="main" onClick={() => print()}>Print</Button>}<Button onClick={() => setLetter(undefined)}>Back to the history</Button></div>
      </>
    );
  }
  return (
    <Table label="History" rows={a.history.map((e, n) => ({ ...e, key: String(n) }))} rowKey={(e) => e.key} empty="Nothing happened yet." columns={[
      { name: 'When', cell: (e) => (e.what === 'contact' ? <>{fullDay(e.on)}<br /><span className="soft">{e.time}</span></> : e.what === 'late' ? fullDay(e.on) : fullTime(e.at)) },
      { name: 'What', cell: (e) => <><strong>{events[e.what]}</strong>{told(e) && <><br />{told(e)}</>}{e.outside && <><br /><Chip tone="bad">Not in the allowed hours</Chip></>}</> },
      { name: 'Details', cell: (e) => (
        <>
          {e.what === 'letter' ? <>To {e.to?.name}<br /><button type="button" className="text-button" onClick={() => setLetter(e)}>Read the letter</button></> : e.text}
          {e.amount && <><br /><strong>Promised {a.late.loan.currency} {amount(e.amount)}{e.pay_on && ` on ${fullDay(e.pay_on)}`}</strong></>}
          {!!e.files?.length && <FileList from={{ late: a.late.loan.id }} files={e.files} />}
        </>
      ) },
      { name: 'By', cell: (e) => e.by ?? 'The system' },
    ]} />
  );
}
