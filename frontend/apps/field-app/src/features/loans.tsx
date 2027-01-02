import React, { useEffect, useState } from 'react';
import { typedMoney } from '@binas/format';
import { t } from '@binas/languages';
import { Button, Card, Check, Facts, Field, FormCard, Group, Note, P, PhotoBox, Row, Screen, Select, Tabs } from '@binas/ui-mobile';
import { add } from '../data/queue';
import { MY_CLIENTS, paths, plusDays, someClient, staffId, today, useRead, type Kept } from '../data/reads';
import { asks } from '../data/session';
import type { S } from '../data/server';
import { useStore } from '../data/store';
import * as vault from '../data/vault';
import { useGo, useParams } from '../navigation/go';
import { DayField, isDay } from './clients';
import { EntryRow, Go, failed, loaded, useForm, useMine } from './parts';
import { takePhoto } from './photo';
import { SignBox } from './sign';
import { amountText, dayText, isZero, less, newId, plainAmount, useWork } from './say';

const isAmount = (typed: string) => /^\d+(\.\d{1,2})?$/.test(plainAmount(typed)) && !isZero(plainAmount(typed));
export function Loan() {
  const go = useGo();
  const p = useParams('Loan');
  const full = useRead<S['LoanFull']>(paths.loan(p.id));
  const mine = useMine((e) => e.body.loan_id === p.id || e.path === `/late-loans/${p.id}/contacts`);
  const [what, setWhat] = useState<'plan' | 'done'>('plan');
  return (
    <Screen title={t('Loan {number}', { number: p.number })} onBack={go.back}>
      {loaded(full, (d) => {
        const rows = d.plan.filter((x) => (what === 'done') === !!x.done_on);
        return (
          <>
            <Card><Facts bare rows={[[t('Client'), d.loan.client.name], [t('Product'), d.loan.product.name], [t('Paid out'), `${d.loan.currency} ${amountText(d.loan.amount)}, ${dayText(d.loan.paid_on)}`], [t('Still to pay'), `${d.loan.currency} ${amountText(d.loan.balance)}`], [t('Payments'), t('{done} of {all}', { done: d.paid_payments, all: d.payments })], ...(isZero(d.loan.late) ? [] : [[t('Late'), `${amountText(d.loan.late)}, ${t('{n} days late', { n: d.loan.late_days })}`] as [string, string]])]} /></Card>
            {mine.length ? <Group>{mine.map((e) => <EntryRow key={e.id} e={e} onPress={() => go.to('EntryPage', { id: e.id })} />)}</Group> : null}
            <Button icon="hand-coins" label={t('Take a payment')} onPress={() => go.to('Take', { client: d.loan.client.id, name: d.loan.client.name, loan: d.loan.id })} />
            {isZero(d.loan.late) ? null : <Button kind="plain" icon="phone" label={t('Write what the client said')} onPress={() => go.to('Contact', { id: d.loan.id, name: d.loan.client.name })} />}
            <Tabs items={[['plan', t('To come')], ['done', t('Paid')]]} value={what} onChange={setWhat} />
            {rows.length ? <Group>{rows.slice(0, 60).map((x) => <Row key={x.number} icon="calendar" title={dayText(x.due)} sub={t('Payment {n}', { n: x.number })} amount={`${d.loan.currency} ${amountText(x.done_on ? x.amounts.total : x.open)}`} chip={x.done_on ? undefined : x.late_days > 0 ? ['bad', t('{n} days late', { n: x.late_days })] : undefined} />)}</Group> : <P center>{t('Nothing here.')}</P>}
          </>
        );
      })}
    </Screen>
  );
}
type Shot = { key: string; name: string; content: string };
/** An application with the signature of the client. Without a connection it waits on the phone. */
export function LoanNew() {
  const go = useGo();
  const p = useParams('LoanNew');
  const online = useStore((s) => s.online);
  const products = useRead<S['CalculatorProductList']>(paths.calculator);
  const form = useRead<S['LoanApplicationForm']>(paths.loanForm);
  const [at, setAt] = useState('');
  const [sign, setSign] = useState<Shot>();
  const [paper, setPaper] = useState<Shot>();
  const [told, setTold] = useState(false);
  const [cost, setCost] = useState<S['LoanAnswer']>();
  const f = useForm({ amount: '', count: '', purpose: '', income: '', expenses: '', others: '', payout: plusDays(today(), 7), note: '' });
  const w = useWork();
  const list = products.data?.items ?? [];
  const x = list.find((i) => i.id === at) ?? list[0];
  const purposes = (form.data?.lists as Record<string, string[]> | undefined)?.purpose ?? [];
  const v = f.f;
  const amount = plainAmount(v.amount);
  const count = Number(v.count || x?.count_usual || 0);
  const out = !x || !isAmount(v.amount) ? '' : x.amount_least && less(amount, x.amount_least) ? t('At least {amount}', { amount: amountText(x.amount_least) }) : x.amount_most && less(x.amount_most, amount) ? t('At most {amount}', { amount: amountText(x.amount_most) }) : '';
  const wrongCount = !!x && ((x.count_least ?? 1) > count || (x.count_most ?? 999) < count);
  const ok = !!x && isAmount(v.amount) && !out && !wrongCount && isDay(v.payout) && !!v.purpose.trim() && !!sign && told;
  const ask = () => w.run(async () => setCost((await asks<S['LoanAnswerList']>({ method: 'POST', path: paths.calculator, number: newId(), body: { loans: [{ product_id: x!.id, amount, count, date: v.payout }] } satisfies S['LoanQuestionList'] })).body.loans[0]));
  const shoot = () => w.run(async () => { const got = await takePhoto('paper'); if (typeof got !== 'string') setPaper({ key: newId(), ...got }); else if (got !== 'no') w.setError(got === 'denied' ? t('Allow the camera in the settings of the phone.') : t('A picture is not clear or too large. Take it again.')); });
  const save = () => w.run(async () => {
    const id = newId();
    const files = [sign!, ...(paper ? [paper] : [])];
    const money = (s: string) => (isAmount(s) ? plainAmount(s) : undefined);
    await add({
      id, kind: 'application', client: p.client, needs: p.needs, title: p.name, sub: `${x!.name}, ${x!.currency} ${amountText(amount)}`, method: 'PUT', path: `/loan-applications/${id}`, files,
      body: { version: 0, client_id: p.client, product_id: x!.id, officer_id: staffId(), count, payout_on: v.payout, note: v.note.trim() || undefined, guarantors: [], security: [], files: files.map((s) => `file:${s.key}`), members: [{ client_id: p.client, amount, purpose: v.purpose.trim(), income: money(v.income), expenses: money(v.expenses), other_loans: money(v.others) }] } satisfies S['LoanApplicationInput'],
    });
    go.swap('EntryPage', { id });
  });
  return (
    <Screen title={t('Ask for a loan')} onBack={go.back}>
      <Group><Row icon="user" title={p.name} /></Group>
      {loaded(products, () => (x ? (
        <>
          <FormCard>
            <Select label={t('Loan product')} value={x.id} options={list.map((i) => ({ id: i.id, label: i.name, sub: i.currency }))} onChange={(k) => { setAt(k); setCost(undefined); }} />
            <Field need label={t('Amount, {currency}', { currency: x.currency })} value={v.amount} onChange={(k) => { f.up('amount')(typedMoney(k)); setCost(undefined); }} keys="decimal-pad" error={out || (f.tried && !isAmount(v.amount) ? t('Please fill this in.') : undefined)} hint={x.amount_least && x.amount_most ? t('{least} to {most}', { least: amountText(x.amount_least), most: amountText(x.amount_most) }) : undefined} />
            <Field label={t('Number of payments')} value={v.count || String(x.count_usual)} onChange={(k) => { f.up('count')(k.replace(/\D/g, '')); setCost(undefined); }} keys="number-pad" error={wrongCount ? t('{least} to {most}', { least: x.count_least ?? 1, most: x.count_most ?? 999 }) : undefined} />
            {purposes.length ? <Select need label={t('What the money is for')} value={v.purpose} options={purposes.map((k) => ({ id: k, label: k }))} onChange={f.up('purpose')} /> : <Field need label={t('What the money is for')} value={v.purpose} onChange={f.up('purpose')} error={f.need('purpose')} max={200} />}
            <DayField need label={t('Money wanted on')} value={v.payout} onChange={f.up('payout')} tried={f.tried} />
          </FormCard>
          <FormCard>
            <Field label={t('Income a month')} value={v.income} onChange={(k) => f.up('income')(typedMoney(k))} keys="decimal-pad" />
            <Field label={t('Expenses a month')} value={v.expenses} onChange={(k) => f.up('expenses')(typedMoney(k))} keys="decimal-pad" />
            <Field label={t('Payments for other loans a month')} value={v.others} onChange={(k) => f.up('others')(typedMoney(k))} keys="decimal-pad" />
            <Field label={t('Note')} value={v.note} onChange={f.up('note')} lines={2} max={500} />
          </FormCard>
          {cost ? <Card><Facts bare rows={[[t('Paid out'), amountText(cost.payout)], [t('Interest'), amountText(cost.interest)], [t('Fees'), amountText(cost.fees)], [t('One payment'), amountText(cost.installments[0]?.payment ?? '0')]]} total={[t('To pay back'), `${cost.currency} ${amountText(cost.repaid)}`]} /></Card> : null}
          {online ? <Button kind="plain" icon="calculator" label={t('What it costs')} disabled={!isAmount(v.amount) || !!out || wrongCount || w.busy} onPress={() => void ask()} /> : <P>{t('What it costs is counted at the office. The client reads the costs before the loan is paid out.')}</P>}
          <PhotoBox label={t('A paper about the income or the business')} done={!!paper} onPress={() => void shoot()} />
          <SignBox label={t('The client signs here')} onDone={(png) => setSign(png ? { key: newId(), name: 'signature.png', content: png } : undefined)} />
          <Check label={t('The client knows that this asks for a loan and that the office decides')} value={told} onChange={setTold} />
          {f.tried && !ok ? <Note kind="bad">{t('Something is missing. Look at the amount, the purpose, the signature and the last line.')}</Note> : null}
          {failed(w.error)}
          <Go label={t('Save the application')} busy={w.busy} onPress={() => { f.setTried(true); if (ok) void save(); }} />
        </>
      ) : <P center>{t('There is no loan product now.')}</P>))}
    </Screen>
  );
}
export function SavingsNew() {
  const go = useGo();
  const p = useParams('SavingsNew');
  const [like, setLike] = useState('');
  useEffect(() => { vault.take<Kept<S['Client'][]>>(MY_CLIENTS).then((d) => setLike(someClient(d?.data ?? []) ?? '')).catch(() => {}); }, [p.client, p.needs]);
  const own = useRead<S['AccountForm']>(p.needs ? null : paths.savings(p.client));
  const others = useRead<S['AccountForm']>(like ? paths.savings(like) : null);
  const products = own.data ? own : others;
  const [at, setAt] = useState('');
  const [sign, setSign] = useState<Shot>();
  const w = useWork();
  const list = (products.data?.items ?? []).filter((x) => !x.why_not.length);
  const x = list.find((i) => i.id === at) ?? list[0];
  const save = () => w.run(async () => {
    const id = newId();
    await add({ id, kind: 'opening', client: p.client, needs: p.needs, title: p.name, sub: x!.name, method: 'PUT', path: `/accounts/${id}/opening`, body: { client_id: p.client, product_id: x!.id, staff_id: staffId() || undefined, people: [] } satisfies S['AccountOpening'] });
    // The signature is a paper of the client, and the account does not need it.
    await add({ kind: 'paper', client: p.client, needs: id, title: p.name, sub: t('Signature'), method: 'PUT', path: `/clients/${p.client}/papers/${newId()}`, files: [sign!], body: { version: 0, kind: 'signature', files: [`file:${sign!.key}`], status: 'active', note: x!.name } satisfies S['ClientPaperInput'] });
    go.swap('EntryPage', { id });
  });
  return (
    <Screen title={t('Open a savings account')} onBack={go.back}>
      <Group><Row icon="user" title={p.name} /></Group>
      {loaded(products, () => (x ? (
        <>
          <FormCard><Select label={t('Savings product')} value={x.id} options={list.map((i) => ({ id: i.id, label: i.name }))} onChange={setAt} /></FormCard>
          <SignBox label={t('The client signs here')} onDone={(png) => setSign(png ? { key: newId(), name: 'signature.png', content: png } : undefined)} />
          <P>{t('Somebody at the office checks it. You can take the first deposit when the account is open.')}</P>
          {failed(w.error)}
          <Go label={t('Save')} busy={w.busy} off={!sign} onPress={() => void save()} />
        </>
      ) : <P center>{t('There is no savings product now.')}</P>))}
    </Screen>
  );
}
export function Late() {
  const go = useGo();
  const list = useRead<S['LateLoanList']>(paths.late(staffId()));
  return (
    <Screen title={t('Late loans')} onBack={go.back}>
      {loaded(list, (d) => (d.items.length ? <Group>{d.items.map(({ loan: l, promise }) => <Row key={l.id} icon="hand-coins" title={l.client.name} sub={promise ? t('Promised {amount} for {day}', { amount: amountText(promise.amount), day: dayText(promise.pay_on) }) : l.number} amount={`${l.currency} ${amountText(l.late)}`} chip={['bad', t('{n} days late', { n: l.late_days })]} onPress={() => go.to('Loan', { id: l.id, number: l.number })} />)}</Group> : <P center>{t('No loan of yours is late.')}</P>))}
    </Screen>
  );
}
export function Contact() {
  const go = useGo();
  const p = useParams('Contact');
  const late = useRead<S['LateLoanFull']>(paths.lateLoan(p.id));
  const list = useRead<S['LateLoanList']>(paths.late(staffId()));
  const [how, setHow] = useState<S['ContactHow']>('visit');
  const [who, setWho] = useState<S['ContactWho']>('client');
  const [reason, setReason] = useState<S['DelayReason'] | ''>('');
  const [promised, setPromised] = useState(false);
  const f = useForm({ said: '', amount: '', day: plusDays(today(), 3) });
  const w = useWork();
  const version = late.data?.late.version ?? list.data?.items.find((x) => x.loan.id === p.id)?.version;
  const ok = !promised || (isAmount(f.f.amount) && isDay(f.f.day));
  const save = () => w.run(async () => {
    await add({ kind: 'contact', title: p.name, sub: promised ? t('Promise of {amount}', { amount: f.f.amount }) : t('Talk about a late loan'), method: 'POST', path: `/late-loans/${p.id}/contacts`, body: { version: version ?? 0, how, who, on: today(), at: new Date().toTimeString().slice(0, 5), said: f.f.said.trim() || undefined, reason: reason || undefined, ...(promised ? { amount: plainAmount(f.f.amount), pay_on: f.f.day, remind: true } : {}) } satisfies S['ContactInput'] });
    go.back();
  });
  return (
    <Screen title={t('What the client said')} onBack={go.back}>
      <Group><Row icon="user" title={p.name} /></Group>
      <FormCard>
        <Select label={t('How')} value={how} options={[{ id: 'visit', label: t('At a visit') }, { id: 'call', label: t('On the phone') }, { id: 'branch', label: t('At the branch') }]} onChange={setHow} />
        <Select label={t('With whom')} value={who} options={[{ id: 'client', label: t('The client') }, { id: 'guarantor', label: t('A guarantor') }, { id: 'family', label: t('Somebody of the family') }, { id: 'nobody', label: t('Nobody was there') }]} onChange={setWho} />
        <Select label={t('Why it is late')} value={reason} options={[{ id: '', label: t('Not known') }, { id: 'illness', label: t('Illness') }, { id: 'bad_sales', label: t('Bad sales') }, { id: 'lost_job', label: t('Lost the job') }, { id: 'harvest', label: t('The harvest') }, { id: 'disagrees', label: t('Does not agree') }, { id: 'moved', label: t('Moved away') }, { id: 'other', label: t('Something else') }]} onChange={setReason} />
        <Field label={t('What was said')} value={f.f.said} onChange={f.up('said')} lines={3} max={1000} />
        <Check label={t('The client promised to pay')} value={promised} onChange={setPromised} />
        {promised ? <><Field need label={t('Amount')} value={f.f.amount} onChange={(k) => f.up('amount')(typedMoney(k))} keys="decimal-pad" /><DayField need label={t('Will pay on')} value={f.f.day} onChange={f.up('day')} tried={f.tried} /></> : null}
      </FormCard>
      {failed(w.error)}
      <Go label={t('Save')} busy={w.busy} off={!ok || version === undefined} onPress={() => void save()} />
    </Screen>
  );
}
