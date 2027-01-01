'use client';

import { useState } from 'react';
import { Receipt as Paper } from 'lucide-react';
import { amountText, isZero, plainAmount, type PayBiller, type PayPlaces, type Payments } from '@binas/client-parts';
import { typedMoney } from '@binas/format';
import { currentLanguage, t } from '@binas/languages';
import { Card, SearchBox, SelectField, TextField } from '@binas/ui-web';
import { useAccounts } from '../shared/accounts';
import { empty, Failed, Form, List, loaded, MoneyField, Page, Send, useMine } from '../shared/kit';
import { Confirm, PaymentRows, useAsk, usePayFrom } from './payments';

const usePlaces = () => useMine<PayPlaces>(`/pay/places?language=${currentLanguage()}`);
export function Bills() {
  const places = usePlaces();
  const [word, setWord] = useState('');
  const [of, setOf] = useState<PayBiller>();
  const { today } = useAccounts();
  const paid = useMine<Payments>(today ? `/payments?month=${today.slice(0, 7)}` : null);
  if (of) return <Page title={of.name}><Bill key={of.id} of={of} onBack={() => setOf(undefined)} /></Page>;
  return (
    <Page title={t('Bills and airtime')}>
      <div className="beside">
        <Card title={t('Who do you pay?')}>
          {loaded(places, ({ billers }) => {
            const some = billers.filter((b) => b.name.toLowerCase().includes(word.trim().toLowerCase()));
            return <>{billers.length > 8 && <SearchBox label={t('Name of the company')} value={word} onChange={setWord} />}{some.length ? <List items={some.map((b) => ({ key: b.id, icon: Paper, title: b.name, sub: b.forms[0]?.title ?? b.number_name, onClick: () => setOf(b) }))} /> : empty(t('No company is there now.'))}</>;
          })}
        </Card>
        <Card title={t('Good to know')}><p>{t('You see the name, the amount, the day and the fee before you pay. A bill that is paid cannot be paid again, neither here nor in the app.')}</p></Card>
      </div>
      {loaded(paid, ({ items }) => <section className="stack"><h2>{t('Paid this month')}</h2><PaymentRows rows={items.filter((r) => r.kind === 'bill')} label={t('Paid this month')} empty={t('No bill this month.')} /></section>)}
    </Page>
  );
}
/** A form that the menu builder put into the menu. */
export function BillForm({ id }: { id: string }) {
  const places = usePlaces();
  return loaded(places, ({ billers }) => {
    const b = billers.find((x) => x.forms.some((f) => f.id === id));
    return b ? <Page title={b.name}><Bill of={b} form={id} /></Page> : <Page title={t('Bills and airtime')}>{empty(t('This is not there any more.'))}</Page>;
  });
}
function Bill({ of: b, form: first, onBack }: { of: PayBiller; form?: string; onBack?: () => void }) {
  const payer = usePayFrom();
  const a = useAsk();
  const [form, setForm] = useState(first ?? b.forms[0]?.id ?? '');
  const [number, setNumber] = useState('');
  const [values, setValues] = useState<Record<string, string>>({});
  const [text, setText] = useState('');
  const f = b.forms.find((x) => x.id === form);
  const amount = plainAmount(text);
  const full = f ? f.fields.every((x) => !x.needed || values[x.key]?.trim()) : !!number.trim();
  const asks = !b.finds && !f?.fields.some((x) => x.kind === 'money');
  const put = (key: string, x: string) => { setValues({ ...values, [key]: x }); a.clear(); };
  const off = !full || (asks && (!amount || isZero(amount))) || !payer.from;
  if (a.q) return <Confirm question={a.q} onBack={a.back} />;
  return (
    <section className="card narrow">
      <Form label={b.name} onSend={() => { if (!off) void a.ask({ kind: 'bill', account_id: payer.from!.id, biller_id: b.id, form_id: f?.id, number: f ? undefined : number, values: f ? values : undefined, amount: asks ? amount : undefined }); }}>
        {b.forms.length > 1 && <SelectField label={t('What do you pay?')} value={form} options={b.forms.map((x) => ({ value: x.id, name: x.title }))} onChange={(e) => { setForm(e.target.value); setValues({}); a.clear(); }} />}
        {f ? f.fields.map((x) => (x.kind === 'list'
          ? <SelectField key={x.key} label={x.label} required={x.needed} hint={x.help} value={values[x.key] ?? ''} options={[...(values[x.key] ? [] : [{ value: '', name: t('Choose') }]), ...x.choices.map((c) => ({ value: c.value, name: c.label }))]} onChange={(e) => put(x.key, e.target.value)} />
          : <TextField key={x.key} label={x.label} required={x.needed} hint={x.help} type={x.kind === 'date' ? 'date' : x.kind === 'phone' ? 'tel' : 'text'} inputMode={x.kind === 'digits' ? 'numeric' : x.kind === 'money' ? 'decimal' : undefined} autoComplete="off" maxLength={x.most ?? 200} value={x.kind === 'money' ? typedMoney(values[x.key] ?? '') : values[x.key] ?? ''} onChange={(e) => put(x.key, x.kind === 'money' ? plainAmount(e.target.value) : e.target.value)} />))
          : <TextField label={b.number_name} required autoComplete="off" maxLength={60} value={number} onChange={(e) => { setNumber(e.target.value.replace(/\s/g, '')); a.clear(); }} />}
        {asks && <MoneyField label={t('Amount, {currency}', { currency: b.currency })} value={text} onChange={(x) => { setText(x); a.clear(); }} hint={b.least && b.most ? t('From {least} to {most}', { least: amountText(b.least), most: amountText(b.most) }) : undefined} />}
        {payer.field}
        <Failed text={a.error || payer.error} />
        <div className="row"><Send label={b.finds ? t('Look for the bill') : t('Continue')} busy={a.busy} off={off} />{onBack && <button type="button" className="button" onClick={onBack}>{t('Back')}</button>}</div>
      </Form>
    </section>
  );
}
