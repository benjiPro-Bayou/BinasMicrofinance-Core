'use client';

import { Printer } from 'lucide-react';
import { useState, type ReactNode } from 'react';
import { Button, Card, Details, Fields, Figures, Note, PageHead, Pills, SelectField, Table, Tabs, TextField } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { amount, typed } from '@binas/staff-web/amounts';
import { core } from '@binas/staff-web/core';
import { useLoad } from '@binas/staff-web/data';
import { fullDay, Loaded } from '@binas/staff-web/parts';
import { problemOf, type Problem } from '@binas/staff-web/problems';
import { AskFor, begin, productOf, send, ways, type Asked, type Products } from './question';

type Answer = Schemas['LoanAnswer'];
type Got<T> = { data?: T; error?: unknown };

export function LoanCalculator() {
  const products = useLoad('calculator', (signal) => core.GET('/loan-calculator', { signal }));
  return (
    <>
      <PageHead title="Loan calculator" crumb="Loans" />
      <Loaded from={products}>{(all) => <Calculator all={all} />}</Loaded>
    </>
  );
}

/** The terms stay when somebody goes from one tab to the next. */
function Calculator({ all }: { all: Products }) {
  const [asked, setAsked] = useState(() => begin(all));
  const same = { all, asked, onChange: setAsked };
  return (
    <Tabs label="Loan calculator" items={[
      { name: 'Calculate', content: <Calculate {...same} /> },
      { name: 'Compare', content: <Compare {...same} /> },
      { name: 'How much can the client borrow', content: <HowMuch {...same} /> },
      { name: 'Pay early', content: <PayEarly {...same} /> },
    ]} />
  );
}
type Same = { all: Products; asked: Asked; onChange: (a: Asked) => void };

/** Asks the core and keeps the answer until something in the question changes. */
function useAnswer<T>(question: unknown, ask: () => Promise<Got<T>>) {
  const [state, setState] = useState<{ for: string; data?: T; problem?: Problem }>();
  const [busy, setBusy] = useState(false);
  const key = JSON.stringify(question);
  const now = state?.for === key ? state : undefined;
  const run = async () => {
    setBusy(true);
    let got: Got<T>;
    try { got = await ask(); } catch { got = { error: {} }; }
    setBusy(false);
    setState({ for: key, data: got.data, problem: got.error === undefined ? undefined : problemOf(got.error) });
  };
  /** The problem of a field, below a part of the question. */
  const at = (part: string) => (field: string) => (now?.problem?.field === part + field ? now.problem.text : undefined);
  return { data: now?.data, problem: now?.problem, busy, run, at };
}

/** The question, its button, and a problem that belongs to no field of it. */
function Ask({ from, action, shown, children }: { from: { problem?: Problem; busy: boolean; run: () => Promise<void> }; action: string; shown: (field: string) => boolean; children: ReactNode }) {
  const { problem, busy, run } = from;
  return (
    <form noValidate className="no-print" onSubmit={(e) => { e.preventDefault(); if (!busy) void run(); }}>
      <Card>
        {children}
        {problem && !(problem.field && shown(problem.field)) && <Note tone="bad">{problem.text}</Note>}
        <div className="row"><Button look="main" type="submit" disabled={busy}>{busy ? 'Working it out' : action}</Button></div>
      </Card>
    </form>
  );
}

const inQuestion = (part: string, ...leave: string[]) => (field: string) => {
  const name = field.startsWith(part) ? field.slice(part.length) : '';
  return ['product_id', 'amount', 'count', 'rate', 'date', 'first', 'office_id', 'own.currency', 'own.amortization', 'own.balloon_percent', 'own.grace_principal', 'own.fee'].includes(name) && !leave.includes(name);
};

function Calculate({ all, asked, onChange }: Same) {
  const loans = [send(all, asked)];
  const answer = useAnswer(loans, () => core.POST('/loan-calculator', { body: { loans } }));
  const loan = answer.data?.loans[0];
  return (
    <>
      <Ask from={answer} action="Calculate" shown={inQuestion('loans.0.')}><AskFor {...{ all, asked, onChange }} at={answer.at('loans.0.')} /></Ask>
      <div aria-live="polite" className="stack">{loan && <Offer of={loan} asked={asked} />}</div>
    </>
  );
}

const each: Record<string, string> = { '1 months': 'Each month', '1 weeks': 'Each week', '2 weeks': 'Every 2 weeks', '3 months': 'Each quarter', '12 months': 'Each year' };
const zero = (text: string) => /^0(\.0+)?$/.test(text);

/** All that a client must see before signing. It can be printed. */
function Offer({ of: l, asked }: { of: Answer; asked: Asked }) {
  const plan = l.installments;
  const first = plan.find((i) => i.number > 0) ?? plan[0]!;
  const start = l.start_fees.map((f): [string, ReactNode] => [`${f.name}${f.optional ? ', the client can refuse it' : ''}`, `${amount(f.amount)}${zero(f.tax) ? '' : ` and tax ${amount(f.tax)}`}, ${{ apart: 'paid apart', deducted: 'taken from the loan', added: 'added to the loan' }[f.how]}`]);
  return (
    <>
      <Figures items={[
        { name: each[`${l.every} ${l.unit}`] ?? 'Each payment', value: amount(first.payment), note: l.currency },
        { name: 'Total interest', value: amount(l.interest) },
        { name: 'Total cost', value: amount(l.cost), note: 'Interest, fees and taxes' },
        { name: 'True cost % a year', value: `${l.true_rate}%`, note: `Effective ${l.effective_rate}%` },
      ]} />
      <Card title={l.product ?? 'Own terms'} right={<span className="no-print"><Button icon={Printer} onClick={() => window.print()}>Print offer</Button></span>}>
        <Details items={[
          ['Loan', `${l.currency} ${amount(l.principal)}`], ['Interest', `${l.rate}% a year`], ['Paid out on', fullDay(asked.date)], ['The client gets', amount(l.payout)],
          ...(zero(l.apart) ? [] : [['The client pays at the start', amount(l.apart)] as [string, ReactNode]]), ...start,
          ['Fees', amount(l.fees)], ['Tax', amount(l.tax)], ...(zero(l.optional) ? [] : [['Fees that the client can refuse', amount(l.optional)] as [string, ReactNode]]), ['Paid back in all', amount(l.repaid)],
          ...(l.version ? [['Terms', `Version ${l.version} of the product${l.rule_version ? `, version ${l.rule_version} of its calculation rule` : ''}`] as [string, ReactNode]] : []),
        ]} />
        {l.later.length > 0 && <Note tone="wait">Not in these amounts, because they come on their own day: {l.later.join(', ')}.</Note>}
      </Card>
      <Schedule of={l} />
      <Note>This is an estimate. The approved loan has the final terms.</Note>
    </>
  );
}

const Schedule = ({ of: l }: { of: Answer }) => {
  const more = l.installments.some((i) => !zero(i.fees) || !zero(i.tax));
  return (
    <Table label="Payments" rows={l.installments} rowKey={(i) => String(i.number)} columns={[
      { name: 'Number', cell: (i) => (i.number ? String(i.number) : 'Down payment') },
      { name: 'Due', cell: (i) => fullDay(i.due) },
      { name: 'Principal', right: true, cell: (i) => amount(i.principal) },
      { name: 'Interest', right: true, cell: (i) => amount(i.interest) },
      ...(more ? [{ name: 'Fees', right: true, cell: (i: Answer['installments'][number]) => amount(i.fees) }, { name: 'Tax', right: true, cell: (i: Answer['installments'][number]) => amount(i.tax) }] : []),
      { name: 'Payment', right: true, cell: (i) => amount(i.payment) },
      { name: 'Left', right: true, cell: (i) => amount(i.left) },
    ]} total={['Total', '', amount(l.principal), amount(l.interest), ...(more ? ['', ''] : []), amount(l.repaid), '']} />
  );
};

type What = 'way' | 'amount' | 'count';
const names: Record<What, string> = { way: 'Ways to pay back', amount: 'Amounts', count: 'Times' };

/** The same loan with one thing changed. */
function Compare({ all, asked, onChange }: Same) {
  const p = productOf(all, asked);
  const [chosen, setWhat] = useState<What>('way');
  // A product has one way to pay back, so only the others can be compared.
  const what = p && chosen === 'way' ? 'amount' : chosen;
  const [lists, setLists] = useState({ amount: ['20,000', '40,000', '60,000'], count: ['6', '12', '24'] });
  const rows = what === 'way' ? ways.map((w) => ({ name: w.value === 'balloon' ? `Balloon, ${typed(asked.balloon)}% at the end` : w.name, change: { way: w.value, grace: '' } as Partial<Asked> }))
    : lists[what].filter((t) => typed(t)).map((t) => ({ name: what === 'amount' ? amount(typed(t)) : `${t} payments`, change: { [what]: t } }));
  const loans = rows.map((r) => send(all, asked, r.change));
  const answer = useAnswer(loans, () => core.POST('/loan-calculator', { body: { loans } }));
  const n = Number(/^loans\.(\d+)\./.exec(answer.problem?.field ?? '')?.[1] ?? 0);
  const at = answer.at(`loans.${n}.`);
  const got = answer.data?.loans.map((l, i) => ({ l, name: rows[i]!.name, first: l.installments.find((x) => x.number > 0)!, last: l.installments.at(-1)! }));
  const largest = Math.max(...(got ?? []).map((g) => Number(g.l.interest)), 1); // only the length of a bar
  return (
    <>
      <Ask from={answer} action="Compare" shown={inQuestion(`loans.${n}.`, ...(what === 'way' ? ['own.amortization', 'own.grace_principal'] : []))}>
        <Pills label="Compare" value={what} onChange={setWhat} options={(p ? ['amount', 'count'] as const : ['way', 'amount', 'count'] as const).map((value) => ({ value, name: names[value] }))} />
        <AskFor {...{ all, asked, onChange, at }} without={[what]} />
        {what !== 'way' && (
          <Fields>{lists[what].map((t, i) => (
            <TextField key={i} label={`${what === 'amount' ? 'Amount' : 'Payments'} ${i + 1}`} inputMode="decimal" autoComplete="off" value={t} problem={i === n ? at(what) : undefined}
              onChange={(e) => setLists((all) => ({ ...all, [what]: all[what].map((x, j) => (j === i ? e.target.value : x)) }))} />
          ))}</Fields>
        )}
      </Ask>
      <div aria-live="polite" className="stack">
        {got && (
          <>
            <Table label="Compared loans" rows={got} rowKey={(g) => g.name} columns={[
              { name: names[what], cell: (g) => g.name },
              { name: 'First payment', right: true, cell: (g) => amount(g.first.payment) },
              { name: 'Last payment', right: true, cell: (g) => amount(g.last.payment) },
              { name: 'Interest', right: true, cell: (g) => amount(g.l.interest) },
              { name: 'Total cost', right: true, cell: (g) => amount(g.l.cost) },
              { name: 'True cost % a year', right: true, cell: (g) => `${g.l.true_rate}%` },
              { name: 'Effective rate', right: true, cell: (g) => `${g.l.effective_rate}%` },
            ]} />
            <Card title="Total interest">
              <ul className="bars">{got.map((g) => <li key={g.name}><span>{g.name}</span><span className="bar-line"><span className="bar" style={{ width: `${Number(g.l.interest) / largest * 100}%` }} /></span><span className="num">{amount(g.l.interest)}</span></li>)}</ul>
            </Card>
          </>
        )}
      </div>
    </>
  );
}

function HowMuch({ all, asked, onChange }: Same) {
  const [f, setF] = useState({ income: '', expenses: '', other: '0', share: '40', security: '', securityShare: '' });
  const text = (t: string) => typed(t) || undefined;
  const body = {
    loan: { ...send(all, asked), amount: undefined }, income: typed(f.income), expenses: typed(f.expenses), other_loans: typed(f.other), share_of_free: typed(f.share),
    security: text(f.security), security_share: text(f.securityShare),
  };
  const answer = useAnswer(body, () => core.POST('/loan-calculator/capacity', { body }));
  const own = answer.at('');
  const field = (key: keyof typeof f, label: string, name: string, more: { required?: boolean; hint?: string } = {}) => (
    <TextField label={label} inputMode="decimal" autoComplete="off" value={f[key]} onChange={(e) => setF({ ...f, [key]: e.target.value })} problem={own(name)} {...more} />
  );
  const a = answer.data;
  return (
    <>
      <Ask from={answer} action="Calculate" shown={(name) => ['income', 'expenses', 'other_loans', 'share_of_free', 'security', 'security_share'].includes(name) || inQuestion('loan.', 'amount')(name)}>
        <h3>The client, each month</h3>
        <Fields>
          {field('income', 'Income', 'income', { required: true })}
          {field('expenses', 'Expenses', 'expenses', { required: true })}
          {field('other', 'Payments for other loans', 'other_loans', { required: true })}
          {field('share', 'Part of the rest for the loan, %', 'share_of_free', { required: true })}
          {field('security', 'Value of the security', 'security', { hint: 'Empty: it does not count' })}
          {field('securityShare', 'Part of it that can be lent, %', 'security_share')}
        </Fields>
        <h3>The loan</h3>
        <AskFor {...{ all, asked, onChange }} at={answer.at('loan.')} without={['amount']} />
      </Ask>
      <div aria-live="polite" className="stack">
        {a && (
          <>
            <Card title="Result">
              <Details items={[['Left each month', amount(a.free)], ['Most for this loan, each month', amount(a.room)], ['The client can pay back', amount(a.by_income)], ...(a.by_security === undefined ? [] : [['The security allows', amount(a.by_security)] as [string, ReactNode]]), ['Largest loan', <strong key="amount">{a.currency} {amount(a.amount)}</strong>]]} />
              {!a.loan && <Note tone="wait">With these figures there is no loan. Take more time or another product.</Note>}
            </Card>
            {a.loan && <Offer of={a.loan} asked={asked} />}
          </>
        )}
      </div>
    </>
  );
}

function PayEarly({ all, asked, onChange }: Same) {
  const [f, setF] = useState({ date: all.today, amount: '', then: 'last' as 'last' | 'all' });
  const body = { loan: send(all, asked), date: f.date || all.today, amount: typed(f.amount), then: f.then };
  const answer = useAnswer(body, () => core.POST('/loan-calculator/early', { body }));
  const own = answer.at('');
  const a = answer.data;
  const day = (d?: string) => (d ? fullDay(d) : 'Nothing more');
  return (
    <>
      <Ask from={answer} action="Calculate" shown={(name) => ['date', 'amount'].includes(name) || inQuestion('loan.')(name)}>
        <h3>The extra payment</h3>
        <Fields>
          <TextField label="Pays on" type="date" required value={f.date} onChange={(e) => setF({ ...f, date: e.target.value })} problem={own('date')} />
          <TextField label="Extra amount" required inputMode="decimal" autoComplete="off" value={f.amount} onChange={(e) => setF({ ...f, amount: e.target.value })} hint="On top of the payments that are due" problem={own('amount')} />
          <SelectField label="After that" value={f.then} onChange={(e) => setF({ ...f, then: e.target.value as 'last' | 'all' })} options={[{ value: 'last', name: 'Shorter time' }, { value: 'all', name: 'Smaller payments' }]} />
        </Fields>
        <h3>The loan</h3>
        <AskFor {...{ all, asked, onChange }} at={answer.at('loan.')} />
      </Ask>
      <div aria-live="polite" className="stack">
        {a && (
          <>
            <Figures items={[{ name: 'Interest saved', value: amount(a.saved), note: a.currency }, { name: 'Payments still to make', value: String(a.after.count), note: `not ${a.before.count}` }, { name: 'To pay everything on that day', value: amount(a.close) }]} />
            <Table label="Before and after" rowKey={(r) => r[0]} rows={([
              ['Principal still to pay', amount(a.before.left), amount(a.after.left)], ['Payments still to make', String(a.before.count), String(a.after.count)], ['Next payment', a.before.payment ? amount(a.before.payment) : '', a.after.payment ? amount(a.after.payment) : ''],
              ['Next day', day(a.before.next), day(a.after.next)], ['Last day', day(a.before.last), day(a.after.last)], ['Interest of the whole loan', amount(a.before.interest), amount(a.after.interest)],
            ] satisfies [string, string, string][])} columns={[{ name: 'What', cell: (r) => r[0] }, { name: 'Without it', right: true, cell: (r) => r[1] }, { name: 'With it', right: true, cell: (r) => r[2] }]} />
            {!zero(a.back) && <Note tone="wait">This is more than the loan. {amount(a.back)} go back to the client.</Note>}
            <Note>Counted as if every payment until that day came on time.</Note>
          </>
        )}
      </div>
    </>
  );
}
