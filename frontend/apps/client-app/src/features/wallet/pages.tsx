import React, { useEffect, useState } from 'react';
import { currentLanguage, t } from '@binas/languages';
import { Big, Button, Buttons, Card, Facts, FormCard, Group, H, Note, P, Row, Screen, Select, Txt, buzz, color, type IconName } from '@binas/ui-mobile';
import type { LoanPage, PhoneLoan, PhoneLoanFacts, PhoneLoans, WalletChoice } from '../../data/server';
import { newId } from '../../data/id';
import { useMine, type Read } from '../../data/mine';
import * as session from '../../data/session';
import { mine } from '../../data/session';
import { showBanner } from '../../data/store';
import { useGo, useParams } from '../../navigation/go';
import { useCards } from '../accounts/cards';
import { failed, Go, loaded } from '../loaded';
import { paid } from '../miniapps/say';
import { Amount } from '../pay/parts';
import { PinPage } from '../signin/pages';
import { amountText, codeOf, dayText, isZero, less, plainAmount, useWork, why } from '../say';

/** Asks for the PIN and does one thing with it. What is wrong with the PIN is said there, everything else on the page. */
function usePin(does: (pin: string) => Promise<void>) {
  const [open, setOpen] = useState(false);
  const [error, setError] = useState('');
  const full = async (pin: string) => {
    try { await does(pin); buzz('success'); } catch (e) {
      // The same yes never counts twice, so it is safe to say it again.
      if (codeOf(e) === 'no_connection') return t('The connection broke. Enter your PIN again: this never counts twice.');
      if (!codeOf(e).startsWith('pin_')) { setOpen(false); setError(why(e)); return; }
      return why(e);
    }
  };
  return { open, error, ask: () => { setError(''); setOpen(true); }, page: (sub: string) => <PinPage title={t('Enter your PIN')} sub={sub} onBack={() => setOpen(false)} onFull={full} /> };
}

// ---------- the mobile wallet
export const useWallets = () => useMine<{ items: WalletChoice[] }>('/wallets');

export function Wallets() {
  const go = useGo();
  const page = useWallets();
  const [of, setOf] = useState<WalletChoice>();
  const [id] = useState(newId);
  const pin = usePin(async (secret) => {
    await mine('POST', '/wallets', { id, product_id: of!.id, pin: secret });
    showBanner(t('Your wallet is open'), t('People can pay you with your phone number.'), 'wallet');
    go.swap('Account', { id });
  });
  if (pin.open && of) return pin.page(t('You open a wallet in {currency}.', { currency: of.currency }));
  return (
    <Screen title={t('Mobile wallet')} onBack={go.back}>
      {loaded(page, ({ items }) => (items.length ? items.map((w) => (
        <React.Fragment key={w.id}>
          <Card style={{ gap: 12 }}>
            <Txt w="semi" size={17}>{w.name}</Txt>
            {w.text ? <Txt size={15} c={color.sub}>{w.text}</Txt> : null}
            <Facts bare rows={[[t('Your number'), w.phone], [t('Currency'), w.currency], ...(w.balance_most ? [[t('It holds at most'), amountText(w.balance_most)] as [string, string]] : [])]} />
          </Card>
          <P>{t('Money that somebody sends to your phone number comes into this wallet. You can take it out at every branch.')}</P>
          {failed(pin.error)}
          <Buttons><Button label={t('Open the wallet')} onPress={() => { setOf(w); pin.ask(); }} /></Buttons>
        </React.Fragment>
      )) : <P center>{t('You have a wallet already, or none is offered at the moment.')}</P>))}
    </Screen>
  );
}

// ---------- loans on the phone
export const usePhoneLoans = () => useMine<PhoneLoans>(`/phone-loans?language=${currentLanguage()}`);
const icons: Record<PhoneLoan['kind'], IconName> = { cash: 'hand-coins', pay_later: 'receipt', advance: 'pie-chart' };

/** Why a client cannot have a loan today, and what helps. */
export const whyNot = (no: NonNullable<PhoneLoan['why_not']>) => ({
  level: t('Your branch has to know more about you first. Take your ID there.'),
  new_client: t('This is for people who have been with us for some time.'),
  new_phone: t('This phone is new. You can take a loan with it in a few days.'),
  late: t('One of your loans is late. Pay it first.'),
  running: t('You have this loan already. Pay it back first.'),
  income: t('Too little money came into your accounts in the last months.'),
}[no]);

export function PhoneLoansPage() {
  const go = useGo();
  const page = usePhoneLoans();
  return (
    <Screen title={t('Loans on the phone')} onBack={go.back}>
      {loaded(page, ({ items }) => (items.length ? (
        <>
          <P>{t('The money comes at once. Each loan that you pay back in time makes the next one larger.')}</P>
          <Group>{items.map((x) => <Row key={x.id} icon={icons[x.kind]} title={x.name} sub={x.why_not ? whyNot(x.why_not) : t('Up to {amount}', { amount: `${x.currency} ${amountText(x.most)}` })} onPress={x.why_not ? undefined : () => go.to('PhoneLoan', { of: x })} />)}</Group>
        </>
      ) : <P center>{t('There are no loans on the phone at the moment.')}</P>))}
      <Group><Row icon="clipboard-check" title={t('A larger loan')} sub={t('Ask your branch for it here')} onPress={() => go.main('Apply')} /></Group>
    </Screen>
  );
}

const countText = (of: PhoneLoan, n: number) => {
  const each = of.every ?? 1;
  if (n === 1) return t('One payment');
  if (each === 1) return of.unit === 'days' ? t('{n} payments, one each day', { n }) : of.unit === 'weeks' ? t('{n} payments, one each week', { n }) : t('{n} payments, one each month', { n });
  return of.unit === 'days' ? t('{n} payments, one every {each} days', { n, each }) : of.unit === 'weeks' ? t('{n} payments, one every {each} weeks', { n, each }) : t('{n} payments, one every {each} months', { n, each });
};
const HowOften = ({ of, count, onChange }: { of: PhoneLoan; count: number; onChange: (n: number) => void }) => (
  of.counts.length > 1 ? <FormCard><Select label={t('Pay it back in')} value={String(count)} onChange={(x) => onChange(Number(x))} options={of.counts.map((n) => ({ id: String(n), label: countText(of, n) }))} /></FormCard> : null
);

/** How much, for how long, and where the money goes. */
export function PhoneLoanPage() {
  const go = useGo();
  const { of } = useParams('PhoneLoan');
  const { own } = useCards();
  const [text, setText] = useState('');
  const [count, setCount] = useState(of.count);
  const [into, setInto] = useState('');
  const w = useWork();
  const can = own.filter((a) => a.kind === 'savings' && a.state === 'active' && a.currency === of.currency);
  const account = can.find((a) => a.id === into) ?? can[0];
  const amount = plainAmount(text);
  const tooMuch = !!amount && less(of.most, amount);
  const tooLittle = !!amount && less(amount, of.least);
  if (of.kind === 'pay_later') return (
    <Screen title={of.name} onBack={go.back}>
      <Card><Big value={`${of.currency} ${amountText(of.most)}`}><Txt size={14.5} c={color.sub} center>{t('can be paid later')}</Txt></Big></Card>
      {of.text ? <P>{of.text}</P> : null}
      <Note>{t('Look for a bill, or pay in a mini app. On the page "Check and pay", choose "Pay later".')}</Note>
      <Buttons><Button label={t('Bills and airtime')} onPress={() => go.to('Bills')} /></Buttons>
    </Screen>
  );
  return (
    <Screen title={of.name} onBack={go.back}>
      {of.text ? <P>{of.text}</P> : null}
      <Amount currency={of.currency} value={text} onChange={setText} hint={t('From {least} to {most}', { least: amountText(of.least), most: amountText(of.most) })} />
      <HowOften of={of} count={count} onChange={setCount} />
      {account ? <FormCard><Select label={t('The money goes to')} value={account.id} onChange={setInto} options={can.map((a) => ({ id: a.id, label: `${a.product} ${a.number}` }))} /></FormCard> : <Note kind="warn">{t('You have no account that can get this money.')}</Note>}
      {of.share ? <Note>{t('Each evening {n}% of what came into this account that day pays the loan back.', { n: of.share })}</Note> : null}
      {tooMuch || tooLittle ? <Note kind="warn">{t('Choose an amount from {least} to {most}.', { least: amountText(of.least), most: amountText(of.most) })}</Note> : null}
      {failed(w.error)}
      <Go label={t('See what it costs')} busy={w.busy} off={!amount || isZero(amount) || tooMuch || tooLittle || !account} onPress={() => w.run(async () => {
        const ask = { account_id: account!.id, amount, count, language: currentLanguage() };
        go.to('PhoneLoanFacts', { of, ask, facts: await mine<PhoneLoanFacts>('POST', `/phone-loans/${of.id}/cost`, ask) });
      })} />
    </Screen>
  );
}

/** What the law wants a client to read before the yes. */
function FactsOf({ of, facts: f }: { of: PhoneLoan; facts: PhoneLoanFacts }) {
  const money = (x: string) => `${f.currency} ${amountText(x)}`;
  return (
    <>
      <Card><Big value={money(f.repaid)}><Txt size={14.5} c={color.sub} center>{t('is what you pay back in all')}</Txt></Big></Card>
      {f.in_language ? null : <Note>{t('Nobody has written these facts in your language yet. Call us if something is not clear.')}</Note>}
      <H>{t('What it costs')}</H>
      <Facts rows={f.costs.map((x) => [x.name, x.says])} />
      <H>{t('When you pay')}</H>
      <Group>{f.plan.map((x) => <Row key={x.number} letters={String(x.number)} title={dayText(x.due_on)} value={amountText(x.total)} />)}</Group>
      {of.share ? <Note>{t('Each evening {n}% of what came into this account that day pays the loan back.', { n: of.share })}</Note> : <P>{t('We take each payment from your account on its day. Have enough money there.')}</P>}
      {f.good_to_know.length ? <><H>{t('Good to know')}</H><Facts rows={f.good_to_know.map((x) => [x.name, x.says])} /></> : null}
    </>
  );
}

export function PhoneLoanFactsPage() {
  const go = useGo();
  const { of, ask, facts } = useParams('PhoneLoanFacts');
  const [id] = useState(newId);
  const pin = usePin(async (secret) => {
    await session.takeLoan(of.id, { ...ask, loan_id: id, terms: facts.terms }, secret);
    showBanner(t('The money is in your account'), `${facts.currency} ${amountText(facts.payout)}`, 'hand-coins');
    go.main('Home');
    go.to('Loan', { id });
  });
  if (pin.open) return pin.page(t('You take a loan of {amount}.', { amount: `${facts.currency} ${amountText(facts.amount)}` }));
  return (
    <Screen title={t('Read this first')} onBack={go.back}>
      <FactsOf of={of} facts={facts} />
      {failed(pin.error)}
      <Buttons><Button label={t('Take this loan')} onPress={pin.ask} /><Button kind="plain" label={t('Do not take it')} onPress={go.back} /></Buttons>
    </Screen>
  );
}

// ---------- a bill that is paid later
export const laterFor = (loans: Read<PhoneLoans>, currency: string, total: string) => loans.data?.items.find((x) => x.kind === 'pay_later' && !x.why_not && x.currency === currency && !less(x.most, total) && !less(total, x.least));

export function PayLater() {
  const go = useGo();
  const { q, of, keep, category, order } = useParams('PayLater');
  const [count, setCount] = useState(of.count);
  const [facts, setFacts] = useState<PhoneLoanFacts>();
  const [id] = useState(newId);
  const w = useWork();
  const { run } = w;
  const total = q.total ?? '0';
  const again = (n: number) => run(async () => { setFacts(undefined); setFacts(await mine<PhoneLoanFacts>('POST', `/phone-loans/${of.id}/cost`, { account_id: q.account_id, amount: total, count: n, language: currentLanguage() })); });
  useEffect(() => { void again(count); }, [count]); // eslint-disable-line react-hooks/exhaustive-deps
  const pin = usePin(async (secret) => {
    const r = await session.pay(q.id, total, secret, category, { offer_id: of.id, loan_id: id, count, language: currentLanguage(), terms: facts!.terms });
    if (order) { paid({ order, id: r.id }); go.back(); return; } // a mini app waits behind this page
    go.swap('Receipt', { id: r.id, keep });
  });
  const name = q.kind === 'bill' ? q.to : q.name;
  if (pin.open && facts) return pin.page(t('A loan pays {amount} to {name}.', { amount: `${q.currency} ${amountText(total)}`, name }));
  return (
    <Screen title={t('Pay later')} onBack={() => go.swap('Confirm', { q, keep, category, order })}>
      <P>{t('We pay {name} now, and you pay us back.', { name })}</P>
      <HowOften of={of} count={count} onChange={setCount} />
      {facts ? <FactsOf of={of} facts={facts} /> : w.error ? null : <P center>{t('One moment')}</P>}
      <P>{t('If all the money comes back from the company, this loan ends and costs nothing.')}</P>
      {failed(w.error || pin.error)}
      <Buttons><Button label={t('Pay with this loan')} disabled={!facts || w.busy} onPress={pin.ask} /><Button kind="plain" label={t('Pay now instead')} onPress={() => go.swap('Confirm', { q, keep, category, order })} /></Buttons>
    </Screen>
  );
}

// ---------- a new loan is given back
export function GiveBack() {
  const go = useGo();
  const { id } = useParams('GiveBack');
  const page = useMine<LoanPage>(`/loans/${id}`);
  const pin = usePin(async (secret) => {
    await mine('POST', `/loans/${id}/give-back`, { pin: secret });
    showBanner(t('The loan is over'), t('You owe nothing for it.'), 'check');
    go.main('Home');
  });
  if (pin.open) return pin.page(t('The loan goes back.'));
  return (
    <Screen title={t('Give the loan back')} onBack={go.back}>
      {loaded(page, ({ account: a, give_back_until: until }) => (until ? (
        <>
          <Card><Big value={`${a.currency} ${amountText(a.amount ?? a.balance)}`}><Txt size={14.5} c={color.sub} center>{t('goes back from your account')}</Txt></Big></Card>
          <P>{t('You can do this until {day}. It costs nothing, and fees that were taken come back to you.', { day: dayText(until) })}</P>
          {failed(pin.error)}
          <Buttons><Button label={t('Give it back')} onPress={pin.ask} /><Button kind="plain" label={t('Keep the loan')} onPress={go.back} /></Buttons>
        </>
      ) : <P center>{t('This loan cannot be given back any more.')}</P>))}
    </Screen>
  );
}
