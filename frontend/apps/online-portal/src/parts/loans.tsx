'use client';

import Link from 'next/link';
import { useRouter, useSearchParams } from 'next/navigation';
import { useState } from 'react';
import { Banknote, Receipt as Paper, Wallet as WalletIcon } from 'lucide-react';
import { amountText, countText, dayText, isZero, less, newId, plainAmount, whyNot, type Guarantee, type Input, type LoanPage, type PhoneLoan, type PhoneLoanFacts, type PhoneLoans, type WalletChoice } from '@binas/client-parts';
import { typedMoney } from '@binas/format';
import { currentLanguage, t } from '@binas/languages';
import { Button, ButtonLink, Card, Chip, Figures, Note, SelectField, Table, Tabs } from '@binas/ui-web';
import { useAccounts } from '../shared/accounts';
import { Big, empty, Failed, Form, Go, List, loaded, MoneyField, Page, Pairs, Progress, Report, Send, useMine, useMoney, useWork, WithCode, type Pair } from '../shared/kit';
import { mine } from '../shared/state';
import { Lines, Name } from './accounts';
import { Confirm, useAsk, usePayFrom } from './payments';

export function Loans() {
  const { accounts, own } = useAccounts();
  const { money } = useMoney();
  const list = own.filter((a) => a.kind === 'loan');
  return (
    <Page title={t('My loans')} right={<ButtonLink look="main" href="/apply/loan">{t('Ask for a loan')}</ButtonLink>}>
      {loaded(accounts, () => <Table label={t('My loans')} rows={list} rowKey={(a) => a.id} empty={t('You have no loan.')} columns={[{ name: t('Loan'), cell: (a) => <Name of={a} all={own} /> }, { name: t('Number'), cell: (a) => a.number }, { name: t('Borrowed'), right: true, cell: (a) => money(a.currency, a.amount) }, { name: t('Still owed'), right: true, cell: (a) => money(a.currency, a.balance) }, { name: t('Next payment'), cell: (a) => (a.next_on ? `${dayText(a.next_on)}, ${amountText(a.next_amount ?? '0')}` : '') }, { name: t('State'), cell: (a) => (a.late ? <Chip tone="bad">{t('Late')}</Chip> : <Chip tone="good">{t('Active')}</Chip>) }]} />)}
    </Page>
  );
}

export function Loan({ id }: { id: string }) {
  const page = useMine<LoanPage>(`/loans/${id}`);
  const { own, today } = useAccounts();
  const { money, show } = useMoney();
  const pays = useSearchParams().get('pay') === '1';
  const [tab, setTab] = useState(pays ? 1 : 0);
  const [gives, setGives] = useState(false);
  const router = useRouter();
  const a = own.find((x) => x.id === id) ?? page.data?.account;
  return (
    <Page title={a?.product ?? t('Loan')} back={['/loans', t('My loans')]} right={<ButtonLink href={`/statements?account=${id}`}>{t('Statement')}</ButtonLink>}>
      {loaded(page, (p) => {
        const c = p.account.currency;
        const next = p.plan.find((x) => !x.done_on)?.number;
        return (
          <>
            {p.account.late && <Note tone="bad">{t('{amount} is late. Please pay it as soon as you can, or talk to your branch.', { amount: money(c, p.account.late) })}</Note>}
            <Figures items={[{ name: t('Still owed'), value: money(c, p.account.balance) }, { name: p.account.next_on ? t('Next {when}', { when: dayText(p.account.next_on) }) : t('Next'), value: p.account.next_amount ? amountText(p.account.next_amount) : t('None') }, { name: t('Interest'), value: t('{rate}% a year', { rate: p.rate }) }, { name: t('Payments done'), value: t('{n} of {all}', { n: p.paid_payments, all: p.payments }) }]} />
            <Progress percent={p.payments ? Math.round((p.paid_payments / p.payments) * 100) : 0} label={t('Payments done')} />
            {!!p.share && <Note>{t('Each evening {n}% of what came into this account that day pays the loan back.', { n: p.share })}</Note>}
            {p.give_back_until && (gives ? (
              <section className="card narrow"><h2>{t('Give the loan back')}</h2><p>{t('You can do this until {day}. It costs nothing, and fees that were taken come back to you.', { day: dayText(p.give_back_until) })}</p><WithCode action={t('Give it back')} onBack={() => setGives(false)} onCode={async (pin) => { await mine('POST', `/loans/${id}/give-back`, { pin }); router.push('/loans'); }} /></section>
            ) : <p><Button onClick={() => setGives(true)}>{t('Give the loan back')}</Button></p>)}
            <Tabs label={t('Parts of the loan')} open={tab} onOpen={setTab} items={[
              { name: t('Plan'), content: <Table label={t('Plan of payments')} rows={p.plan} rowKey={(x) => String(x.number)} empty={t('Nothing here yet.')} columns={[{ name: t('Number'), cell: (x) => x.number }, { name: t('Due on'), cell: (x) => dayText(x.due_on) }, { name: t('Of the loan'), right: true, cell: (x) => show(x.principal) }, { name: t('Interest'), right: true, cell: (x) => show(x.interest) }, { name: t('Fees'), right: true, cell: (x) => show(x.fees) }, { name: t('To pay'), right: true, cell: (x) => show(x.total) }, { name: t('State'), cell: (x) => (x.done_on ? <Chip tone="good">{t('Paid')}</Chip> : today && x.due_on < today ? <Chip tone="bad">{t('Late')}</Chip> : x.number === next ? <Chip>{t('Next')}</Chip> : '') }]} /> },
              { name: t('Pay'), content: <Repay id={id} due={p.account.late ?? p.account.next_amount ?? ''} late={!!p.account.late} /> },
              { name: t('Summary'), content: <div className="card"><Pairs rows={[[t('Number'), p.account.number], [t('Paid out on'), dayText(p.account.opened_on)], [t('Loan'), show(p.account.amount)], [t('Interest in all'), show(p.charged.interest)], [t('Fees and penalties'), show(p.charged.fees)], [t('Paid until now'), show(p.paid.total)], [t('To pay until the end, with interest'), show(p.open)]] satisfies Pair[]} /><p><Report about={`${p.account.product} ${p.account.number}: `} /></p></div> },
              { name: t('Payments'), content: <Lines rows={p.lines} loan /> },
              { name: t('Guarantors'), content: <Table label={t('Guarantors')} rows={p.guarantors} rowKey={(g) => g.name + g.amount} empty={t('Nobody guarantees for this loan.')} columns={[{ name: t('Name'), cell: (g) => g.name }, { name: t('Amount'), right: true, cell: (g) => `${c} ${amountText(g.amount)}` }]} /> },
              { name: t('Charges'), content: <Table label={t('Charges')} rows={p.fees} rowKey={(f) => f.name + f.amount} empty={t('There are no open charges.')} columns={[{ name: t('Charge'), cell: (f) => f.name }, { name: t('Amount'), right: true, cell: (f) => `${c} ${amountText(f.amount)}` }]} /> },
            ]} />
          </>
        );
      })}
    </Page>
  );
}
function Repay({ id, due, late }: { id: string; due: string; late: boolean }) {
  const payer = usePayFrom();
  const a = useAsk();
  const [text, setText] = useState(due ? typedMoney(due) : '');
  const amount = plainAmount(text);
  if (a.q) return <Confirm question={a.q} onBack={a.back} />;
  return (
    <section className="card narrow">
      <Form label={t('Pay the loan')} onSend={() => { if (amount && !isZero(amount) && payer.from) void a.ask({ kind: 'loan', account_id: payer.from.id, loan_id: id, amount }); }}>
        {payer.field}
        <MoneyField label={payer.from ? t('Amount, {currency}', { currency: payer.from.currency }) : t('Amount')} value={text} onChange={(x) => { setText(x); a.clear(); }} hint={late ? t('So much is late') : undefined} />
        <Failed text={a.error || payer.error} />
        <Send label={t('Continue')} busy={a.busy} off={!amount || isZero(amount) || !payer.from} />
      </Form>
    </section>
  );
}

// ---------- loans at once
export const HowOften = ({ of, count, onChange, disabled }: { of: PhoneLoan; count: number; onChange: (n: number) => void; disabled?: boolean }) => (of.counts.length > 1 ? <SelectField label={t('Pay it back in')} disabled={disabled} value={String(count)} options={of.counts.map((n) => ({ value: String(n), name: countText(of, n) }))} onChange={(e) => onChange(Number(e.target.value))} /> : null);
/** What the law wants a client to read before the yes. */
export function Facts({ of, facts: f }: { of: PhoneLoan; facts: PhoneLoanFacts }) {
  return (
    <>
      <Big value={`${f.currency} ${amountText(f.repaid)}`}>{t('is what you pay back in all')}</Big>
      {!f.in_language && <Note>{t('Nobody has written these facts in your language yet. Call us if something is not clear.')}</Note>}
      <h3>{t('What it costs')}</h3>
      <Pairs rows={f.costs.map((x): Pair => [x.name, x.says])} />
      <h3>{t('When you pay')}</h3>
      <Pairs rows={f.plan.map((x): Pair => [dayText(x.due_on), amountText(x.total)])} />
      {of.share ? <Note>{t('Each evening {n}% of what came into this account that day pays the loan back.', { n: of.share })}</Note> : <p>{t('We take each payment from your account on its day. Have enough money there.')}</p>}
      {f.good_to_know.length > 0 && <><h3>{t('Good to know')}</h3><Pairs rows={f.good_to_know.map((x): Pair => [x.name, x.says])} /></>}
    </>
  );
}
export function QuickLoans() {
  const page = useMine<PhoneLoans>(`/phone-loans?language=${currentLanguage()}`);
  const [of, setOf] = useState<PhoneLoan>();
  if (of) return <Page title={of.name}><QuickLoan of={of} onBack={() => setOf(undefined)} /></Page>;
  return (
    <Page title={t('Loans at once')}>
      <p>{t('The money comes at once. Each loan that you pay back in time makes the next one larger.')}</p>
      {loaded(page, ({ items }) => (items.length ? <Card><List items={items.map((x) => ({ key: x.id, icon: x.kind === 'pay_later' ? Paper : Banknote, title: x.name, sub: x.why_not ? whyNot(x.why_not) : t('Up to {amount}', { amount: `${x.currency} ${amountText(x.most)}` }), onClick: x.why_not ? undefined : () => setOf(x) }))} /></Card> : empty(t('There are no such loans at the moment.'))))}
      <p><Link href="/apply/loan">{t('A larger loan')}</Link></p>
    </Page>
  );
}
function QuickLoan({ of, onBack }: { of: PhoneLoan; onBack: () => void }) {
  const router = useRouter();
  const { own } = useAccounts();
  const [id] = useState(newId);
  const [text, setText] = useState('');
  const [count, setCount] = useState(of.count);
  const [into, setInto] = useState('');
  const [read, setRead] = useState<{ facts: PhoneLoanFacts; ask: { account_id: string; amount: string; count: number; language: string } }>();
  const [yes, setYes] = useState(false);
  const w = useWork();
  const can = own.filter((a) => a.kind === 'savings' && a.state === 'active' && a.currency === of.currency);
  const account = can.find((a) => a.id === into) ?? can[0];
  const amount = plainAmount(text);
  const outside = !!amount && (less(of.most, amount) || less(amount, of.least));
  if (of.kind === 'pay_later') return <section className="card narrow"><Big value={`${of.currency} ${amountText(of.most)}`}>{t('can be paid later')}</Big>{of.text && <p>{of.text}</p>}<Note>{t('Look for a bill, or pay in a mini app. Under "Check and pay", choose "Pay later".')}</Note><div className="row"><ButtonLink look="main" href="/bills">{t('Bills and airtime')}</ButtonLink><Button onClick={onBack}>{t('Back')}</Button></div></section>;
  if (read) return (
    <section className="card narrow">
      <h2>{t('Read this first')}</h2>
      <Facts of={of} facts={read.facts} />
      {yes ? <WithCode action={t('Take this loan')} onBack={() => setYes(false)} onCode={async (pin) => { await mine('POST', `/phone-loans/${of.id}/take`, { ...read.ask, loan_id: id, terms: read.facts.terms, pin } satisfies Input['loan']); router.push(`/loans/${id}`); }} /> : <div className="row"><Go label={t('Take this loan')} onClick={() => setYes(true)} /><Button onClick={() => setRead(undefined)}>{t('Do not take it')}</Button></div>}
    </section>
  );
  return (
    <section className="card narrow">
      {of.text && <p>{of.text}</p>}
      <Form label={of.name} onSend={() => { if (!account || !amount || outside) return; const ask = { account_id: account.id, amount, count, language: currentLanguage() }; void w.run(async () => setRead({ ask, facts: await mine<PhoneLoanFacts>('POST', `/phone-loans/${of.id}/cost`, ask) })); }}>
        <MoneyField label={t('Amount, {currency}', { currency: of.currency })} value={text} onChange={setText} hint={t('From {least} to {most}', { least: amountText(of.least), most: amountText(of.most) })} />
        <HowOften of={of} count={count} onChange={setCount} />
        {account ? <SelectField label={t('The money goes to')} value={account.id} options={can.map((a) => ({ value: a.id, name: `${a.product} ${a.number}` }))} onChange={(e) => setInto(e.target.value)} /> : <Note tone="wait">{t('You have no account that can get this money.')}</Note>}
        {outside && <Note tone="wait">{t('Choose an amount from {least} to {most}.', { least: amountText(of.least), most: amountText(of.most) })}</Note>}
        <Failed text={w.error} />
        <div className="row"><Send label={t('See what it costs')} busy={w.busy} off={!amount || isZero(amount) || outside || !account} /><Button onClick={onBack}>{t('Back')}</Button></div>
      </Form>
    </section>
  );
}

// ---------- the mobile wallet
export function Wallet() {
  const router = useRouter();
  const page = useMine<{ items: WalletChoice[] }>('/wallets');
  const [of, setOf] = useState<WalletChoice>();
  const [id] = useState(newId);
  return (
    <Page title={t('Mobile wallet')}>
      {loaded(page, ({ items }) => (items.length ? items.map((w) => (
        <section key={w.id} className="card narrow">
          <h2><WalletIcon size={18} aria-hidden /> {w.name}</h2>
          {w.text && <p>{w.text}</p>}
          <Pairs rows={[[t('Your number'), w.phone], [t('Currency'), w.currency], !!w.balance_most && [t('It holds at most'), amountText(w.balance_most)]]} />
          <p>{t('Money that somebody sends to your phone number comes into this wallet. You can take it out at every branch.')}</p>
          {of?.id === w.id ? <WithCode action={t('Open the wallet')} onBack={() => setOf(undefined)} onCode={async (pin) => { await mine('POST', '/wallets', { id, product_id: w.id, pin }); router.push(`/accounts/${id}`); }} /> : <div className="row"><Go label={t('Open the wallet')} onClick={() => setOf(w)} /></div>}
        </section>
      )) : empty(t('You have a wallet already, or none is offered at the moment.'))))}
    </Page>
  );
}

// ---------- guarantees for others
export function Guarantees() {
  const page = useMine<{ items: Guarantee[] }>('/guarantees');
  const [reply, setReply] = useState<{ id: string; yes: boolean }>();
  return (
    <Page title={t('Guarantees')}>
      <p>{t('Who guarantees for a loan has to pay when the other one does not. Nobody can guarantee in your name without your yes.')}</p>
      {loaded(page, ({ items }) => (items.length ? items.map((g) => {
        const money = (x: string) => `${g.currency} ${amountText(x)}`;
        return (
          <section key={g.id} className="card narrow" aria-label={g.borrower}>
            <div className="card-head"><h2>{g.borrower}</h2>{g.answer === 'yes' ? <Chip tone="good">{t('You said yes')}</Chip> : g.answer === 'no' ? <Chip tone="off">{t('You said no')}</Chip> : <Chip tone="wait">{t('Waiting for you')}</Chip>}</div>
            <Big value={money(g.amount)}>{t('you would stand for')}</Big>
            <Pairs rows={[[t('Loan'), g.product], [t('The whole loan'), money(g.loan)]]} />
            <Note tone="wait">{t('When {name} does not pay, you have to pay up to this amount. Say yes only when you know the person and can pay it.', { name: g.borrower })}</Note>
            {!g.may_answer ? <p>{t('The branch decided about this loan. To change your answer, please go to a branch.')}</p>
              : reply?.id === g.id ? <WithCode danger={!reply.yes} action={reply.yes ? t('Yes, I guarantee') : t('No, I do not')} onBack={() => setReply(undefined)} onCode={async (pin) => { await mine('POST', `/guarantees/${g.id}`, { yes: reply.yes, pin } satisfies Input['guarantee']); await page.again(); setReply(undefined); }} />
                : <div className="row">{g.answer !== 'yes' && <Go label={t('Yes, I guarantee')} onClick={() => setReply({ id: g.id, yes: true })} />}{g.answer !== 'no' && <Go look="danger" label={t('No, I do not')} onClick={() => setReply({ id: g.id, yes: false })} />}</div>}
          </section>
        );
      }) : empty(t('Nobody asks you now.'))))}
    </Page>
  );
}
