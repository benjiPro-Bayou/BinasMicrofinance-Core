import React, { useEffect, useState } from 'react';
import { Linking } from 'react-native';
import { typedMoney } from '@binas/format';
import { t } from '@binas/languages';
import { Big, Button, Buttons, Card, Facts, Field, FormCard, Group, H, Note, P, Row, Screen, Seal, Select, Tabs, type Option } from '@binas/ui-mobile';
import { add, holds, mayNot, nextReceipt } from '../data/queue';
import { kept, own, paths, staffId, useRead } from '../data/reads';
import { asks } from '../data/session';
import type { S } from '../data/server';
import { useStore } from '../data/store';
import { useGo, useParams } from '../navigation/go';
import { Connection, EntryRow, Go, Parts, Sum, failed, loaded, useMine } from './parts';
import { addAmounts, amountText, isZero, less, momentText, newId, plainAmount, useWork } from './say';

type Place = { kind: 'loan' | 'account'; id: string; number: string; text: string; due?: string; received?: string };
const places = (c: S['CollectionClient']): Place[] => [
  ...c.loans.map((l): Place => ({ kind: 'loan', id: l.id, number: l.number, text: t('Loan'), due: l.due, received: l.paid })),
  ...c.savings.map((a): Place => ({ kind: 'account', id: a.id, number: a.number, text: a.product, received: a.paid })),
];
/** What was taken for a loan or an account on this phone and is not on a sheet of the office. */
const useTaken = () => { const line = useStore((s) => s.line); return (id: string) => addAmounts(['0', ...line.filter((e) => e.money && !e.money.counted && (e.body.loan_id === id || e.body.account_id === id)).map((e) => e.money!.amount)]); };

function People({ start }: { start: S['CollectionStart'] }) {
  const go = useGo();
  const taken = useTaken();
  const [open, setOpen] = useState<'due' | 'all'>('due');
  const due = start.clients.filter((c) => c.loans.some((l) => !isZero(l.due)));
  const list = open === 'due' ? due : start.clients;
  const sum = (c: S['CollectionClient']) => addAmounts(['0', ...c.loans.map((l) => l.due)]);
  return (
    <Parts>
      <Sum label={t('Due today')} value={`${start.currency} ${amountText(addAmounts(['0', ...due.map(sum)]))}`} facts={[[t('Clients'), String(due.length)], [t('Taken'), amountText(addAmounts(['0', ...start.clients.flatMap((c) => places(c).map((p) => taken(p.id)))]))]]} />
      <Tabs items={[['due', t('Due today')], ['all', t('All')]]} value={open} onChange={setOpen} />
      {list.length ? <Group>{list.map((c) => {
        const mine = addAmounts(['0', ...places(c).map((p) => taken(p.id))]);
        return <Row key={c.client.id} letters={c.client.name.slice(0, 2).toUpperCase()} title={c.client.name} sub={c.group?.name ?? c.number} amount={`${start.currency} ${amountText(sum(c))}`} chip={!isZero(mine) ? ['good', t('{amount} taken', { amount: amountText(mine) })] : c.loans.some((l) => l.late_days > 0) ? ['bad', t('Late')] : undefined} onPress={() => go.to('Take', { client: c.client.id, name: c.client.name })} />;
      })}</Group> : <P center>{t('Nobody has to pay today.')}</P>}
    </Parts>
  );
}
export function Collect() {
  const go = useGo();
  const staff = staffId();
  const day = useRead<S['CollectionStart']>(staff ? paths.sheet(staff) : null);
  const held = useStore((s) => holds(s).amount);
  const currency = useStore((s) => s.own?.rule.currency ?? '');
  return (
    <Screen title={t('Collect')} tabs>
      <Connection />
      <Group><Row icon="wallet" title={t('Cash with you')} amount={`${currency} ${amountText(held)}`} onPress={() => go.to('Cash')} /></Group>
      {staff ? loaded(day, (d) => <People start={d} />) : <Note kind="warn">{t('Your user belongs to no member of staff, so there are no clients of yours. Ask an administrator.')}</Note>}
    </Screen>
  );
}
/** The sheet of one group. */
export function Sheet() {
  const go = useGo();
  const p = useParams('Sheet');
  const day = useRead<S['CollectionStart']>(paths.groupSheet(p.group));
  return <Screen title={p.name} onBack={go.back}>{loaded(day, (d) => <People start={d} />)}</Screen>;
}

export function Take() {
  const go = useGo();
  const p = useParams('Take');
  const loans = useRead<S['LoanList']>(paths.loansOf(p.client));
  const accounts = useRead<S['AccountList']>(paths.accountsOf(p.client));
  const [due, setDue] = useState<S['CollectionClient']>();
  const [at, setAt] = useState('');
  const [amount, setAmount] = useState('');
  const [other, setOther] = useState('');
  const [note, setNote] = useState('');
  const [check, setCheck] = useState(false);
  const w = useWork();
  const rules = useStore((s) => s.own?.rule);
  useStore((s) => s.line);
  useEffect(() => { kept<S['CollectionStart']>(paths.sheet(staffId())).then((d) => setDue(d?.data.clients.find((c) => c.client.id === p.client))).catch(() => {}); }, [p.client]);
  const currency = rules?.currency ?? '';
  const found = new Map<string, Place>();
  for (const x of due ? places(due) : []) found.set(x.id, x);
  for (const l of loans.data?.items ?? []) if (l.status === 'active' && l.currency === currency && !found.has(l.id)) found.set(l.id, { kind: 'loan', id: l.id, number: l.number, text: l.product.name });
  for (const a of accounts.data?.items ?? []) if (a.status === 'active' && a.kind !== 'fixed_deposit' && a.currency === currency && !found.has(a.id)) found.set(a.id, { kind: 'account', id: a.id, number: a.number, text: a.product.name });
  const list = [...found.values()];
  const wanted = at || p.loan || p.account || '';
  const to = list.find((x) => x.id === wanted) ?? list[0];
  const sum = plainAmount(amount);
  const good = /^\d+(\.\d{1,2})?$/.test(sum) && !isZero(sum);
  const stop = mayNot(good ? sum : '0');
  const save = () => w.run(async () => {
    if (!to || !good || mayNot(sum)) return;
    const receipt = await nextReceipt();
    const id = newId();
    const taken_at = new Date().toISOString();
    await add({
      id, kind: 'collection', client: p.client, title: p.name, sub: `${to.text} ${to.number}`, method: 'PUT', path: `/field-collections/${id}`,
      body: { receipt: receipt.n, client_id: p.client, ...(to.kind === 'loan' ? { loan_id: to.id } : { account_id: to.id }), currency, amount: sum, paid_by: other.trim() || undefined, note: note.trim() || undefined, taken_at } satisfies S['FieldCollectionInput'],
      money: { amount: sum, currency, receipt: receipt.text, counted: false },
    });
    go.swap('Receipt', { id });
  });
  return (
    <Screen title={check ? t('Count the money') : t('Take money')} onBack={check ? () => setCheck(false) : go.back}>
      {stop === 'most' ? <Note kind="bad" action={t('My cash')} onAction={() => go.to('Cash')}>{t('You may hold {amount} at most. Hand over your cash first.', { amount: `${currency} ${amountText(rules?.most_cash ?? '')}` })}</Note> : null}
      {stop === 'long' ? <Note kind="bad">{t('This phone was without a connection for too long. Connect it before you take more money.')}</Note> : null}
      {check && to ? (
        <>
          <Big value={`${currency} ${amountText(sum)}`}>{p.name}</Big>
          <Card><Facts bare rows={[[t('For'), `${to.text} ${to.number}`], ...(other.trim() ? [[t('Paid by'), other.trim()] as [string, string]] : [])]} /></Card>
          <P>{t('Count the money in front of the client. Then give the receipt.')}</P>
          {failed(w.error)}
          <Go label={t('I have {amount}', { amount: `${currency} ${amountText(sum)}` })} busy={w.busy} off={!!stop} onPress={() => void save()} />
        </>
      ) : (
        <>
          <Group><Row icon="user" title={p.name} sub={due?.number} /></Group>
          {list.length ? null : <Note>{loans.busy || accounts.busy ? t('One moment') : t('No open loan or savings account of this client is on the phone.')}</Note>}
          {to ? (
            <FormCard>
              <Select label={t('For')} value={to.id} onChange={setAt} options={list.map((x): Option => ({ id: x.id, label: `${x.text} ${x.number}`, sub: x.due && !isZero(x.due) ? t('Due today: {amount}', { amount: amountText(x.due) }) : undefined }))} />
              <Field need label={t('Amount, {currency}', { currency })} value={amount} onChange={(v) => setAmount(typedMoney(v))} keys="decimal-pad" hint={to.due && !isZero(to.due) ? t('Due today: {amount}', { amount: amountText(to.due) }) : undefined} />
              {to.due && !isZero(to.due) ? <Button kind="plain" label={t('The amount that is due')} onPress={() => setAmount(amountText(to.due!))} /> : null}
              <Field label={t('Paid by somebody else')} value={other} onChange={setOther} caps="words" max={120} hint={t('The name, when it is not the client')} />
              <Field label={t('Note')} value={note} onChange={setNote} lines={2} max={300} />
            </FormCard>
          ) : null}
          <Go label={t('Continue')} off={!to || !good || !!stop} onPress={() => setCheck(true)} />
        </>
      )}
    </Screen>
  );
}
export function Receipt() {
  const go = useGo();
  const { id } = useParams('Receipt');
  const e = useStore((s) => s.line).find((x) => x.id === id);
  const me = useStore((s) => s.me);
  if (!e?.money) return <Screen title={t('Receipt')} onBack={go.back}><P center>{t('This is not on the phone any more.')}</P></Screen>;
  const text = `${me?.office.name ?? ''}\n${t('Receipt')} ${e.money.receipt}\n${e.title}\n${e.sub}\n${e.money.currency} ${amountText(e.money.amount)}\n${momentText(e.at)}\n${me?.name ?? ''}`;
  return (
    <Screen title={t('Receipt')} onBack={go.back}>
      <Seal />
      <Big value={`${e.money.currency} ${amountText(e.money.amount)}`}>{e.title}</Big>
      <Card><Facts bare rows={[[t('Receipt'), e.money.receipt], [t('For'), e.sub], ...(e.body.paid_by ? [[t('Paid by'), String(e.body.paid_by)] as [string, string]] : []), [t('Time'), momentText(e.at)], [t('Taken by'), me?.name ?? ''], [t('Branch'), me?.office.name ?? '']]} /></Card>
      <Note>{t('Write this number in the passbook of the client. The client gets an SMS when the cash is counted at the branch.')}</Note>
      <Buttons>
        <Button label={t('Done')} onPress={go.back} />
        <Button kind="plain" icon="message-square" label={t('Write it in an SMS')} onPress={() => void Linking.openURL(`sms:?body=${encodeURIComponent(text)}`).catch(() => {})} />
      </Buttons>
    </Screen>
  );
}

export function Cash() {
  const go = useGo();
  const s = useStore((x) => x);
  const { amount, currency } = holds(s);
  const waits = useMine((e) => !!e.money);
  const list = useRead<S['FieldCollectionList']>('/field-own/collections');
  const known = s.own?.cash.find((c) => c.currency === currency);
  const w = useWork();
  const [done, setDone] = useState(false);
  const hand = () => w.run(async () => {
    await asks<S['FieldHandedOver']>({ method: 'POST', path: '/field-handovers', body: { currency }, number: newId() });
    setDone(true);
    await own();
    list.again();
  });
  const rule = s.own?.rule;
  return (
    <Screen title={t('My cash')} onBack={go.back}>
      <Connection />
      <Sum label={t('Cash with you')} value={`${currency} ${amountText(amount)}`} facts={[[t('At most'), amountText(rule?.most_cash ?? '0')], [t('Handed over, not counted'), amountText(known?.handed ?? '0')]]} />
      {known?.problems ? <Note kind="warn">{t('{n} entries do not fit at the office. Correct them in the office portal under Field work.', { n: known.problems })}</Note> : null}
      {done ? <Note>{t('The teller has your list now. Give the cash at the counter. It leaves your hands when the teller counted it.')}</Note> : null}
      {failed(w.error)}
      {waits.some((e) => e.state === 'waits') ? <Note kind="info">{t('Some entries are not sent yet. Hand over when they are at the office.')}</Note> : null}
      <Go icon="hand-coins" label={t('Hand over at the branch')} busy={w.busy} off={!s.online || waits.some((e) => e.state === 'waits') || less(amount, '0.01')} onPress={() => void hand()} />
      {s.online ? null : <P>{t('Handing over needs a connection.')}</P>}
      {waits.length ? <><H>{t('On this phone')}</H><Group>{waits.map((e) => <EntryRow key={e.id} e={e} onPress={() => go.to('Receipt', { id: e.id })} />)}</Group></> : null}
      <H>{t('At the office')}</H>
      {loaded(list, (d) => (d.items.length ? <Group>{d.items.map((c) => <Row key={c.id} icon="receipt" title={c.client.name} sub={`${c.receipt} · ${c.number}`} under={momentText(c.taken_at)} amount={`${c.currency} ${amountText(c.amount)}`} chip={c.problem && c.state === 'held' ? ['bad', t('Does not fit')] : ({ held: ['wait', t('With you')], handed: ['info', t('Handed over')], booked: ['good', t('Booked')], cancelled: ['bad', t('Taken back')] } as const)[c.state] as never} />)}</Group> : <P center>{t('Nothing yet.')}</P>))}
    </Screen>
  );
}
/** Money out needs the office at the same moment: the balance, the limit and the yes of a second person. */
export function Withdraw() {
  const go = useGo();
  const p = useParams('Withdraw');
  const online = useStore((s) => s.online);
  const accounts = useRead<S['AccountList']>(paths.accountsOf(p.client));
  const [at, setAt] = useState('');
  const [amount, setAmount] = useState('');
  const [note, setNote] = useState('');
  const [asked, setAsked] = useState(false);
  const w = useWork();
  const held = useStore((s) => holds(s));
  const list = (accounts.data?.items ?? []).filter((a) => a.kind === 'savings' && a.status === 'active' && a.currency === held.currency);
  const from = list.find((a) => a.id === at) ?? list[0];
  const sum = plainAmount(amount);
  const good = /^\d+(\.\d{1,2})?$/.test(sum) && !isZero(sum);
  if (!online) return (
    <Screen title={t('Withdrawal')} onBack={go.back}>
      <Note kind="bad">{t('A withdrawal needs a connection. Without one nobody can see whether the money is there. Nothing was paid out.')}</Note>
      <P>{t('Go where there is a connection, or send the client to the branch.')}</P>
      <Button kind="plain" label={t('Back')} onPress={go.back} />
    </Screen>
  );
  const ask = () => w.run(async () => {
    const answer = await asks({ method: 'PUT', path: `/field-payouts/${newId()}`, number: newId(), body: { account_id: from!.id, amount: sum, note: note.trim() || undefined } satisfies S['FieldPayoutInput'] });
    if (answer.status === 202) setAsked(true); else { await own(); go.back(); }
  });
  return (
    <Screen title={t('Withdrawal')} onBack={go.back}>
      <Group><Row icon="user" title={p.name} /><Row icon="wallet" title={t('Cash with you')} amount={`${held.currency} ${amountText(held.amount)}`} /></Group>
      {asked ? <><Seal kind="wait" /><Note kind="warn">{t('Somebody at the office says yes or no now. Give the money only when the answer is yes. You find it under Checks, My requests.')}</Note><Button label={t('My requests')} onPress={() => go.swap('Inbox')} /></> : loaded(accounts, () => (from ? (
        <>
          <FormCard>
            <Select label={t('From')} value={from.id} onChange={setAt} options={list.map((a) => ({ id: a.id, label: `${a.product.name} ${a.number}`, sub: `${a.currency} ${amountText(a.available)}` }))} />
            <Field need label={t('Amount, {currency}', { currency: held.currency })} value={amount} onChange={(v) => setAmount(typedMoney(v))} keys="decimal-pad" error={good && less(held.amount, sum) ? t('You do not hold so much cash.') : undefined} />
            <Field label={t('Note')} value={note} onChange={setNote} lines={2} max={300} />
          </FormCard>
          {failed(w.error)}
          <Go label={t('Ask the office')} busy={w.busy} off={!good || less(held.amount, sum)} onPress={() => void ask()} />
        </>
      ) : <P center>{t('This client has no open savings account.')}</P>))}
    </Screen>
  );
}
