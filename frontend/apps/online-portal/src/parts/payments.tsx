'use client';

import Link from 'next/link';
import { useRouter } from 'next/navigation';
import { useEffect, useState } from 'react';
import { CircleCheck, CircleX, Clock, Download } from 'lucide-react';
import { amountText, CATEGORIES, category, dayText, isZero, less, momentText, monthText, newId, payState, plainAmount, problemText, type Input, type PayAsked, type PayCategory, type PayQuestion, type Payments as Month, type PhoneLoan, type PhoneLoanFacts, type PhoneLoans, type Receipt, type SavedReceiver, type StatementFile } from '@binas/client-parts';
import { addMonths, typedMoney } from '@binas/format';
import { currentLanguage, t } from '@binas/languages';
import { Button, ButtonLink, Note, SelectField, Table, TextField } from '@binas/ui-web';
import { useAccounts, usePayers, type Own } from '../shared/accounts';
import { Big, Box, Failed, Form, Go, handed, loaded, MoneyField, Page, Pairs, Report, save, Send, State, useMine, useMoney, useWork, WithCode, type Keep, type Pair } from '../shared/kit';
import { mine } from '../shared/state';
import { Facts, HowOften } from './loans';

/** Which account pays. Nothing is chosen for somebody who wants to be asked each time. */
export function PayFrom({ value, onChange, can }: { value: string; onChange: (id: string) => void; can: Own[] }) {
  const { money } = useMoney();
  if (!can.length) return <Note tone="wait">{t('No account can pay. Look under "How accounts show" whether payments are on.')} <Link href="/cards">{t('How accounts show')}</Link></Note>;
  return <SelectField label={t('From')} required value={value} options={[...(value ? [] : [{ value: '', name: t('Choose an account') }]), ...can.map((a) => ({ value: a.id, name: `${a.product} ${a.number}, ${t('Can use {amount}', { amount: money(a.currency, a.free) })}` }))]} onChange={(e) => onChange(e.target.value)} />;
}
export function usePayFrom(first?: string) {
  const payers = usePayers();
  const [chosen, setChosen] = useState(first ?? '');
  const from = payers.can.find((a) => a.id === chosen) ?? (chosen ? undefined : payers.usual);
  return { ...payers, from, field: <PayFrom value={from?.id ?? ''} onChange={setChosen} can={payers.can} /> };
}

/** Asks what it costs. Nothing is paid here. */
export function useAsk() {
  const w = useWork();
  const [q, setQ] = useState<PayQuestion>();
  const [no, setNo] = useState<PayQuestion>();
  return {
    busy: w.busy, error: w.error || problemText(no), no, q, clear: () => { setNo(undefined); w.setError(''); }, back: () => setQ(undefined),
    ask: (asked: PayAsked) => w.run(async () => { setNo(undefined); const got = await mine<PayQuestion>('POST', '/pay/ask', asked); if (got.problem) setNo(got); else setQ(got); }),
  };
}

const laterFor = (loans: PhoneLoans | undefined, currency: string, total: string) => loans?.items.find((x) => x.kind === 'pay_later' && !x.why_not && x.currency === currency && !less(x.most, total) && !less(total, x.least));
/** The last look: who gets it, how much and the fee. Money that goes to somebody else needs a new code. */
export function Confirm({ question, keep, onBack, onPaid }: { question: PayQuestion; keep?: Keep; onBack: () => void; onPaid?: (r: Receipt) => void }) {
  const router = useRouter();
  const { can, cards } = { ...usePayers(), cards: useAccounts().cards };
  const loans = useMine<PhoneLoans>(question.kind === 'bill' ? `/phone-loans?language=${currentLanguage()}` : null);
  const [q, setQ] = useState(question);
  const [what, setWhat] = useState<PayCategory | undefined>(q.category);
  const [other, setOther] = useState<string>();
  const [step, setStep] = useState<'look' | 'code' | 'later'>('look');
  const w = useWork();
  const money = (x = '0') => `${q.currency} ${amountText(x)}`;
  const total = q.total ?? '0';
  const own = q.kind === 'own' || q.kind === 'loan';
  const later = q.kind === 'bill' ? laterFor(loans.data, q.currency, total) : undefined;
  const ends = (r: Receipt) => { void cards.again(); if (onPaid) { onPaid(r); return; } handed.keep = keep && { id: r.id, of: { ...keep, shown: keep.shown || q.name } }; router.push(`/payments/${r.id}`); };
  const pay = async (code?: string, by?: Input['yes']['later']) => ends(await mine<Receipt>('POST', '/pay', { id: q.id, total, pin: code, category: what, later: by } satisfies Input['yes']));
  const again = (more: Partial<PayAsked>) => w.run(async () => {
    const next = await mine<PayQuestion>('POST', '/pay/ask', { kind: q.kind, account_id: q.account_id, again: q.id, ...more } satisfies PayAsked);
    if (next.problem) { w.setError(problemText(next)); return; }
    setQ(next);
    setOther(undefined);
  });
  const rows: (Pair | false | undefined)[] = [
    ...(q.kind === 'bill' ? [[t('Company'), q.to], q.name !== q.to && [t('Name on the bill'), q.name]] : [[t('To'), q.name], [q.kind === 'person' ? t('Found with') : t('Number'), q.to]]) as Pair[],
    !!q.reference && [t('Bill'), q.reference], !!q.period && [t('For'), q.period], !!q.due_on && [t('Due on'), dayText(q.due_on)], !!q.late_charge && !isZero(q.late_charge) && [t('For being late, in the amount'), money(q.late_charge)],
    [t('Amount'), money(q.amount)], !!q.arrives && [t('Arrives'), money(q.arrives)], [t('Fee'), money(q.fee)], [t('Total'), money(total)],
  ];
  if (step === 'later' && later) return <Later q={q} of={later} onBack={() => setStep('look')} pay={pay} />;
  return (
    <section className="card narrow" aria-label={t('Check and pay')}>
      <h2>{t('Check and pay')}</h2>
      <Big value={money(total)}>{t('leaves your account, with the fee')}</Big>
      <Pairs rows={rows} />
      {q.paid_before && <Note tone="wait">{t('You paid the same {when}. Look whether you want to pay it again.', { when: momentText(q.paid_before) })}</Note>}
      {q.late && <Note tone="wait">{t('This bill is late.')}</Note>}
      {!!q.others && <Note>{t('{n} more bills are open for this number.', { n: q.others })}</Note>}
      {!q.same_day && <Note>{t('It can take until the next working day before it arrives.')}</Note>}
      {step === 'code' ? <WithCode action={t('Pay {amount}', { amount: money(total) })} onCode={(code) => pay(code)} onBack={() => setStep('look')} /> : (
        <>
          <PayFrom value={q.account_id} can={can} onChange={(id) => void again({ account_id: id })} />
          {q.kind === 'bill' && q.left && (other === undefined ? <button type="button" className="text-button" onClick={() => setOther(typedMoney(q.amount ?? ''))}>{t('Pay another amount')}</button> : <div className="stack"><MoneyField label={t('Amount, {currency}', { currency: q.currency })} value={other} onChange={setOther} /><Go look="plain" label={t('Ask for the total')} busy={w.busy} off={!other} onClick={() => again({ amount: plainAmount(other) })} /></div>)}
          {what && <SelectField label={t('What is it for?')} hint={t('What it is for. Only you see this.')} value={what} options={CATEGORIES.map((c) => ({ value: c.id, name: c.name() }))} onChange={(e) => setWhat(e.target.value as PayCategory)} />}
          {!q.enough && <Note tone="bad">{t('There is not enough money on this account. Choose another one.')}</Note>}
          <Failed text={w.error} />
          <div className="row">
            <Go label={own ? t('Pay {amount}', { amount: money(total) }) : t('Continue')} busy={w.busy} off={!q.enough || other !== undefined} onClick={() => { if (own) void w.run(() => pay()); else setStep('code'); }} />
            {later && <Button disabled={w.busy || other !== undefined} onClick={() => setStep('later')}>{t('Pay later')}</Button>}
            <Button onClick={onBack}>{t('Back')}</Button>
          </div>
        </>
      )}
    </section>
  );
}
/** A loan pays the bill. The whole cost is there before the yes. */
function Later({ q, of, pay, onBack }: { q: PayQuestion; of: PhoneLoan; pay: (code: string, by: Input['yes']['later']) => Promise<void>; onBack: () => void }) {
  const [count, setCount] = useState(of.count);
  const [facts, setFacts] = useState<PhoneLoanFacts>();
  const [yes, setYes] = useState(false);
  const [id] = useState(newId);
  const w = useWork();
  useEffect(() => {
    let on = true;
    void w.run(async () => { setFacts(undefined); const got = await mine<PhoneLoanFacts>('POST', `/phone-loans/${of.id}/cost`, { account_id: q.account_id, amount: q.total ?? '0', count, language: currentLanguage() }); if (on) setFacts(got); });
    return () => { on = false; };
  }, [count]); // eslint-disable-line react-hooks/exhaustive-deps
  return (
    <section className="card narrow" aria-label={t('Pay later')}>
      <h2>{t('Pay later')}</h2>
      <p>{t('We pay {name} now, and you pay us back.', { name: q.to })}</p>
      {!yes && <HowOften of={of} count={count} onChange={setCount} disabled={w.busy} />}
      <Failed text={w.error} />
      {facts && <Facts of={of} facts={facts} />}
      <p>{t('If all the money comes back from the company, this loan ends and costs nothing.')}</p>
      {yes && facts ? <WithCode action={t('Pay with this loan')} onBack={() => setYes(false)} onCode={(code) => pay(code, { offer_id: of.id, loan_id: id, count, language: currentLanguage(), terms: facts.terms })} /> : <div className="row"><Go label={t('Pay with this loan')} off={!facts} onClick={() => setYes(true)} /><Button onClick={onBack}>{t('Pay now instead')}</Button></div>}
    </section>
  );
}

export function ReceiptPage({ id }: { id: string }) {
  const [keep] = useState(() => (handed.keep?.id === id ? handed.keep.of : undefined));
  const page = useMine<Receipt>(`/payments/${id}`);
  const w = useWork();
  const [open, setOpen] = useState(false);
  const [name, setName] = useState(keep?.shown ?? '');
  const [kept, setKept] = useState(false);
  const { again, data } = page;
  // Most answers come within seconds, so the page looks again for a minute.
  const [looks, setLooks] = useState(0);
  const waits = data?.state === 'checking';
  useEffect(() => { if (!waits || looks > 20) return; const later = setTimeout(() => { setLooks(looks + 1); void again(); }, 3000); return () => clearTimeout(later); }, [waits, looks, again]);
  return (
    <Page title={t('Receipt')} back={['/payments', t('My payments')]}>
      {loaded(page, (r) => {
        const money = (x: string) => `${r.currency} ${amountText(x)}`;
        const Icon = r.state === 'paid' ? CircleCheck : r.state === 'returned' ? CircleX : Clock;
        return (
          <section className="receipt">
            <div className="card">
              <div className="amount-big"><Icon size={44} aria-hidden style={{ margin: '0 auto', color: r.state === 'paid' ? '#0b5d44' : r.state === 'returned' ? 'var(--bad)' : '#854600' }} /></div>
              <Big value={money(r.total)}><State of={payState(r)} /></Big>
              {r.state === 'checking' && <Note tone="wait">{r.wants_code && !r.code ? t('The code is not here yet, so this is not paid yet. Do not pay again. You get a message when the answer comes.') : t('We wait for the answer. Do not pay again. You get a message when it comes.')}</Note>}
              {r.state === 'returned' && <Note>{r.why ? t('Not paid: {why}. The money is back on your account.', { why: r.why }) : t('This was not paid. The money is back on your account.')}</Note>}
              {r.code && <Big value={r.code}>{t('Your code. You find it here again at any time.')}</Big>}
              <Pairs rows={[
                ...(r.kind === 'bill' ? [[t('Company'), r.to], r.name !== r.to && [t('Name on the bill'), r.name]] : [[t('To'), r.name], [t('Number'), r.to]]) as Pair[], [t('From'), r.account_number], [t('Bill'), r.bill], [t('For'), r.period], [t('Amount'), money(r.amount)], [t('Fee'), money(r.fee)],
                !isZero(r.returned) && [t('Came back'), money(r.returned)], [t('Note'), r.note], [t('Reference'), r.number], [t('Their reference'), r.their_reference], [t('Time'), momentText(r.at)],
              ]} />
              {r.category && <SelectField label={t('What is it for?')} value={r.category} options={CATEGORIES.map((c) => ({ value: c.id, name: c.name() }))} onChange={(e) => { const next = e.target.value; void w.run(async () => { await mine('PUT', `/payments/${r.id}/category`, { category: next }); await again(); }); }} />}
              <Failed text={w.error} />
              <div className="row no-print">
                <Button icon={Download} disabled={w.busy} onClick={() => w.run(async () => save(await mine<StatementFile>('GET', `/payments/${r.id}/file?language=${currentLanguage()}`)))}>{t('Save as PDF')}</Button>
                {keep && !kept && r.state !== 'returned' && <Button onClick={() => setOpen(true)}>{t('Keep this person')}</Button>}
                <Report about={`${r.number}, ${money(r.total)}, ${dayText(r.date)}: `} />
              </div>
              {kept && <Note tone="good">{t('{name} is in your list now.', { name })}</Note>}
            </div>
            {open && (
              <Box title={t('Keep this person')} onClose={() => setOpen(false)}>
                <Form label={t('Keep this person')} onSend={() => { if (name.trim()) void w.run(async () => { await mine('POST', '/receivers', { name: name.trim(), ...keep!, shown: keep!.shown || r.name } satisfies Input['receiver']); setKept(true); setOpen(false); }); }}>
                  <TextField label={t('Name')} required maxLength={40} value={name} hint={t('Only you see this name')} onChange={(e) => setName(e.target.value)} />
                  <Failed text={w.error} />
                  <Send label={t('Keep')} busy={w.busy} off={!name.trim()} />
                </Form>
              </Box>
            )}
          </section>
        );
      })}
    </Page>
  );
}

/** What was paid here or in the app, month by month. */
export function PaymentRows({ rows, label, empty: none }: { rows: Receipt[]; label: string; empty: string }) {
  const { money } = useMoney();
  return <Table label={label} rows={rows} rowKey={(r) => r.id} empty={none} columns={[{ name: t('To'), cell: (r) => <Link href={`/payments/${r.id}`}>{r.kind === 'bill' ? r.to : r.name}</Link> }, { name: t('Day'), cell: (r) => dayText(r.date) }, { name: t('Reference'), cell: (r) => r.number }, { name: t('What is it for?'), cell: (r) => (r.category ? category(r.category).name() : '') }, { name: t('Total with the fee'), right: true, cell: (r) => money(r.currency, r.total) }, { name: t('State'), cell: (r) => <State of={payState(r)} /> }]} />;
}
export const MonthField = ({ today, value, onChange }: { today: string; value: string; onChange: (month: string) => void }) => <SelectField label={t('Month')} value={value} options={Array.from({ length: 12 }, (_, n) => addMonths(today.slice(0, 7), -n)).map((m) => ({ value: m, name: monthText(m) }))} onChange={(e) => onChange(e.target.value)} />;
export function Payments() {
  const { accounts, today } = useAccounts();
  const [chosen, setChosen] = useState('');
  const month = chosen || today?.slice(0, 7) || '';
  const page = useMine<Month>(month ? `/payments?month=${month}` : null);
  return (
    <Page title={t('My payments')}>
      {loaded(accounts, (a) => (
        <>
          <div className="narrow"><MonthField today={a.today} value={month} onChange={setChosen} /></div>
          {loaded(page, ({ items }) => <PaymentRows rows={items} label={t('My payments')} empty={t('Nothing here yet.')} />)}
          <p className="soft">{t('A payment with no answer yet says "Being checked". Its money stays on hold.')}</p>
        </>
      ))}
    </Page>
  );
}

/** The list of people who are paid again. */
export function Receivers() {
  const list = useMine<{ items: SavedReceiver[] }>('/receivers');
  const w = useWork();
  return (
    <Page title={t('People I pay again')}>
      <Failed text={w.error} />
      {loaded(list, ({ items }) => (
        <Table label={t('People I pay again')} rows={items} rowKey={(x) => x.id} empty={t('Nobody is here yet. After a payment you can keep the person.')} columns={[{ name: t('Name'), cell: (x) => x.name }, { name: t('Found with'), cell: (x) => [x.shown, x.alias ?? x.number].filter(Boolean).join(', ') }, { name: t('Pay'), cell: (x) => <ButtonLink href={hrefFor(x)}>{t('Send money')}</ButtonLink> }, { name: t('Take out'), cell: (x) => <Button look="danger" disabled={w.busy} onClick={() => w.run(async () => { await mine('POST', `/receivers/${x.id}/remove`); await list.again(); })}>{t('Take out')}</Button> }]} />
      ))}
      <Note>{t('Somebody new can get only less money in the first days. This protects you when another person has your password.')}</Note>
    </Page>
  );
}
export const hrefFor = (x: SavedReceiver) => `${x.bank_id ? '/send/bank' : '/send'}?receiver=${x.id}`;
