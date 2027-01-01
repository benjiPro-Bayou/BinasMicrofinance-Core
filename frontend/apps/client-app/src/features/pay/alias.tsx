import React, { useState } from 'react';
import { t } from '@binas/languages';
import { Button, Buttons, Chip, Field, FormCard, Group, H, Note, P, Pairs, Row, Screen, Select, Switch, Tabs, Txt, type IconName, type Tone } from '@binas/ui-mobile';
import { View } from 'react-native';
import type { Alias, AliasCode, Input } from '../../data/server';
import { newId } from '../../data/id';
import { useMine } from '../../data/mine';
import { mine } from '../../data/session';
import { showBanner } from '../../data/store';
import { useGo, useParams } from '../../navigation/go';
import { useCards } from '../accounts/cards';
import { failed, Go, loaded } from '../loaded';
import { codeOf, dayText, useWork, why } from '../say';
import { CodeField, PinPage } from '../signin/pages';

const icons: Record<Alias['kind'], IconName> = { phone: 'smartphone', name: 'at-sign', email: 'message-square', national_id: 'file-lock-2', merchant: 'shopping-cart', qr: 'qr-code' };
const kind = (k: Alias['kind']) => ({ phone: () => t('Phone number'), name: () => t('Chosen name'), email: () => t('Email'), national_id: () => t('National ID'), merchant: () => t('Merchant number'), qr: () => t('QR code') })[k]();
const state = (a: Alias): [Tone, string] => (a.state === 'active' ? ['good', t('In use')] : a.state === 'paused' ? ['info', t('Paused')] : ['wait', t('Code missing')]);
const useAliases = () => useMine<{ items: Alias[] }>('/aliases');

/** What others can write instead of the account number. */
export function Aliases() {
  const go = useGo();
  const list = useAliases();
  return (
    <Screen title={t('My short names')} onBack={go.back}>
      <P>{t('With your phone number or a name that you choose, others can send you money without your account number. They see your name as the rules allow it, and nothing else.')}</P>
      {loaded(list, ({ items }) => { const some = items.filter((a) => a.state !== 'deleted'); return some.length ? <Group>{some.map((a) => <Row key={a.id} icon={icons[a.kind]} title={a.shown} sub={`${kind(a.kind)}, ${a.accounts.map((x) => x.account.number).join(', ')}`} chip={state(a)} onPress={() => go.to('AliasPage', { id: a.id })} />)}</Group> : <P center>{t('You have none yet.')}</P>; })}
      <Button icon="plus" label={t('Add a short name')} onPress={() => go.to('AliasNew')} />
    </Screen>
  );
}

export function AliasNew() {
  const go = useGo();
  const { cards, own } = useCards();
  const w = useWork();
  const [id] = useState(newId);
  const [what, setWhat] = useState<'phone' | 'name'>('phone');
  const [value, setValue] = useState('');
  const [into, setInto] = useState('');
  const [wide, setWide] = useState(false);
  const [pin, setPin] = useState(false);
  const can = own.filter((a) => a.kind === 'savings' && a.state === 'active');
  const to = can.find((a) => a.id === (into || cards.data?.default_id)) ?? can[0];
  if (pin) return <PinPage title={t('Enter your PIN')} sub={t('So that only you can do this.')} onBack={() => setPin(false)} onFull={async (secret) => {
    try { await mine('POST', '/aliases', { id, version: 0, kind: what, value: value.trim(), accounts: [to!.id], wide: what === 'phone' && wide, pin: secret } satisfies Input['alias']); } catch (e) {
      if (codeOf(e).startsWith('pin_')) return why(e);
      setPin(false);
      w.setError(why(e));
      return;
    }
    go.swap('AliasPage', { id });
  }} />;
  return (
    <Screen title={t('Add a short name')} onBack={go.back}>
      <Tabs value={what} onChange={(x) => { setWhat(x); setValue(''); w.setError(''); }} items={[['phone', t('Phone number')], ['name', t('Chosen name')]]} />
      {loaded(cards, () => (to ? (
        <>
          <FormCard>
            {what === 'phone' ? <Field key="phone" need label={t('Your mobile number')} value={value} onChange={setValue} max={30} keys="phone-pad" hint={t('We send a code to it, to see that it is yours')} />
              : <Field key="name" need label={t('The name you want')} value={value} onChange={setValue} max={40} caps="none" hint={t('Small letters, digits and points. It starts with a letter.')} />}
            <Select label={t('The money goes to')} value={to.id} onChange={setInto} options={can.map((a) => ({ id: a.id, label: a.product, sub: a.number }))} />
          </FormCard>
          {what === 'phone' ? <Group><View style={{ flexDirection: 'row', alignItems: 'center', gap: 14, minHeight: 68 }}><View style={{ flex: 1 }}><Txt w="semi" size={14.5}>{t('Other banks may find it too')}</Txt></View><Switch label={t('Other banks may find it too')} value={wide} onChange={setWide} /></View></Group> : null}
          {failed(w.error)}
          <Go label={t('Continue')} busy={w.busy} off={value.trim().length < 3} onPress={() => { w.setError(''); setPin(true); }} />
        </>
      ) : <P center>{t('You have no account that can get money.')}</P>))}
    </Screen>
  );
}

export function AliasPage() {
  const go = useGo();
  const { id } = useParams('AliasPage');
  const list = useAliases();
  const a = list.data?.items.find((x) => x.id === id);
  const w = useWork();
  const [sent, setSent] = useState<AliasCode>();
  const [code, setCode] = useState('');
  const [sure, setSure] = useState(false);
  const [pin, setPin] = useState(false);
  const to = (next: string, secret?: string) => mine('POST', `/aliases/${id}/state`, { version: a!.version, state: next, pin: secret } satisfies Input['aliasState']);
  if (pin) return <PinPage title={t('Enter your PIN')} sub={t('So that only you can do this.')} onBack={() => setPin(false)} onFull={async (secret) => {
    try { await to('active', secret); await list.again(); setPin(false); } catch (e) { if (codeOf(e).startsWith('pin_')) return why(e); setPin(false); w.setError(why(e)); }
  }} />;
  return (
    <Screen title={a ? a.shown : t('My short names')} onBack={go.back}>
      {loaded(list, () => (a && a.state !== 'deleted' ? (
        <>
          <View style={{ flexDirection: 'row' }}><Chip tone={state(a)[0]}>{state(a)[1]}</Chip></View>
          <Pairs rows={[[t('Type'), kind(a.kind)], [t('The money goes to'), a.accounts.map((x) => x.account.number).join(', ')], [t('Other banks find it'), a.wide ? t('Yes') : t('No')], ...(a.paused_until ? [[t('Paused until'), dayText(a.paused_until)] as [string, string]] : [])]} />
          {a.state === 'waiting' ? (sent ? (
            <>
              <H>{t('Enter the code')}</H>
              <CodeField value={code} onChange={(x) => { setCode(x); w.setError(''); }} />
              {sent.test_code ? <Note>{t('This is a test copy. The code is {code}.', { code: sent.test_code })}</Note> : null}
              <Go label={t('Confirm')} busy={w.busy} off={code.length < 6} onPress={() => w.run(async () => { await mine('POST', `/aliases/${id}/proof`, { code }); await list.again(); showBanner(t('It is ready'), t('Others can find you with {name} now.', { name: a.shown }), 'check'); }, () => setCode(''))} />
            </>
          ) : <P>{t('It works after you wrote the code that we send to this number.')}</P>) : null}
          {failed(w.error)}
          <Buttons>
            {a.state === 'waiting' ? <Button kind={sent ? 'plain' : 'main'} label={sent ? t('Send again') : t('Send me the code')} disabled={w.busy} onPress={() => w.run(async () => setSent(await mine<AliasCode>('POST', `/aliases/${id}/code`)))} /> : null}
            {a.state === 'active' ? <Button kind="plain" label={t('Pause it')} disabled={w.busy} onPress={() => w.run(async () => { await to('paused'); await list.again(); })} /> : null}
            {a.state === 'paused' ? <Button label={t('Use it again')} disabled={w.busy} onPress={() => setPin(true)} /> : null}
            {sure ? <Note kind="warn">{t('Nobody can send money with it any more, and nobody can take it for some months.')}</Note> : null}
            <Button kind="danger" label={sure ? t('Yes, take it away') : t('Take it away')} disabled={w.busy} onPress={() => (sure ? w.run(async () => { await to('deleted'); await list.again(); go.back(); }) : setSure(true))} />
          </Buttons>
        </>
      ) : <P>{t('This is not there any more.')}</P>))}
    </Screen>
  );
}
