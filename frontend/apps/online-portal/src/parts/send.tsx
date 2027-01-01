'use client';

import Link from 'next/link';
import { useSearchParams } from 'next/navigation';
import { useEffect, useRef, useState } from 'react';
import { Landmark, Users } from 'lucide-react';
import { amountText, dayText, isZero, newId, oftenText, plainAmount, type Input, type PayPlaces, type Receiver, type Repeat, type Repeats, type SavedReceiver } from '@binas/client-parts';
import { currentLanguage, t } from '@binas/languages';
import { Button, Card, Chip, Note, SelectField, Table, TextField } from '@binas/ui-web';
import { useAccounts, type Own } from '../shared/accounts';
import { empty, Failed, Form, Go, List, loaded, MoneyField, Page, Pairs, Send, useMine, useMoney, useWork, WithCode, type Keep } from '../shared/kit';
import { mine, useBank } from '../shared/state';
import { Confirm, hrefFor, useAsk, usePayFrom } from './payments';

const useReceivers = () => useMine<{ items: SavedReceiver[] }>('/receivers');
/** What is good to know beside a transfer. */
const Good = ({ from, children }: { from?: Own; children?: React.ReactNode }) => {
  const { money } = useMoney();
  return <Card title={t('Good to know')}><Pairs rows={[from && [t('Can use'), money(from.currency, from.free)], [t('Fee'), t('You see it before you pay')]]} />{children}</Card>;
};
const New = () => <p className="soft">{t('Somebody new can get only less money in the first days. This protects you when another person has your password.')}</p>;

/** Finds somebody by phone, chosen name or account number, and shows the name before any money moves. */
function Finder({ currency, first, onFound }: { currency: string; first?: string; onFound: (r: Receiver, value: string) => void }) {
  const [value, setValue] = useState(first ?? '');
  const w = useWork();
  const find = (x: string) => w.run(async () => onFound(await mine<Receiver>('POST', '/pay/find', { value: x.trim(), currency } satisfies Input['find']), x.trim()));
  const asked = useRef('');
  useEffect(() => { if (first && asked.current !== first) { asked.current = first; setValue(first); void find(first); } }, [first]); // eslint-disable-line react-hooks/exhaustive-deps
  return (
    <Form label={t('Find the receiver')} onSend={() => { if (value.trim().length >= 3) void find(value); }}>
      <TextField label={t('Phone, chosen name or account number')} required value={value} maxLength={200} autoComplete="off" autoCapitalize="none" spellCheck={false} hint={t('Of somebody here or at another bank who can be found')} onChange={(e) => { setValue(e.target.value); w.setError(''); }} />
      <Failed text={w.error} />
      <Send label={t('Find the receiver')} busy={w.busy} off={value.trim().length < 3} />
    </Form>
  );
}
const keepOf = (r: Receiver, value: string): Keep => ({ shown: r.name, ...(/^\d{10,}$/.test(value) && r.here ? { number: value } : { alias: value }) });

export function SendPerson() {
  const params = useSearchParams();
  const { me } = useBank();
  const saved = useReceivers();
  const payer = usePayFrom(params.get('from') ?? undefined);
  const a = useAsk();
  const currency = payer.from?.currency ?? me?.currency ?? '';
  const [found, setFound] = useState<{ r: Receiver; value: string }>();
  const [text, setText] = useState('');
  const [note, setNote] = useState('');
  const wanted = saved.data?.items.find((x) => x.id === params.get('receiver'));
  const amount = plainAmount(text);
  if (a.q) return <Page title={t('To a person')}><Confirm question={a.q} keep={found && !wanted ? keepOf(found.r, found.value) : undefined} onBack={a.back} /></Page>;
  return (
    <Page title={t('To a person')}>
      <div className="beside">
        <div className="card">
          {!found ? <Finder currency={me?.currency ?? currency} first={wanted ? wanted.alias ?? wanted.number : undefined} onFound={(r, value) => setFound({ r, value })} /> : (
            <Form label={t('To a person')} onSend={() => { if (amount && !isZero(amount) && payer.from) void a.ask({ kind: 'person', account_id: payer.from.id, found_id: found.r.id, amount, note: note.trim() || undefined }); }}>
              <List items={[{ key: 'to', icon: Users, title: found.r.name, sub: [found.r.shown, found.r.bank, found.r.payer].filter(Boolean).join(', '), right: <Button onClick={() => { setFound(undefined); a.clear(); }}>{t('Change')}</Button> }]} />
              <p>{t('Look at the name. Money that was sent to somebody else is hard to get back.')}</p>
              {payer.field}
              <MoneyField label={t('Amount, {currency}', { currency })} value={text} onChange={(x) => { setText(x); a.clear(); }} />
              <TextField label={t('Note')} value={note} maxLength={140} placeholder={t('For example: my part of the rent')} onChange={(e) => setNote(e.target.value)} />
              <Failed text={a.error || payer.error} />
              <Send label={t('Continue')} busy={a.busy} off={!amount || isZero(amount) || !payer.from} />
            </Form>
          )}
        </div>
        <div className="stack">
          {!!saved.data?.items.length && <Card title={t('People I pay again')} right={<Link href="/receivers">{t('Change this list')}</Link>}><List items={saved.data.items.slice(0, 8).map((x) => ({ key: x.id, icon: x.bank_id ? Landmark : Users, title: x.name, sub: x.shown || x.alias || x.number, href: hrefFor(x) }))} /></Card>}
          <Good from={payer.from}><New /></Good>
        </div>
      </div>
    </Page>
  );
}

const targetsOf = (own: Own[], from?: Own) => own.filter((x) => x.kind !== 'loan' && x.kind !== 'share' && x.kind !== 'fixed_deposit' && x.state === 'active' && x.currency === from?.currency && x.id !== from?.id);
const IntoField = ({ targets, value, onChange }: { targets: Own[]; value?: string; onChange: (id: string) => void }) => (targets.length ? <SelectField label={t('To')} required value={value} options={targets.map((x) => ({ value: x.id, name: `${x.product} ${x.number}` }))} onChange={(e) => onChange(e.target.value)} /> : <Note>{t('You have no other account that can get this money.')}</Note>);
export function SendOwn() {
  const { own } = useAccounts();
  const payer = usePayFrom();
  const a = useAsk();
  const [into, setInto] = useState('');
  const [text, setText] = useState('');
  const amount = plainAmount(text);
  const targets = targetsOf(own, payer.from);
  const to = targets.find((x) => x.id === into) ?? targets[0];
  if (a.q) return <Page title={t('Between my accounts')}><Confirm question={a.q} onBack={a.back} /></Page>;
  return (
    <Page title={t('Between my accounts')}>
      <div className="beside">
        <div className="card">
          <Form label={t('Between my accounts')} onSend={() => { if (amount && !isZero(amount) && payer.from && to) void a.ask({ kind: 'own', account_id: payer.from.id, to_account_id: to.id, amount }); }}>
            {payer.field}
            {payer.from && <IntoField targets={targets} value={to?.id} onChange={setInto} />}
            <MoneyField label={payer.from ? t('Amount, {currency}', { currency: payer.from.currency }) : t('Amount')} value={text} onChange={(x) => { setText(x); a.clear(); }} />
            <Failed text={a.error || payer.error} />
            <Send label={t('Continue')} busy={a.busy} off={!amount || isZero(amount) || !payer.from || !to} />
          </Form>
        </div>
        <Good from={payer.from}><p className="soft">{t('Money between your own accounts needs no code and does not count in a budget.')}</p></Good>
      </div>
    </Page>
  );
}

export function SendBank() {
  const params = useSearchParams();
  const saved = useReceivers().data?.items.find((x) => x.id === params.get('receiver'));
  const places = useMine<PayPlaces>(`/pay/places?language=${currentLanguage()}`);
  const payer = usePayFrom();
  const a = useAsk();
  const [f, setF] = useState<{ bank?: string; number?: string }>({});
  const [name, setName] = useState('');
  const [text, setText] = useState('');
  const [note, setNote] = useState('');
  const bank = f.bank ?? saved?.bank_id ?? '';
  const number = f.number ?? saved?.number ?? '';
  const amount = plainAmount(text);
  const off = !bank || number.length < 4 || !amount || isZero(amount) || !payer.from;
  if (a.q) return <Page title={t('To another bank')}><Confirm question={a.q} keep={saved ? undefined : { shown: '', bank_id: bank, number }} onBack={a.back} /></Page>;
  return (
    <Page title={t('To another bank')}>
      <div className="beside">
        <div className="card">
          {loaded(places, ({ banks }) => (banks.length ? (
            <Form label={t('To another bank')} onSend={() => { if (!off) void a.ask({ kind: 'bank', account_id: payer.from!.id, bank_id: bank, number, amount, name: name.trim() || undefined, note: note.trim() || undefined }); }}>
              {payer.field}
              <SelectField label={t('Bank or wallet')} required value={bank} options={[...(bank ? [] : [{ value: '', name: t('Choose') }]), ...banks.map((b) => ({ value: b.id, name: b.name }))]} onChange={(e) => { setF({ ...f, bank: e.target.value }); a.clear(); }} />
              <TextField label={t('Number there')} required inputMode="numeric" autoComplete="off" maxLength={60} value={number} onChange={(e) => { setF({ ...f, number: e.target.value.replace(/\s/g, '') }); a.clear(); }} />
              {(a.no?.problem === 'name_missing' || name) && <TextField label={t('Name of the receiver')} required maxLength={200} value={name} onChange={(e) => setName(e.target.value)} />}
              <MoneyField label={payer.from ? t('Amount, {currency}', { currency: payer.from.currency }) : t('Amount')} value={text} onChange={(x) => { setText(x); a.clear(); }} hint={t('You see the name and the fee before you pay')} />
              <TextField label={t('Note')} value={note} maxLength={140} onChange={(e) => setNote(e.target.value)} />
              <Failed text={a.error || payer.error} />
              <Send label={t('Continue')} busy={a.busy} off={off} />
            </Form>
          ) : empty(t('No other bank can be reached at the moment.'))))}
        </div>
        <Good from={payer.from}><New /><p className="soft">{t('If the other bank does not answer, the money stays on hold and the payment says "Being checked".')}</p></Good>
      </div>
    </Page>
  );
}

const last = (r: Repeat): string => (r.last === 'paid' ? t('Paid {day}', { day: dayText(r.last_on!) }) : r.last === 'again' ? t('Not enough money {day}. It is tried again.', { day: dayText(r.last_on!) }) : r.last === 'failed' ? t('Not paid {day}', { day: dayText(r.last_on!) }) : '');
/** Payments to an account here that the day end makes by itself. */
export function Repeating() {
  const { money } = useMoney();
  const page = useMine<Repeats>('/repeats');
  const [adds, setAdds] = useState(false);
  const [stops, setStops] = useState('');
  const w = useWork();
  return (
    <Page title={t('Repeating payments')} right={!adds && <Button look="main" onClick={() => setAdds(true)}>{t('Add one')}</Button>}>
      <p>{t('The system makes them by itself on their day. You can stop each one at any time.')}</p>
      <Failed text={w.error} />
      {loaded(page, (d) => (
        <>
          {adds && <NewRepeat today={d.today} done={async () => { await page.again(); setAdds(false); }} stop={() => setAdds(false)} />}
          <Table label={t('Repeating payments')} rows={d.items} rowKey={(r) => r.id} empty={t('You have none yet.')} columns={[
            { name: t('Name'), cell: (r) => r.name }, { name: t('From'), cell: (r) => r.account_number }, { name: t('To'), cell: (r) => r.to }, { name: t('Amount'), right: true, cell: (r) => money(r.currency, r.amount) }, { name: t('How often'), cell: (r) => (r.every ? oftenText(r.every, r.unit) : t('Once')) },
            { name: t('Next'), cell: (r) => (r.state === 'active' && r.next_on ? dayText(r.next_on) : '') }, { name: t('Until'), cell: (r) => (r.until_on ? dayText(r.until_on) : t('No end')) }, { name: t('Last time'), cell: last },
            { name: t('State'), cell: (r) => (r.state !== 'active' ? <Chip tone="off">{r.state === 'done' ? t('Over') : t('Stopped')}</Chip> : stops === r.id ? <span className="row"><Go look="danger" label={t('Yes, stop it')} busy={w.busy} onClick={() => w.run(async () => { await mine('POST', `/repeats/${r.id}/stop`); await page.again(); setStops(''); })} /><Button onClick={() => setStops('')}>{t('Keep it')}</Button></span> : <Button look="danger" onClick={() => setStops(r.id)}>{t('Stop')}</Button>) },
          ]} />
        </>
      ))}
    </Page>
  );
}
function NewRepeat({ today, done, stop }: { today: string; done: () => Promise<void>; stop: () => void }) {
  const { me } = useBank();
  const { own } = useAccounts();
  const payer = usePayFrom();
  const [id] = useState(newId);
  const [who, setWho] = useState<'own' | 'person'>('own');
  const [found, setFound] = useState<Receiver>();
  const [into, setInto] = useState('');
  const [f, setF] = useState({ name: '', amount: '', often: '1 months', first: today, until: '' });
  const [code, setCode] = useState(false);
  const w = useWork();
  const targets = targetsOf(own, payer.from);
  const to = targets.find((x) => x.id === into) ?? targets[0];
  const amount = plainAmount(f.amount);
  const [every, unit] = f.often.split(' ') as [string, Repeat['unit']];
  const off = !f.name.trim() || !amount || isZero(amount) || !payer.from || !f.first || (who === 'own' ? !to : !found);
  const send = async (pin?: string) => {
    await mine('POST', '/repeats', { id, name: f.name.trim(), account_id: payer.from!.id, ...(who === 'own' ? { to_account_id: to!.id } : { found_id: found!.id }), amount, every: Number(every), unit, first_on: f.first, until_on: f.until || undefined, pin } satisfies Input['repeat']);
    await done();
  };
  const time = (n: number, u: Repeat['unit']) => ({ value: `${n} ${u}`, name: oftenText(n, u) });
  if (code) return <section className="card narrow"><h2>{t('Add a repeating payment')}</h2><p>{t('{amount} to {name}, {often}, from {day}.', { amount: `${payer.from!.currency} ${amountText(amount)}`, name: found!.name, often: oftenText(Number(every), unit).toLowerCase(), day: dayText(f.first) })}</p><WithCode action={t('Add it')} onCode={send} onBack={() => setCode(false)} /></section>;
  return (
    <section className="card narrow">
      <h2>{t('Add a repeating payment')}</h2>
      <SelectField label={t('Who gets it?')} value={who} options={[{ value: 'own', name: t('One of my accounts') }, { value: 'person', name: t('Somebody with an account here') }]} onChange={(e) => { setWho(e.target.value as 'own'); setFound(undefined); }} />
      {who === 'person' && !found && <Finder currency={me?.currency ?? ''} onFound={(r) => { if (r.here) setFound(r); else w.setError(t('Only a payment to an account here can repeat itself.')); }} />}
      {(who === 'own' || found) && (
        <Form label={t('Add a repeating payment')} onSend={() => { if (off) return; if (who === 'own') void w.run(() => send()); else setCode(true); }}>
          {found && <List items={[{ key: 'to', icon: Users, title: found.name, sub: found.shown, right: <Button onClick={() => setFound(undefined)}>{t('Change')}</Button> }]} />}
          <TextField label={t('Name')} required maxLength={60} value={f.name} placeholder={t('For example: for the school')} onChange={(e) => setF({ ...f, name: e.target.value })} />
          {payer.field}
          {who === 'own' && payer.from && <IntoField targets={targets} value={to?.id} onChange={setInto} />}
          <MoneyField label={payer.from ? t('Amount, {currency}', { currency: payer.from.currency }) : t('Amount')} value={f.amount} onChange={(x) => setF({ ...f, amount: x })} />
          <SelectField label={t('How often')} value={f.often} options={[time(1, 'weeks'), time(2, 'weeks'), time(1, 'months'), time(3, 'months')]} onChange={(e) => setF({ ...f, often: e.target.value })} />
          <TextField label={t('First day')} required type="date" min={today} value={f.first} onChange={(e) => setF({ ...f, first: e.target.value })} />
          <TextField label={t('Last day')} type="date" min={f.first} value={f.until} hint={t('Empty when it has no end')} onChange={(e) => setF({ ...f, until: e.target.value })} />
          <Failed text={w.error} />
          <div className="row"><Send label={who === 'own' ? t('Add it') : t('Continue')} busy={w.busy} off={off} /><Button onClick={stop}>{t('Back')}</Button></div>
        </Form>
      )}
      {who === 'person' && !found && <><Failed text={w.error} /><Button onClick={stop}>{t('Back')}</Button></>}
    </section>
  );
}
