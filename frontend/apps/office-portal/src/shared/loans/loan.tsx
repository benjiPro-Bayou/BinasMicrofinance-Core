'use client';

import Link from 'next/link';
import { useState } from 'react';
import { Card, Chip, Details, Fields, Figures, Note, PageHead, SelectField, Table, Tabs, TextArea, TextField } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { amount } from '@binas/staff-web/amounts';
import { homeOf } from '@binas/staff-web/accounts/words';
import { FileList, FilesField, type FileFacts } from '@binas/staff-web/clients/files';
import { placeOfClient } from '@binas/staff-web/clients/find';
import { core } from '@binas/staff-web/core';
import { corrected, correctedHere } from '@binas/staff-web/correcting';
import { useForm, useLoad, usePages, useSaving } from '@binas/staff-web/data';
import { useRights } from '@binas/staff-web/me';
import { Form, fullDay, Loaded, NewestFirst, SentForApproval } from '@binas/staff-web/parts';
import { useEnding } from '../accounts/ending';
import { useSigned } from '@binas/staff-web/accounts/people';
import { zero } from '@binas/staff-web/loans/parts';
import { loanHome, loanMoves, loanUnits, moveName, partStates, placeOfLoan, some } from '@binas/staff-web/loans/words';
import { Actions, type Action } from '../clients/actions';
import { Lose, NewTerms, Recover } from './changes';
import { home as applications } from './edit';
import { LoanState } from './loans';
import { Charge, HowPaid, PayLoan, Refund, Relieve } from './payments';

type Full = Schemas['LoanFull'];
export type Known = { a: Full; done: () => void };

export function LoanPage({ id }: { id: string }) {
  const one = useLoad(id, (signal) => core.GET('/loans/{id}', { params: { path: { id } }, signal }));
  return <Loaded from={one}>{(a) => <One key={`${a.version} ${a.loan.balance}`} a={a} done={one.again} />}</Loaded>;
}

function One({ a, done }: Known) {
  const { makes, sees } = useRights();
  const { loan: l } = a;
  const known = { a, done };
  const waits = a.parts.some((p) => p.status === 'waiting');
  const runs = l.status === 'active';
  const actions = ([
    ...(runs ? [['loans.payment.make', 'Pay from savings', <PayLoan key="pay" {...known} />]] : []),
    ...(waits ? [['loans.payout.make', 'Next part of the loan', <NextPart key="part" {...known} />]] : []),
    ...(a.cancel_until ? [['loans.payout.cancel', 'Give the loan back', <GiveBack key="back" {...known} />]] : []),
    ...(runs ? [['loans.payment.relieve', 'Help the client', <Relieve key="help" {...known} />]] : []),
    ...(runs && !a.stopped_on ? [['loans.payment.charge', 'Add a charge', <Charge key="charge" {...known} />]] : []),
    ...(zero(a.held) ? [] : [['loans.payment.refund', 'Give money back', <Refund key="refund" {...known} />]]),
    ...(runs ? [['loans.change.make', 'New terms', <NewTerms key="terms" {...known} />]] : []),
    ...(l.status === 'written_off' && !zero(a.claim ?? '0') ? [['loans.payment.make', 'Money for a lost loan', <Recover key="recover" {...known} />]] : []),
    ...(runs ? [['loans.loss.make', 'Loss or sale', <Lose key="lose" {...known} />]] : []),
    ...(runs ? [['loans.account.paying', 'How it is paid', <HowPaid key="paying" {...known} />]] : []),
  ] as Action[]).filter(([right]) => makes(right));
  const tabs = [
    { name: 'Summary', content: <Summary a={a} /> },
    { name: 'Payments', content: <Plan a={a} /> },
    { name: 'Movements', content: <Movements a={a} done={done} /> },
    ...(a.parts.length ? [{ name: 'Parts', content: <Parts a={a} /> }] : []),
    { name: 'Terms and security', content: <Terms a={a} /> },
    ...(actions.length ? [{ name: 'Actions', content: <Actions items={actions} /> }] : []),
  ];
  const [open, setOpen] = useState(() => { const back = correctedHere(); return !back ? 0 : back.action === 'loans.payment.undo' ? 2 : tabs.length - 1; });
  return (
    <>
      <PageHead title={l.product.name} crumb={<><Link href={loanHome}>Loans</Link> / <Link href={placeOfClient({ kind: 'person', id: l.client.id })}>{l.client.name}</Link> / <span className="num">{l.number}</span></>}>
        <LoanState of={l} />
      </PageHead>
      <Figures items={[
        { name: 'Balance', value: amount(l.balance), note: `${l.currency}, of a loan of ${amount(l.amount)}` },
        { name: 'Late', value: amount(l.late), note: l.late_days ? some(l.late_days, 'day') : 'Nothing is late' },
        ...(l.next_on ? [{ name: 'Next payment', value: amount(l.next_amount ?? '0'), note: fullDay(l.next_on) }] : []),
        { name: 'Payments made', value: `${a.paid_payments} of ${a.payments}` },
      ]} />
      {l.late_days > 0 && l.status === 'active' && !a.stopped_on && sees('recovery.loan.view') && <Note tone="wait">This loan is late. <Link href={`/back-office/late-loans/${l.id}`}>Next step, contacts and letters</Link></Note>}
      {a.waits.map((w) => <Note key={w.request_id} tone="wait"><SentForApproval of={w} /></Note>)}
      {a.stopped_on && <Note tone="wait">The client died. Nothing is added since {fullDay(a.stopped_on)}.</Note>}
      {a.reason && <Note tone="wait">{a.reason}</Note>}
      {a.claim && <Note tone="bad">This loan is written off. The client still owes {l.currency} {amount(a.claim)}.</Note>}
      {a.replaced_by && <Note>This loan was paid back with the loan <Link className="num" href={placeOfLoan(a.replaced_by.id)}>{a.replaced_by.name}</Link>.</Note>}
      {a.charged_off_on && l.status === 'active' ? <Note tone="bad">Charged off on {fullDay(a.charged_off_on)}. Its interest is income only when it is paid.</Note> : a.income_stopped && <Note tone="bad">This loan is so late that its interest counts as income only when it is paid.</Note>}
      {l.status === 'active' && l.group_days > l.late_days && <Note tone="wait">For the risk group this loan still counts {some(l.group_days, 'late day')}, until it is paid well again.</Note>}
      {a.cancel_until && <Note>The client can give this loan back until {fullDay(a.cancel_until)}. It costs nothing.</Note>}
      <Tabs label="Loan" open={Math.min(open, tabs.length - 1)} onOpen={setOpen} items={tabs} />
    </>
  );
}

const kinds = [['principal', 'Principal'], ['interest', 'Interest'], ['fees', 'Fees'], ['penalties', 'Penalties'], ['tax', 'Taxes'], ['total', 'Total']] as const;

function Summary({ a }: { a: Full }) {
  const { loan: l } = a;
  const rows = kinds.filter(([key]) => key === 'principal' || key === 'total' || !zero(a.charged[key]) || !zero(a.paid[key]));
  const cell = (key: (typeof kinds)[number][0], of: Schemas['LoanAmounts']) => (key === 'total' ? <strong>{amount(of[key])}</strong> : amount(of[key]));
  return (
    <>
      <Table label="What the loan is" rows={rows.map(([key, name]) => ({ key, name }))} rowKey={(r) => r.key} columns={[
        { name: l.currency, cell: (r) => (r.key === 'total' ? <strong>{r.name}</strong> : r.name) },
        { name: 'Whole loan', right: true, cell: (r) => cell(r.key, a.charged) }, { name: 'Paid', right: true, cell: (r) => cell(r.key, a.paid) },
        ...(zero(a.waived.total) ? [] : [{ name: 'Let off', right: true, cell: (r: { key: (typeof kinds)[number][0] }) => cell(r.key, a.waived) }]),
        { name: 'Still to pay', right: true, cell: (r) => cell(r.key, a.open) }, { name: 'Late', right: true, cell: (r) => cell(r.key, a.late) },
      ]} />
      <Card title="About"><Details items={[
        ['Client', <Link key="client" href={placeOfClient({ kind: 'person', id: l.client.id })}>{l.client.name}</Link>],
        ...(l.group ? [['Group', <Link key="group" href={placeOfClient({ kind: 'group', id: l.group.id })}>{l.group.name}</Link>] as [string, React.ReactNode]] : []),
        ['Paid out on', fullDay(l.paid_on)], ...(a.brought_on ? [['Came from the old system on', `${fullDay(a.brought_on)}. What was paid before is not in the table`] as [string, string]] : []), ...(l.closed_on ? [['Ended on', fullDay(l.closed_on)] as [string, string]] : []),
        ['Savings account', a.account ? <><Link key="account" className="num" href={`${homeOf('savings')}/${a.account.id}`}>{a.account.name}</Link>{l.status === 'active' && a.automatic && ', pays by itself'}</> : 'None'],
        ['Interest until today, not due yet', amount(a.accrued)], ...(zero(a.held) ? [] : [['Paid ahead, waits for the next payment', amount(a.held)] as [string, string]]),
        ...(zero(a.to_come) ? [] : [['Not paid out yet', amount(a.to_come)] as [string, string]]),
        ...(a.replaces ? [['Paid back these loans', a.replaces.map((r, n) => <span key={r.id}>{n > 0 && ', '}<Link className="num" href={placeOfLoan(r.id)}>{r.name}</Link></span>)] as [string, React.ReactNode]] : []),
        ['Office', l.office.name], ['Loan officer', l.officer.name], ...(a.application ? [['Application', <Link key="application" href={`${applications}/${a.application.id}`}>{a.application.name}</Link>] as [string, React.ReactNode]] : []),
      ]} /></Card>
    </>
  );
}

function Plan({ a }: { a: Full }) {
  const [which, setWhich] = useState<'now' | 'first'>('now');
  type Row = Full['plan'][number];
  const state = (p: Row) => (p.done_on ? <Chip tone={p.late_days ? 'wait' : 'good'}>{p.late_days ? `Paid ${some(p.late_days, 'day')} late` : 'Paid'}</Chip> : p.late_days ? <Chip tone="bad">{some(p.late_days, 'day')} late</Chip> : null);
  const more = a.plan.some((p) => !zero(p.amounts.fees) || !zero(p.amounts.penalties) || !zero(p.amounts.tax));
  const costs = (p: Row) => [p.amounts.fees, p.amounts.penalties, p.amounts.tax].filter((t) => !zero(t)).map(amount).join(' + ');
  return (
    <>
      <Fields><SelectField label="Which payments" value={which} onChange={(e) => setWhich(e.target.value as 'now')} options={[{ value: 'now', name: 'As they are now' }, { value: 'first', name: 'As they were agreed' }]} /></Fields>
      {which === 'now' ? (
        <Table label="Payments" rows={a.plan.map((p, n) => ({ ...p, key: String(n) }))} rowKey={(p) => p.key} empty="Nothing is to be paid." columns={[
          { name: '', cell: (p) => (p.number ? <span className="num">{p.number}</span> : 'Extra') }, { name: 'Due', cell: (p) => fullDay(p.due) }, { name: 'Principal', right: true, cell: (p) => amount(p.amounts.principal) }, { name: 'Interest', right: true, cell: (p) => amount(p.amounts.interest) },
          ...(more ? [{ name: 'Fees, penalties, taxes', right: true, cell: costs }] : []), { name: 'Payment', right: true, cell: (p) => amount(p.amounts.total) }, { name: 'Still open', right: true, cell: (p) => (zero(p.open) ? '' : amount(p.open)) }, { name: 'State', cell: state },
        ]} />
      ) : (
        <Table label="Payments as they were agreed" rows={a.first_plan} rowKey={(i) => String(i.number)} columns={[
          { name: 'Due', cell: (i) => fullDay(i.due) }, { name: 'Principal', right: true, cell: (i) => amount(i.principal) }, { name: 'Interest', right: true, cell: (i) => amount(i.interest) }, { name: 'Payment', right: true, cell: (i) => amount(i.payment) }, { name: 'Left', right: true, cell: (i) => amount(i.left) },
        ]} />
      )}
    </>
  );
}

const undoable = ['payment', 'closing', 'goodwill', 'waiver', 'refund', 'terms', 'recovery'];

function Movements({ a, done }: Known) {
  const l = a.loan;
  const id = l.id;
  const pages = usePages(id);
  const list = useLoad(`movements ${id} ${pages.cursor}`, (signal) => core.GET('/loans/{id}/movements', { params: { path: { id }, query: { cursor: pages.cursor, limit: 25 } }, signal }));
  const undo = useEnding('loans.payment.undo', 'movements', (movement, reason) => (header) => core.POST('/loans/{id}/movements/{movement}/undoing', { params: { path: { id, movement }, header }, body: { version: a.version, reason } }), () => { list.again(); done(); });
  const chosen = list.data?.items.find((m) => m.id === undo.item);
  const costs = (m: Schemas['LoanMovement']) => [m.amounts.fees, m.amounts.penalties, m.amounts.tax].filter((t) => !zero(t)).map(amount).join(' + ');
  return (
    <>
      {undo.form('Take it back', <>{chosen && <>{loanMoves[chosen.kind].replace(/ (from|into)$/, '')}, {amount(chosen.amount)}, {fullDay(chosen.date)}. </>}The opposite is booked, and the loan is worked out as if this had never been there.</>)}
      <Table label="Movements" rows={list.data?.items} rowKey={(m) => m.id} problem={list.problem?.text} empty="Nothing was booked yet." columns={[
        { name: 'Date', cell: (m) => <>{fullDay(m.date)}{m.value_on !== m.date && <><br /><span className="soft">Counts from {fullDay(m.value_on)}</span></>}</> },
        { name: 'What', cell: (m) => <>{moveName(m)}{m.account && <> <Link className="num" href={`${homeOf('savings')}/${m.account.id}`}>{m.account.name}</Link></>}{m.undone && <span className="soft"> (taken back)</span>}{m.note && <><br /><span className="soft">{m.note}</span></>}</> },
        { name: 'Amount', right: true, cell: (m) => amount(m.amount) }, { name: 'Principal', right: true, cell: (m) => amount(m.amounts.principal) }, { name: 'Interest', right: true, cell: (m) => (zero(m.amounts.interest) ? '' : amount(m.amounts.interest)) },
        { name: 'Fees, penalties, taxes', right: true, cell: costs }, { name: 'Balance', right: true, cell: (m) => amount(m.balance) },
        { name: '', cell: (m) => (undoable.includes(m.kind) && !m.undone && !m.receipt && l.status !== 'cancelled' ? undo.button({ id: m.id }, `${loanMoves[m.kind].replace(/ (from|into)$/, '')} ${m.amount}`, 'Take back') : null) },
      ]} />
      {list.data && <NewestFirst pages={pages} next={list.data.next} />}
    </>
  );
}

function Parts({ a }: { a: Full }) {
  return (
    <Table label="Parts of the loan" rows={a.parts} rowKey={(p) => String(p.number)} columns={[
      { name: 'Part', cell: (p) => <span className="num">{p.number}</span> }, { name: 'Planned for', cell: (p) => fullDay(p.on) }, { name: 'Amount', right: true, cell: (p) => amount(p.amount) },
      { name: 'State', cell: (p) => <><Chip tone={partStates[p.status][1]}>{partStates[p.status][0]}</Chip>{p.paid_on && <> {fullDay(p.paid_on)}</>}</> },
      { name: 'What was checked', cell: (p) => <>{p.note}{p.files.length > 0 && <FileList from={{ loan: a.loan.id }} files={p.files} />}</> },
    ]} />
  );
}

function Terms({ a }: { a: Full }) {
  return (
    <>
      <Card title="Terms"><Details items={[
        ['Interest', `${a.rate}% a year`], ['Payments', `${a.payments}, every ${a.every === 1 ? loanUnits[a.unit][0] : `${a.every} ${loanUnits[a.unit][1]}`}`], ...(a.purpose ? [['Purpose', a.purpose] as [string, string]] : []),
        ...(a.sector ? [['Business sector', a.sector] as [string, string]] : []), ...(a.employer ? [['Employer who pays from the pay', a.employer] as [string, string]] : []),
      ]} /></Card>
      {a.changed && <Table label="New terms, the newest first" rows={a.changed.map((c, n) => ({ ...c, key: String(n) }))} rowKey={(c) => c.key} columns={[
        { name: 'On', cell: (c) => fullDay(c.on) }, { name: 'Payments', right: true, cell: (c) => String(c.payments) }, { name: 'Interest a year', right: true, cell: (c) => `${c.rate}%` }, { name: 'Why', cell: (c) => <>{c.reason}{c.files && <FileList from={{ loan: a.loan.id }} files={c.files} />}</> },
      ]} />}
      <Table label="Fees at the start" rows={a.start_fees.map((f, n) => ({ ...f, key: String(n) }))} rowKey={(f) => f.key} empty="There were no fees at the start." columns={[{ name: 'Fee', cell: (f) => f.name }, { name: 'Amount', right: true, cell: (f) => amount(f.amount) }, { name: 'Tax', right: true, cell: (f) => amount(f.tax) }]} />
      <Table label="Guarantors" rows={a.guarantors} rowKey={(g) => g.client.id} empty="There are no guarantors." columns={[
        { name: 'Guarantor', cell: (g) => <Link href={placeOfClient({ kind: 'person', id: g.client.id })}>{g.client.name}</Link> }, { name: 'Number', cell: (g) => <span className="num">{g.number}</span> }, { name: 'Relationship', cell: (g) => g.relationship }, { name: 'Guarantees', right: true, cell: (g) => amount(g.amount) },
      ]} />
      <Table label="Security" rows={a.security} rowKey={(s) => s.item_id} empty="There is no security." columns={[
        { name: 'Thing', cell: (s) => s.name }, { name: 'Owner', cell: (s) => <Link href={placeOfClient({ kind: 'person', id: s.owner.id })}>{s.owner.name}</Link> }, { name: 'For the loan', right: true, cell: (s) => amount(s.amount) },
      ]} />
    </>
  );
}

function NextPart({ a, done }: Known) {
  const right = 'loans.payout.make';
  const id = a.loan.id;
  const waiting = a.parts.filter((p) => p.status === 'waiting');
  const next = waiting[0]!;
  const { f, set } = useForm({ what: 'pay' as 'pay' | 'drop', number: next.number, note: '' }, right);
  const [files, setFiles] = useState<FileFacts[]>(() => corrected(right)?.files ?? []);
  const saving = useSaving();
  const drop = f.what === 'drop';
  return (
    <Form title="Next part of the loan" right={right} saving={saving} fields={['number', 'note', 'files']} onSave={async () => {
      const body = { version: a.version, what: f.what, number: drop ? Number(f.number) : next.number, note: f.note.trim(), files: files.map((x) => x.id) };
      if (await saving.save({ id, ...body }, (header) => core.POST('/loans/{id}/parts', { params: { path: { id }, header }, body }))) done();
    }}>
      <Note>{drop ? 'The payments are worked out again without the money that does not come.' : `Part ${next.number} of ${a.loan.currency} ${amount(next.amount)} was planned for ${fullDay(next.on)}. It goes into the savings account ${a.account?.name}.`}</Note>
      <Fields>
        <SelectField label="What to do" value={f.what} onChange={(e) => set('what', e.target.value as 'pay')} options={[{ value: 'pay', name: `Pay part ${next.number} out` }, { value: 'drop', name: 'It is not needed any more' }]} />
        {drop && <SelectField label="From which part on" value={String(f.number)} onChange={(e) => set('number', Number(e.target.value))} problem={saving.at('number')} options={waiting.map((p) => ({ value: String(p.number), name: `Part ${p.number}, ${amount(p.amount)}` }))} />}
        <FilesField label="Photos and papers" value={files} onChange={setFiles} problem={saving.at('files')} hint="Such as a photo of the building" />
      </Fields>
      <TextArea label={drop ? 'Why' : 'What was checked'} required maxLength={300} value={f.note} onChange={(e) => set('note', e.target.value)} problem={saving.at('note')} />
    </Form>
  );
}

function GiveBack({ a, done }: Known) {
  const from = a.account?.id ?? '';
  const account = useLoad(`account ${from}`, (signal) => core.GET('/accounts/{id}', { params: { path: { id: from } }, signal }));
  return <Loaded from={account}>{(of) => <GiveBackForm a={a} done={done} account={of} />}</Loaded>;
}

function GiveBackForm({ a, done, account }: Known & { account: Schemas['AccountFull'] }) {
  const right = 'loans.payout.cancel';
  const id = a.loan.id;
  const { f, set } = useForm({ reason: '' }, right);
  const signed = useSigned(account, a.loan.balance);
  const saving = useSaving();
  return (
    <Form title="Give the loan back" right={right} saving={saving} wrong={signed.missing} fields={['reason', 'signed_by']} onSave={async () => {
      const body = { version: a.version, reason: f.reason.trim(), signed_by: signed.signed_by };
      if (await saving.save({ id, ...body }, (header) => core.POST('/loans/{id}/cancel', { params: { path: { id }, header }, body }))) done();
    }}>
      <Note>What the client got is taken from the savings account {a.account?.name}. All fees come back, and there is no interest.</Note>
      <TextField label="Reason" required maxLength={300} value={f.reason} onChange={(e) => set('reason', e.target.value)} problem={saving.at('reason')} />
      {signed.field}
    </Form>
  );
}
