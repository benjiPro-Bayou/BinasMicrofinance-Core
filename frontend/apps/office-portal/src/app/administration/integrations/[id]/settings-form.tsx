'use client';

import { useState } from 'react';
import { CheckField, Fields, Note, SelectField, TextArea, TextField } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { typed } from '@binas/staff-web/amounts';
import { core } from '@binas/staff-web/core';
import { corrected } from '@binas/staff-web/correcting';
import { useForm, useSaving } from '@binas/staff-web/data';
import { AccountField, CurrencyField, type Account, type useCurrencies } from '@binas/staff-web/ledger';
import { Form } from '@binas/staff-web/parts';
import { checkDigits, connections, named, settlements, signIns, signs, uses, useKinds, type Settings } from '../words';
import { ServicesPart } from './services-part';
import { Preview } from './preview';
import { Steps } from './steps';
import { Tests, testsOf } from './tests';

const right = 'partners.settings.save';
const parts = { connection: 'Connection', services: 'Services and messages', money: 'Settlement and ledger', limits: 'Limits and hours', fees: 'Fees', bills: 'Bills', access: 'What the partner may ask', tests: 'Try these settings' };
type Part = keyof typeof parts;

const plain = (s: Settings): Settings => {
  const some = (text?: string) => (text?.trim() ? typed(text) : undefined);
  return {
    ...s,
    connection: { ...s.connection, ...(s.connection.type === 'files' ? { signed: false } : { host_key: undefined, daily_files: undefined }), sponsor: s.connection.joined === 'sponsor' ? s.connection.sponsor : undefined, token_path: s.connection.sign_in === 'oauth2' ? s.connection.token_path : undefined, allowed_addresses: s.connection.allowed_addresses.map((a) => a.trim()).filter(Boolean) },
    money: { ...s.money, largest_open: typed(s.money.largest_open), warn_at: some(s.money.warn_at), load_at: some(s.money.load_at), stop_at: some(s.money.stop_at), settle_at: s.money.settle_at.map((t) => t.trim()).filter(Boolean) },
    limits: { ...s.limits, least: typed(s.limits.least), most: typed(s.limits.most), client_day: typed(s.limits.client_day), partner_day: typed(s.limits.partner_day), last_time: s.limits.last_time || undefined },
    fees: { ...s.fees, steps: s.fees.steps.map((x) => ({ until: typed(x.until), client: typed(x.client), partner: typed(x.partner) })) },
    bills: s.bills && { ...s.bills, least: some(s.bills.least), most: some(s.bills.most), late_charge: s.bills.late === 'charge' ? some(s.bills.late_charge) : undefined },
  };
};

const files: Record<Schemas['PartnerFileKind'], string> = { bill_file: 'File of bills each day', partner_report: 'File of their report each day' };

const whole = (text: string) => Number.parseInt(text.replace(/\D/g, ''), 10) || 0;

/** All settings are one version, so they are sent together, whatever part is open. */
export function SettingsForm({ id, of, newest, accounts, currencies, done }: { id: string; of: Settings; newest: number; accounts: Account[]; currencies: ReturnType<typeof useCurrencies>; done: () => void }) {
  const { f, set } = useForm({ settings: of, note: '', starts_at: '' }, right);
  const [part, setPart] = useState<Part>('connection');
  const saving = useSaving(right);
  const s = f.settings;
  const change = <K extends keyof Settings>(key: K, next: Partial<Settings[K]>) => set('settings', { ...s, [key]: { ...(s[key] as object), ...next } });
  const at = (path: string) => saving.at(`settings.${path}`);
  const wrong = saving.problem?.field?.match(/^settings\.(\w+)/)?.[1] as Part | undefined;
  return (
    <Form right={right} title="Settings" saving={saving} fields={['note', 'starts_at', 'settings.']} onSave={async () => {
      if (!f.note.trim()) return saving.miss('note');
      // A corrected request brings its time as the core writes it.
      const body = { number: newest, note: f.note, starts_at: f.starts_at ? new Date(f.starts_at).toISOString() : undefined, settings: plain(s) };
      if (await saving.save(body, (header) => core.POST('/partners/{id}/settings', { params: { path: { id }, header }, body }))) done();
    }}>
      <SelectField label="Part" value={part} onChange={(e) => setPart(e.target.value as Part)} options={named(parts)} hint="All parts are sent together" />
      <h3>{parts[part]}</h3>
      {part === 'connection' && <Connection of={s.connection} change={(next) => change('connection', next)} at={at} />}
      {part === 'services' && <ServicesPart of={s.services} files={s.connection.type === 'files'} change={(services) => set('settings', { ...s, services })} saving={saving} />}
      {part === 'services' && s.services.length > 0 && <Preview id={id} settings={plain(s)} />}
      {part === 'money' && <Money of={s.money} change={(next) => change('money', next)} at={at} accounts={accounts} currencies={currencies} />}
      {part === 'limits' && <Limits of={s.limits} change={(next) => change('limits', next)} at={at} />}
      {part === 'fees' && <Steps of={s.fees} change={(next) => change('fees', next)} at={at} />}
      {part === 'bills' && <Bills of={s.bills} set={(bills) => set('settings', { ...s, bills })} at={at} />}
      {part === 'access' && <Access of={s.access} change={(next) => change('access', next)} />}
      {part === 'tests' && <Tests id={id} settings={plain(s)} tests={testsOf(s)} />}
      <h3>This version</h3>
      <Fields>
        <TextField label="What changes and why" required wide maxLength={300} value={f.note} onChange={(e) => set('note', e.target.value)} problem={saving.at('note')} />
        <TextField label="Counts from" type="datetime-local" value={forInput(f.starts_at)} onChange={(e) => set('starts_at', e.target.value)} problem={saving.at('starts_at')} hint="Empty: as soon as it is approved" />
      </Fields>
      {wrong && <Note tone="bad">{parts[wrong] ?? 'Settings'}: {saving.problem!.text}</Note>}
      {corrected(right) && <Note>These are the settings that were sent back.</Note>}
    </Form>
  );
}

/** What the field of a browser takes: the time of this computer, without a zone. */
function forInput(text: string) {
  if (!/Z$|[+-]\d\d:\d\d$/.test(text)) return text;
  const at = new Date(text);
  return new Date(at.getTime() - at.getTimezoneOffset() * 60_000).toISOString().slice(0, 16);
}

type Props<K extends keyof Settings> = { of: NonNullable<Settings[K]>; change: (next: Partial<NonNullable<Settings[K]>>) => void; at: (path: string) => string | undefined };

function Connection({ of: c, change, at }: Props<'connection'>) {
  const played = c.type === 'simulator';
  return (
    <>
      <Fields>
        <SelectField label="Connection type" value={c.type} onChange={(e) => change({ type: e.target.value as typeof c.type })} options={named(connections)} problem={at('connection.type')} />
        {!played && (
          <>
            <SelectField label="Joined as" value={c.joined} onChange={(e) => change({ joined: e.target.value as typeof c.joined })} options={named({ direct: 'Direct member', sponsor: 'Through a sponsor bank' })} />
            {c.joined === 'sponsor' && <TextField label="Sponsor bank" required maxLength={100} value={c.sponsor ?? ''} onChange={(e) => change({ sponsor: e.target.value })} problem={at('connection.sponsor')} />}
            <TextField label="Test address" wide maxLength={300} value={c.test_address} onChange={(e) => change({ test_address: e.target.value.trim() })} problem={at('connection.test_address')} hint="Without a user name or password" />
            <TextField label="Live address" wide maxLength={300} value={c.live_address} onChange={(e) => change({ live_address: e.target.value.trim() })} problem={at('connection.live_address')} />
            <SelectField label="Sign in method" value={c.sign_in} onChange={(e) => change({ sign_in: e.target.value as typeof c.sign_in })} options={named(signIns)} />
            {c.sign_in === 'key' && c.type !== 'files' && <TextField label="Header for the key" maxLength={60} value={c.key_header ?? ''} onChange={(e) => change({ key_header: e.target.value.trim() })} problem={at('connection.key_header')} hint="Empty: Authorization" />}
            {c.sign_in === 'oauth2' && <TextField label="Path for tokens" required maxLength={300} value={c.token_path ?? ''} onChange={(e) => change({ token_path: e.target.value.trim() })} problem={at('connection.token_path')} />}
            {c.type === 'files' && <TextField label="Public key of the server" wide maxLength={1000} value={c.host_key ?? ''} onChange={(e) => change({ host_key: e.target.value })} problem={at('connection.host_key')} hint="Begins with ssh-ed25519 or ssh-rsa. Ask the partner for it by phone or letter" />}
            {c.type === 'files' && named(files).map(({ value: kind, name }) => {
              const list = c.daily_files ?? [];
              const n = list.findIndex((x) => x.kind === kind);
              return <TextField key={kind} label={name} wide maxLength={200} value={list[n]?.path ?? ''} onChange={(e) => change({ daily_files: [...list.filter((x) => x.kind !== kind), ...(e.target.value.trim() ? [{ kind, path: e.target.value.trim() }] : [])] })} problem={n < 0 ? undefined : at(`connection.daily_files.${n}.path`)} hint="Such as /out/{date}.csv. Empty: no such file" />;
            })}
          </>
        )}
        <TextField label="Wait for an answer, seconds" required inputMode="numeric" value={String(c.wait_seconds)} onChange={(e) => change({ wait_seconds: whole(e.target.value) })} problem={at('connection.wait_seconds')} hint="2 to 120" />
        <TextField label="Tries for questions" required inputMode="numeric" value={String(c.check_tries)} onChange={(e) => change({ check_tries: whole(e.target.value) })} problem={at('connection.check_tries')} hint="1 to 5. A payment is never sent twice" />
        {!played && <TextArea label="Networks from which the partner may ask us" value={c.allowed_addresses.join('\n')} onChange={(e) => change({ allowed_addresses: e.target.value.split('\n') })} problem={at('connection.allowed_addresses')} hint="One in each line, such as 196.188.0.0/24" />}
      </Fields>
      {!played && c.type !== 'files' && <CheckField label="We sign our messages with a key that both know" checked={c.signed} onChange={(e) => change({ signed: e.target.checked })} />}
      <Note>{played ? 'We play this partner ourselves. The live system does not take it.' : 'Passwords, keys and certificates are never written here. They belong in the secrets vault.'}</Note>
    </>
  );
}

function Money({ of: m, change, at, accounts, currencies }: Props<'money'> & { accounts: Account[]; currencies: ReturnType<typeof useCurrencies> }) {
  const level = (name: 'warn_at' | 'load_at' | 'stop_at') => ({ inputMode: 'decimal' as const, autoComplete: 'off', value: m[name] ?? '', onChange: (e: { target: { value: string } }) => change({ [name]: e.target.value }), problem: at(`money.${name}`) });
  return (
    <>
      <Fields>
        <SelectField label="Money out settles by" value={m.out} onChange={(e) => change({ out: e.target.value as typeof m.out })} options={named(settlements)} />
        <SelectField label="Money in settles by" value={m.in} onChange={(e) => change({ in: e.target.value as typeof m.in })} options={named(settlements)} />
        <CurrencyField of={currencies} value={m.currency} onChange={(currency) => change({ currency })} problem={at('money.currency')} />
        <TextField label="Settled at" value={m.settle_at.join(', ')} onChange={(e) => change({ settle_at: e.target.value.split(',').map((t) => t.trimStart()) })} problem={at('money.settle_at')} hint="Times with a comma between them, such as 10:00, 16:00" />
        <TextField label="Largest open amount" inputMode="decimal" autoComplete="off" value={m.largest_open} onChange={(e) => change({ largest_open: e.target.value })} problem={at('money.largest_open')} hint="What may be paid and not settled yet" />
        {m.out === 'with_partner' && (
          <>
            <TextField label="Warn below" required {...level('warn_at')} />
            <TextField label="Ask for a load below" required {...level('load_at')} />
            <TextField label="Stop payments below" required {...level('stop_at')} />
          </>
        )}
      </Fields>
      <h3>Ledger accounts</h3>
      <Fields>
        {named(uses).map(({ value: name, name: label }) => {
          const n = m.accounts.findIndex((a) => a.name === name);
          return (
            <AccountField key={name} label={label} accounts={accounts.filter((a) => !a.header && a.status === 'active' && useKinds[name].includes(a.kind))} value={m.accounts[n]?.account_id} problem={n < 0 ? undefined : at(`money.accounts.${n}.account_id`)}
              onChange={(account_id) => change({ accounts: [...m.accounts.filter((a) => a.name !== name), ...(account_id ? [{ name, account_id }] : [])] })} />
          );
        })}
      </Fields>
      <p className="soft">Leave an account empty when these payments do not need it. The overview says which ones are missing.</p>
    </>
  );
}

function Limits({ of: l, change, at }: Props<'limits'>) {
  const money = (name: 'least' | 'most' | 'client_day' | 'partner_day') => ({ required: true, inputMode: 'decimal' as const, autoComplete: 'off', value: l[name], onChange: (e: { target: { value: string } }) => change({ [name]: e.target.value }), problem: at(`limits.${name}`) });
  const time = (name: 'from' | 'until' | 'last_time') => ({ type: 'time', value: l[name] ?? '', onChange: (e: { target: { value: string } }) => change({ [name]: e.target.value }), problem: at(`limits.${name}`) });
  return (
    <>
      <Fields>
        <TextField label="Smallest payment" {...money('least')} />
        <TextField label="Largest payment" {...money('most')} />
        <TextField label="One client, one day" {...money('client_day')} />
        <TextField label="Whole partner, one day" {...money('partner_day')} />
        <TextField label="Works from" required {...time('from')} />
        <TextField label="Works until" required {...time('until')} />
        <TextField label="Last time for the settlement of the same day" {...time('last_time')} />
        <TextField label="Stop after failures in a row" required inputMode="numeric" value={String(l.stop_after)} onChange={(e) => change({ stop_after: whole(e.target.value) })} problem={at('limits.stop_after')} />
      </Fields>
      <p className="soft">The limits of the client and of the branch count too. The lowest one decides.</p>
    </>
  );
}

const newBills: Schemas['PartnerBills'] = { arrives: 'live', number_name: '', number_least: 6, number_most: 12, number_signs: 'digits', check_digit: 'none', amount: 'exact', late: 'accept', again_hours: 24, proof: 'reference' };

function Bills({ of: b, set, at }: { of?: Schemas['PartnerBills']; set: (next?: Schemas['PartnerBills']) => void; at: (path: string) => string | undefined }) {
  const change = (next: Partial<Schemas['PartnerBills']>) => set({ ...b!, ...next });
  const number = (name: 'number_least' | 'number_most' | 'again_hours') => ({ required: true, inputMode: 'numeric' as const, value: String(b![name]), onChange: (e: { target: { value: string } }) => change({ [name]: whole(e.target.value) }), problem: at(`bills.${name}`) });
  const money = (name: 'least' | 'most' | 'late_charge') => ({ inputMode: 'decimal' as const, autoComplete: 'off', value: b![name] ?? '', onChange: (e: { target: { value: string } }) => change({ [name]: e.target.value }), problem: at(`bills.${name}`) });
  return (
    <>
      <CheckField label="Clients pay bills of this partner" checked={!!b} onChange={(e) => set(e.target.checked ? newBills : undefined)} />
      {at('bills') && <Note tone="bad">{at('bills')}</Note>}
      {b && (
        <Fields>
          <SelectField label="How the bill arrives" value={b.arrives} onChange={(e) => change(e.target.value === 'order' ? { arrives: 'order', number_name: 'Order number', number_least: 1, number_most: 40, number_signs: 'letters_and_digits', check_digit: 'none', amount: 'exact', late: 'accept', again_hours: 0, proof: 'reference' } : { arrives: e.target.value as typeof b.arrives })} options={named({ live: 'Asked live', file: 'File every day', none: 'No bill, only a number and an amount', order: 'The company sends each order, for its mini app' })} />
          <TextField label="Name of the customer number" required maxLength={40} value={b.number_name} onChange={(e) => change({ number_name: e.target.value })} problem={at('bills.number_name')} hint="Such as Meter number" />
          <TextField label="Shortest number" {...number('number_least')} />
          <TextField label="Longest number" {...number('number_most')} />
          <SelectField label="Characters" value={b.number_signs} onChange={(e) => change({ number_signs: e.target.value as typeof b.number_signs })} options={named(signs)} />
          <SelectField label="Check digit" value={b.check_digit} onChange={(e) => change({ check_digit: e.target.value as typeof b.check_digit })} options={named(checkDigits)} />
          <SelectField label="Amount" value={b.amount} onChange={(e) => change({ amount: e.target.value as typeof b.amount })} options={named({ exact: 'Exactly the bill', part: 'The bill or a part of it', more: 'The bill or more', any: 'The client chooses' })} problem={at('bills.amount')} />
          <TextField label="Smallest payment" {...money('least')} hint="Empty: the limit of the partner" />
          <TextField label="Largest payment" {...money('most')} hint="Empty: the limit of the partner" />
          <SelectField label="After the due date" value={b.late} onChange={(e) => change({ late: e.target.value as typeof b.late })} options={named({ accept: 'Take it', charge: 'Take it with a charge', refuse: 'Refuse it' })} />
          {b.late === 'charge' && <TextField label="Charge for a late bill" required {...money('late_charge')} />}
          <TextField label="Warn about the same payment within, hours" {...number('again_hours')} />
          <SelectField label="Proof for the client" value={b.proof} onChange={(e) => change({ proof: e.target.value as typeof b.proof })} options={named({ reference: 'Reference of the partner', token: 'Token, such as for a power meter' })} />
        </Fields>
      )}
    </>
  );
}

const asks: Record<Settings['access']['may'][number], string> = { name_check: 'Check an account name', send: 'Send money to our clients', status: 'Ask for the status of a payment', balance: 'Read the balance of its own deposit', order: 'Send orders of its mini app' };

function Access({ of: a, change }: Omit<Props<'access'>, 'at'>) {
  return (
    <>
      {named(asks).map(({ value, name }) => (
        <CheckField key={value} label={name} checked={a.may.includes(value)} onChange={(e) => change({ may: e.target.checked ? [...a.may, value] : a.may.filter((m) => m !== value) })} />
      ))}
      <Fields><TextField label="Requests in a minute" required inputMode="numeric" value={String(a.requests_a_minute)} onChange={(e) => change({ requests_a_minute: whole(e.target.value) })} /></Fields>
    </>
  );
}
