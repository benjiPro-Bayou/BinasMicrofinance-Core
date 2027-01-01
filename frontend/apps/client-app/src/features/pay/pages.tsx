import React, { useEffect, useState } from 'react';
import { View } from 'react-native';
import { addMonths, typedMoney } from '@binas/format';
import { currentLanguage, t } from '@binas/languages';
import { Big, Button, Buttons, Card, CardThumb, Chip, DOTS, Eye, Facts, Field, FormCard, Group, H, Note, P, Panel, Row, Screen, Seal, Search, Select, Sheet, Tabs, TextLink, Txt, buzz, color } from '@binas/ui-mobile';
import type { Input, PayAsked, PayBiller, PayCategory, PayPlaces, PayQuestion, Payments as Month, Receipt, Receiver, SavedReceiver, StatementFile } from '../../data/server';
import { useMine } from '../../data/mine';
import * as session from '../../data/session';
import { mine } from '../../data/session';
import { getState, showBanner, useSeen, useStore, userNow } from '../../data/store';
import { useGo, useParams } from '../../navigation/go';
import { useAccounts, useCards } from '../accounts/cards';
import { saveFile, saves, shareFile } from '../file';
import { failed, Go, loaded } from '../loaded';
import { amountText, codeOf, dayText, isZero, momentText, monthText, plainAmount, useWork, why } from '../say';
import { paid } from '../miniapps/say';
import { PinPage } from '../signin/pages';
import { lookOf } from '../words';
import { laterFor, usePhoneLoans } from '../wallet/pages';
import { Amount, CategoryRow, PayFrom, setCategory, useBudgets, usePayer } from './parts';
import { payIcon, payState } from './words';

/** How somebody is found again, to keep them after the payment. */
export type Keep = { shown: string; alias?: string; bank_id?: string; number?: string };
const initials = (name: string) => name.split(' ').map((x) => x[0]).slice(0, 2).join('').toUpperCase();
const useCurrency = (of?: { currency: string }) => { const me = useStore((s) => s.me); return of?.currency ?? me?.currency ?? ''; };

/** Asks what it costs and opens the last look. Nothing is paid here. */
function useAsk() {
  const go = useGo();
  const w = useWork();
  const [no, setNo] = useState<PayQuestion>();
  const ask = (asked: PayAsked, keep?: Keep, category?: PayCategory) => w.run(async () => {
    setNo(undefined);
    const q = await mine<PayQuestion>('POST', '/pay/ask', asked);
    if (q.problem) { setNo(q); return; }
    go.to('Confirm', { q, keep, category: category ?? q.category });
  });
  return { ask, busy: w.busy, error: w.error, no, clear: () => { setNo(undefined); w.setError(''); } };
}
const problemText = (q?: PayQuestion) => (!q?.problem ? '' : q.why ?? { not_found: t('This number is not known there.'), no_answer: t('There is no answer at the moment. Nothing was paid. Try again in a few minutes.'), nothing: t('There is nothing to pay.'), name_missing: t('This bank tells us no name. Write who gets the money.') }[q.problem]);

// ---------- to a person, and between own accounts
export function Send() {
  const go = useGo();
  const p = useParams('Send');
  const [tab, setTab] = useState<'person' | 'own'>(p.tab ?? 'person');
  return (
    <Screen title={t('Send money')} onBack={go.back}>
      <Tabs value={tab} onChange={setTab} items={[['person', t('To a person')], ['own', t('My accounts')]]} />
      <Panel id={tab}>{tab === 'person' ? <Person {...p} /> : <Between />}</Panel>
    </Screen>
  );
}

function Person({ to: first = '', amount: wanted }: { to?: string; amount?: string }) {
  const go = useGo();
  const payer = usePayer();
  const currency = useCurrency(payer.from);
  const saved = useMine<{ items: SavedReceiver[] }>('/receivers');
  const a = useAsk();
  const w = useWork();
  const [to, setTo] = useState(first);
  const [found, setFound] = useState<Receiver>();
  const [text, setText] = useState(wanted ? typedMoney(wanted) : '');
  const [note, setNote] = useState('');
  const find = (value: string) => w.run(async () => { setFound(undefined); setFound(await mine<Receiver>('POST', '/pay/find', { value: value.trim(), currency: getState().me?.currency ?? currency } satisfies Input['find'])); });
  // What came out of a QR code is looked up at once, and its name is shown like any other.
  useEffect(() => { if (first) void find(first); }, [first]); // eslint-disable-line react-hooks/exhaustive-deps
  const amount = plainAmount(text);
  if (!found) return (
    <>
      <FormCard>
        <Field need label={t('Phone, chosen name or account number')} value={to} onChange={(x) => { setTo(x); w.setError(''); }} max={200} hint={t('Of somebody here or at another bank who can be found')} />
        {failed(w.error)}
        <Go label={t('Find the receiver')} busy={w.busy} off={to.trim().length < 3} onPress={() => find(to)} />
      </FormCard>
      <Group>
        <Row icon="scan-line" title={t('Scan a QR code')} onPress={() => go.to('Scan')} />
        <Row icon="landmark" title={t('To an account at another bank')} onPress={() => go.to('Bank')} />
      </Group>
      {saved.data?.items.length ? <><H>{t('People I pay again')}</H><Group>{saved.data.items.map((x) => <Row key={x.id} letters={initials(x.name)} title={x.name} sub={x.shown || x.alias || x.number} onPress={() => { if (x.bank_id) { go.to('Bank', { bank: x.bank_id, number: x.number }); return; } const value = x.alias ?? x.number ?? ''; setTo(value); void find(value); }} />)}</Group><TextLink onPress={() => go.to('Receivers')}>{t('Change this list')}</TextLink></> : null}
    </>
  );
  return (
    <>
      <Group><Row letters={initials(found.name)} title={found.name} sub={[found.shown, found.bank, found.payer].filter(Boolean).join(', ')} right={<Txt size={14.5} w="semi" c={color.deep}>{t('Change')}</Txt>} onPress={() => { setFound(undefined); a.clear(); }} /></Group>
      <P>{t('Look at the name. Money that was sent to somebody else is hard to get back.')}</P>
      <Amount currency={currency} value={text} onChange={setText} chips={[100, 500, 1000, 2000]} hint={t('You see the fee before you pay')} />
      <PayFrom payer={payer} need={amount} />
      <FormCard><Field label={t('Note')} value={note} onChange={setNote} max={140} placeholder={t('For example: my part of the rent')} /></FormCard>
      {failed(a.error || problemText(a.no))}
      <Go label={t('Continue')} busy={a.busy} off={!amount || isZero(amount) || !payer.from} onPress={() => a.ask({ kind: 'person', account_id: payer.from!.id, found_id: found.id, amount, note: note.trim() || undefined }, { shown: found.name, ...(/^\d{10,}$/.test(to.trim()) && found.here ? { number: to.trim() } : { alias: to.trim() }) })} />
    </>
  );
}

function Between() {
  const { own } = useCards();
  const payer = usePayer();
  const a = useAsk();
  const [into, setInto] = useState('');
  const [text, setText] = useState('');
  const amount = plainAmount(text);
  const currency = useCurrency(payer.from);
  const targets = own.filter((x) => x.kind !== 'loan' && x.kind !== 'share' && x.kind !== 'fixed_deposit' && x.state === 'active' && x.currency === currency && x.id !== payer.from?.id);
  const to = targets.find((x) => x.id === into) ?? targets[0];
  return (
    <>
      <Amount currency={currency} value={text} onChange={setText} chips={[500, 1000, 2500, 5000]} />
      <H>{t('From')}</H>
      <PayFrom payer={payer} need={amount} />
      {to ? <FormCard><Select label={t('To')} value={to.id} onChange={setInto} options={targets.map((x) => ({ id: x.id, label: `${x.product} ${x.number}` }))} /></FormCard> : payer.from ? <Note>{t('You have no other account that can get this money.')}</Note> : null}
      <P>{t('Money between your own accounts does not count in a budget.')}</P>
      {failed(a.error || problemText(a.no))}
      <Go label={t('Continue')} busy={a.busy} off={!amount || isZero(amount) || !payer.from || !to} onPress={() => a.ask({ kind: 'own', account_id: payer.from!.id, to_account_id: to!.id, amount })} />
    </>
  );
}

// ---------- to another bank
export function Bank() {
  const go = useGo();
  const p = useParams('Bank');
  const places = useMine<PayPlaces>(`/pay/places?language=${currentLanguage()}`);
  const payer = usePayer();
  const currency = useCurrency(payer.from);
  const a = useAsk();
  const [bank, setBank] = useState(p.bank ?? '');
  const [number, setNumber] = useState(p.number ?? '');
  const [name, setName] = useState('');
  const [text, setText] = useState('');
  const [note, setNote] = useState('');
  const amount = plainAmount(text);
  const unnamed = a.no?.problem === 'name_missing' || !!name;
  return (
    <Screen title={t('To another bank')} onBack={go.back}>
      {loaded(places, ({ banks }) => (banks.length ? (
        <>
          <FormCard>
            <Select need label={t('Bank or wallet')} value={bank} onChange={(x) => { setBank(x); a.clear(); }} options={banks.map((b) => ({ id: b.id, label: b.name }))} />
            <Field need label={t('Number there')} value={number} onChange={(x) => { setNumber(x.replace(/\s/g, '')); a.clear(); }} max={60} keys="number-pad" />
            {unnamed ? <Field need label={t('Name of the receiver')} value={name} onChange={setName} max={200} caps="words" /> : null}
          </FormCard>
          <Amount currency={currency} value={text} onChange={setText} chips={[100, 500, 1000, 2000]} hint={t('You see the name and the fee before you pay')} />
          <PayFrom payer={payer} need={amount} />
          <FormCard><Field label={t('Note')} value={note} onChange={setNote} max={140} /></FormCard>
          {failed(a.error || problemText(a.no))}
          <Go label={t('Continue')} busy={a.busy} off={!bank || number.length < 4 || !amount || isZero(amount) || !payer.from} onPress={() => a.ask({ kind: 'bank', account_id: payer.from!.id, bank_id: bank, number, amount, name: name.trim() || undefined, note: note.trim() || undefined }, { shown: '', bank_id: bank, number })} />
        </>
      ) : <P center>{t('No other bank can be reached at the moment.')}</P>))}
    </Screen>
  );
}

// ---------- bills and airtime
export function Bills() {
  const go = useGo();
  const places = useMine<PayPlaces>(`/pay/places?language=${currentLanguage()}`);
  const [word, setWord] = useState('');
  return (
    <Screen title={t('Bills and airtime')} onBack={go.back}>
      {loaded(places, ({ billers }) => {
        const some = billers.filter((b) => b.name.toLowerCase().includes(word.trim().toLowerCase()));
        return (
          <>
            {billers.length > 8 ? <Search value={word} onChange={setWord} placeholder={t('Name of the company')} /> : null}
            {some.length ? <Group>{some.map((b) => <Row key={b.id} icon="receipt" title={b.name} sub={b.forms[0]?.title ?? b.number_name} onPress={() => go.to('Bill', { biller: b })} />)}</Group> : <P center>{t('No company is there now.')}</P>}
          </>
        );
      })}
      <Group><Row icon="rotate-ccw-clock" title={t('My payments')} sub={t('Receipts and codes of before')} onPress={() => go.to('Payments')} /></Group>
    </Screen>
  );
}

export function Bill() {
  const go = useGo();
  const { biller: b } = useParams('Bill');
  const payer = usePayer();
  const a = useAsk();
  const [form, setForm] = useState(b.forms[0]?.id ?? '');
  const [number, setNumber] = useState('');
  const [values, setValues] = useState<Record<string, string>>({});
  const [text, setText] = useState('');
  const f = b.forms.find((x) => x.id === form);
  const amount = plainAmount(text);
  const full = f ? f.fields.every((x) => !x.needed || values[x.key]?.trim()) : !!number.trim();
  const asks = !b.finds && !f?.fields.some((x) => x.kind === 'money');
  const put = (key: string, x: string) => { setValues({ ...values, [key]: x }); a.clear(); };
  return (
    <Screen title={b.name} onBack={go.back}>
      <FormCard>
        {b.forms.length > 1 ? <Select label={t('What do you pay?')} value={form} onChange={(x) => { setForm(x); setValues({}); a.clear(); }} options={b.forms.map((x) => ({ id: x.id, label: x.title }))} /> : null}
        {f ? f.fields.map((x) => (x.kind === 'list'
          ? <Select key={x.key} need={x.needed} label={x.label} value={values[x.key] ?? ''} onChange={(v) => put(x.key, v)} options={x.choices.map((c) => ({ id: c.value, label: c.label }))} />
          : <Field key={x.key} need={x.needed} label={x.label} hint={x.help} value={x.kind === 'money' ? typedMoney(values[x.key] ?? '') : values[x.key] ?? ''} onChange={(v) => put(x.key, x.kind === 'money' ? plainAmount(v) : v)} max={x.most ?? 200} placeholder={x.kind === 'date' ? '2027-01-31' : undefined} keys={x.kind === 'digits' ? 'number-pad' : x.kind === 'phone' ? 'phone-pad' : x.kind === 'money' ? 'decimal-pad' : undefined} />))
          : <Field need label={b.number_name} value={number} onChange={(x) => { setNumber(x.replace(/\s/g, '')); a.clear(); }} max={60} />}
      </FormCard>
      {asks ? <Amount currency={b.currency} value={text} onChange={setText} hint={b.least && b.most ? t('From {least} to {most}', { least: amountText(b.least), most: amountText(b.most) }) : undefined} /> : null}
      <PayFrom payer={payer} need={amount} />
      {failed(a.error || problemText(a.no))}
      <Go label={b.finds ? t('Look for the bill') : t('Continue')} busy={a.busy} off={!full || (asks && (!amount || isZero(amount))) || !payer.from} onPress={() => a.ask({ kind: 'bill', account_id: payer.from!.id, biller_id: b.id, form_id: f?.id, number: f ? undefined : number, values: f ? values : undefined, amount: asks ? amount : undefined })} />
    </Screen>
  );
}

// ---------- a loan
export function Repay() {
  const go = useGo();
  const { id } = useParams('Repay');
  const loan = useAccounts().data?.items.find((a) => a.id === id);
  const payer = usePayer();
  const a = useAsk();
  const [text, setText] = useState<string>();
  const due = loan?.late ?? loan?.next_amount ?? '';
  const value = text ?? (due ? typedMoney(due) : '');
  const amount = plainAmount(value);
  return (
    <Screen title={t('Pay the loan')} onBack={go.back}>
      {loan ? <Group><Row lead={<CardThumb look={lookOf(loan, [loan])} />} title={loan.product} sub={loan.number} chip={loan.late ? ['bad', t('Late')] : undefined} /></Group> : null}
      <Amount currency={useCurrency(loan)} value={value} onChange={setText} hint={loan?.late ? t('So much is late') : loan?.next_on ? t('Due on {when}', { when: dayText(loan.next_on) }) : undefined} />
      <PayFrom payer={payer} need={amount} />
      {failed(a.error || problemText(a.no))}
      <Go label={t('Continue')} busy={a.busy} off={!amount || isZero(amount) || !payer.from} onPress={() => a.ask({ kind: 'loan', account_id: payer.from!.id, loan_id: id, amount })} />
    </Screen>
  );
}

// ---------- the last look before the PIN
/** Every payment goes through here. The client sees who gets it, the amount and the fee, and can still change the card. */
export function Confirm() {
  const go = useGo();
  const p = useParams('Confirm');
  const [q, setQ] = useState(p.q);
  const [what, setWhat] = useState(p.category);
  const [pin, setPin] = useState(false);
  const [other, setOther] = useState<string>();
  const budgets = useBudgets();
  const payer = usePayer(q.account_id);
  const finger = useStore(userNow)?.finger;
  const w = useWork();
  const money = (x = '0') => `${q.currency} ${amountText(x)}`;
  const loans = usePhoneLoans();
  const later = q.kind === 'bill' && q.total ? laterFor(loans, q.currency, q.total) : undefined;
  const again = (more: Partial<PayAsked>) => w.run(async () => {
    const next = await mine<PayQuestion>('POST', '/pay/ask', { kind: q.kind, account_id: q.account_id, again: q.id, ...more } satisfies PayAsked);
    if (next.problem) { w.setError(problemText(next)); return; }
    setQ(next);
    payer.pick(next.account_id);
    setOther(undefined);
  });
  const total = q.total ?? '0';
  const yes = async (secret: string) => {
    try {
      const r = await session.pay(q.id, total, secret, what);
      buzz('success');
      if (p.order) { paid({ order: p.order, id: r.id }); go.back(); return; } // a mini app waits behind this page
      go.swap('Receipt', { id: r.id, keep: p.keep && { ...p.keep, shown: p.keep.shown || q.name } });
    } catch (e) {
      // Nobody knows whether the yes arrived. The same yes never pays twice, so it is safe to say it again.
      if (codeOf(e) === 'no_connection') return t('The connection broke. Enter your PIN again: this payment is never taken twice.');
      if (!codeOf(e).startsWith('pin_')) { setPin(false); w.setError(why(e)); return; }
      return why(e);
    }
  };
  if (pin) return <PinPage title={t('Enter your PIN')} sub={t('You pay {amount} to {name}.', { amount: money(total), name: q.kind === 'bill' ? q.to : q.name })} onBack={() => setPin(false)} onFull={yes} onFinger={finger ? async () => { const kept = await session.fingerPin(t('Pay {amount}', { amount: money(total) })); if (kept) { const no = await yes(kept); if (no) showBanner(no, '', 'alert-triangle'); } } : undefined} />;
  const rows: [string, string][] = [
    ...(q.kind === 'bill' ? [[t('Company'), q.to], ...(q.name === q.to ? [] : [[t('Name on the bill'), q.name]])] as [string, string][] : [[t('To'), q.name], [q.kind === 'person' ? t('Found with') : t('Number'), q.to]] as [string, string][]), ...(q.reference ? [[p.order ? t('Order') : t('Bill'), q.reference] as [string, string]] : []), ...(q.period ? [[t('For'), q.period] as [string, string]] : []), ...(q.due_on ? [[t('Due on'), dayText(q.due_on)] as [string, string]] : []),
    ...(q.late_charge && !isZero(q.late_charge) ? [[t('For being late, in the amount'), money(q.late_charge)] as [string, string]] : []), [t('Amount'), money(q.amount)], ...(q.arrives ? [[t('Arrives'), money(q.arrives)] as [string, string]] : []), [t('Fee'), money(q.fee)],
  ];
  return (
    <Screen title={t('Check and pay')} onBack={go.back}>
      <Card><Big value={money(total)}><Txt size={14.5} c={color.sub} center>{t('leaves your account, with the fee')}</Txt></Big><Facts bare rows={rows} /></Card>
      {q.paid_before ? <Note kind="warn">{t('You paid the same {when}. Look whether you want to pay it again.', { when: momentText(q.paid_before) })}</Note> : null}
      {q.late ? <Note kind="warn">{t('This bill is late.')}</Note> : null}
      {q.others ? <Note>{t('{n} more bills are open for this number.', { n: q.others })}</Note> : null}
      {q.same_day ? null : <Note>{t('It can take until the next working day before it arrives.')}</Note>}
      {q.kind === 'bill' && q.left && !p.order ? (other === undefined ? <TextLink onPress={() => setOther(amountText(q.amount ?? ''))}>{t('Pay another amount')}</TextLink> : <FormCard><Field label={t('Amount, {currency}', { currency: q.currency })} value={other} onChange={(x) => setOther(typedMoney(x))} keys="decimal-pad" /><Go label={t('Ask for the total')} busy={w.busy} off={!other} onPress={() => again({ amount: plainAmount(other) })} /></FormCard>) : null}
      <H>{t('Pay from')}</H>
      <PayFrom payer={payer} need={total} onPick={(id) => again({ account_id: id })} />
      {what ? <CategoryRow id={what} budgets={budgets.data} more={budgets.data?.currency === q.currency ? total : undefined} onPick={setWhat} /> : null}
      {failed(w.error)}
      <Buttons><Button label={w.busy ? t('One moment') : t('Pay {amount}', { amount: money(total) })} disabled={w.busy || !q.enough || other !== undefined || !payer.from || payer.from.id !== q.account_id} onPress={() => setPin(true)} />{later ? <Button kind="plain" label={t('Pay later')} disabled={w.busy || other !== undefined} onPress={() => go.swap('PayLater', { q, of: later, keep: p.keep, category: what, order: p.order })} /> : null}<Button kind="plain" label={t('Do not pay')} onPress={go.back} /></Buttons>
    </Screen>
  );
}

// ---------- after it
export function ReceiptPage() {
  const go = useGo();
  const { id, keep } = useParams('Receipt');
  const page = useMine<Receipt>(`/payments/${id}`);
  const budgets = useBudgets();
  const w = useWork();
  const [sheet, setSheet] = useState(false);
  const [name, setName] = useState(keep?.shown ?? '');
  const [kept, setKept] = useState(false);
  const { again, data: r } = page;
  // Most answers come within seconds, so the page looks again for a minute.
  const [looks, setLooks] = useState(0);
  const waits = r?.state === 'checking';
  useEffect(() => { if (!waits || looks > 20) return; const later = setTimeout(() => { setLooks(looks + 1); void again(); }, 3000); return () => clearTimeout(later); }, [waits, looks, again]);
  if (!r) return <Screen title={t('Receipt')} onBack={() => go.main('Home')}>{loaded(page, () => null)}</Screen>;
  const money = (x: string) => `${r.currency} ${amountText(x)}`;
  const [tone, state] = payState(r);
  const file = (give: (f: StatementFile) => Promise<unknown>) => w.run(async () => {
    const f = await mine<StatementFile>('GET', `/payments/${r.id}/file?language=${currentLanguage()}`);
    if (await give(f) !== false) showBanner(t('Your receipt is ready'), t('Its number is {number}.', { number: f.number }), 'file-down');
  });
  const rows: [string, string][] = [
    ...(r.kind === 'bill' ? [[t('Company'), r.to], ...(r.name === r.to ? [] : [[t('Name on the bill'), r.name]])] as [string, string][] : [[t('To'), r.name], [t('Number'), r.to]] as [string, string][]), [t('From'), r.account_number], ...(r.bill ? [[t('Bill'), r.bill] as [string, string]] : []), ...(r.period ? [[t('For'), r.period] as [string, string]] : []), [t('Amount'), money(r.amount)], [t('Fee'), money(r.fee)],
    ...(isZero(r.returned) ? [] : [[t('Came back'), money(r.returned)] as [string, string]]), ...(r.note ? [[t('Note'), r.note] as [string, string]] : []), [t('Reference'), r.number], ...(r.their_reference ? [[t('Their reference'), r.their_reference] as [string, string]] : []), [t('Time'), momentText(r.at)],
  ];
  return (
    <Screen title={t('Receipt')} onBack={() => go.main('Home')}>
      <Card><View style={{ alignItems: 'center' }}><Seal kind={r.state === 'paid' ? 'good' : r.state === 'returned' ? 'bad' : 'wait'} /></View><Big value={money(r.total)}><Chip tone={tone}>{state}</Chip></Big><Facts bare rows={rows} /></Card>
      {r.state === 'checking' ? <Note kind="warn">{r.wants_code && !r.code ? t('The code is not here yet, so this is not paid yet. Do not pay again. You get a message when the answer comes.') : t('We wait for the answer. Do not pay again. You get a message when it comes.')}</Note> : null}
      {r.state === 'returned' ? <Note>{r.why ? t('Not paid: {why}. The money is back on your account.', { why: r.why }) : t('This was not paid. The money is back on your account.')}</Note> : null}
      {r.code ? <Card><Big value={r.code}><Txt size={14.5} c={color.sub} center>{t('Your code. You find it here again at any time.')}</Txt></Big></Card> : null}
      {r.category ? <CategoryRow id={r.category} budgets={budgets.data} onPick={(x) => w.run(async () => { await setCategory(r.id, x); await Promise.all([again(), budgets.again()]); })} /> : null}
      {failed(w.error || page.error)}
      <Buttons>
        {saves ? <Button kind="plain" icon="download" label={t('Save as PDF')} disabled={w.busy} onPress={() => file(saveFile)} /> : null}
        {typeof document === 'undefined' ? <Button kind="plain" icon="share-2" label={t('Share')} disabled={w.busy} onPress={() => file(shareFile)} /> : null}
        {keep && !kept && r.state !== 'returned' ? <Button kind="plain" icon="user" label={t('Keep this person')} onPress={() => setSheet(true)} /> : null}
        <Button kind="plain" icon="circle-question-mark" label={t('Report a problem')} onPress={() => go.to('ComplaintNew', { said: `${r.number}, ${money(r.total)}, ${dayText(r.date)}: ` })} />
        <Button label={t('Back to Home')} onPress={() => go.main('Home')} />
      </Buttons>
      <Sheet open={sheet} onClose={() => setSheet(false)} title={t('Keep this person')} sub={t('Only you see this name')}>
        <Field need label={t('Name')} value={name} onChange={setName} max={40} caps="words" />
        {failed(w.error)}
        <Go label={t('Keep')} busy={w.busy} off={!name.trim()} onPress={() => w.run(async () => { await mine('POST', '/receivers', { name: name.trim(), ...keep!, shown: keep!.shown || r.name } satisfies Input['receiver']); setKept(true); setSheet(false); })} />
      </Sheet>
    </Screen>
  );
}

/** What was paid out of the app, month by month. Amounts of before are hidden like everywhere. */
export function Payments() {
  const go = useGo();
  const today = useAccounts().data?.today ?? new Date().toISOString().slice(0, 10);
  const [back, setBack] = useState(0);
  const month = addMonths(today.slice(0, 7), -back);
  const page = useMine<Month>(`/payments?month=${month}`);
  const { seen, flip } = useSeen();
  const on = seen('payments');
  return (
    <Screen title={t('My payments')} onBack={go.back}>
      <Select label={t('Month')} value={String(back)} onChange={(x) => setBack(Number(x))} options={Array.from({ length: 12 }, (_, n) => ({ id: String(n), label: monthText(addMonths(today.slice(0, 7), -n)) }))} />
      {loaded(page, ({ items }) => (items.length ? <><H eye={<Eye on={on} of={t('the amounts of the payments')} onPress={() => flip('payments')} />}>{t('Payments')}</H><PaymentRows rows={items} seen={on} /></> : <P center>{t('Nothing here yet.')}</P>))}
    </Screen>
  );
}
export function PaymentRows({ rows, seen }: { rows: Receipt[]; seen: boolean }) {
  const go = useGo();
  return <Group>{rows.map((r) => <Row key={r.id} icon={payIcon[r.kind]} title={r.kind === 'bill' ? r.to : r.name} sub={dayText(r.date)} value={seen ? amountText(r.total) : DOTS} chip={r.state === 'paid' ? undefined : payState(r)} onPress={() => go.to('Receipt', { id: r.id })} />)}</Group>;
}

/** The list of people who are paid again. */
export function Receivers() {
  const go = useGo();
  const list = useMine<{ items: SavedReceiver[] }>('/receivers');
  const w = useWork();
  return (
    <Screen title={t('People I pay again')} onBack={go.back}>
      {failed(w.error)}
      {loaded(list, ({ items }) => (items.length ? <Group>{items.map((x) => <Row key={x.id} letters={initials(x.name)} title={x.name} sub={[x.shown, x.alias ?? x.number].filter(Boolean).join(', ')} right={<Button kind="danger" label={t('Take out')} disabled={w.busy} onPress={() => w.run(async () => { await mine('POST', `/receivers/${x.id}/remove`); await list.again(); })} />} />)}</Group> : <P center>{t('Nobody is here yet. After a payment you can keep the person.')}</P>))}
    </Screen>
  );
}
export type { PayBiller };
