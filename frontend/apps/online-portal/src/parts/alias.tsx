'use client';

import { useState } from 'react';
import { Download, Printer } from 'lucide-react';
import { aliasKind, aliasState, amountText, dayText, isZero, newId, plainAmount, squares, written, type Alias, type AliasCode, type Input } from '@binas/client-parts';
import { t } from '@binas/languages';
import { Button, Card, CheckField, Note, SelectField, Table, TextField } from '@binas/ui-web';
import { useAccounts, usePayers, type Own } from '../shared/accounts';
import { CodeField, empty, Failed, Form, loaded, MoneyField, Page, Send, State, TestCode, useMine, useWork, WithCode } from '../shared/kit';
import { mine, useBank } from '../shared/state';

/** What others can write or read in place of the account number. */
export function Aliases() {
  const list = useMine<{ items: Alias[] }>('/aliases');
  const { own } = useAccounts();
  const usual = usePayers().usual;
  const can = own.filter((a) => a.kind === 'savings' && a.state === 'active');
  const w = useWork();
  const [sure, setSure] = useState('');
  const [again, setAgain] = useState<Alias>();
  const [proves, setProves] = useState<{ of: Alias; sent?: AliasCode }>();
  const [code, setCode] = useState('');
  const to = (a: Alias, state: string, pin?: string) => mine('POST', `/aliases/${a.id}/state`, { version: a.version, state, pin } satisfies Input['aliasState']);
  return (
    <Page title={t('My short names')}>
      <p>{t('With your phone number or a name that you choose, others can send you money without your account number. They see your name as the rules allow it, and nothing else.')}</p>
      <Failed text={w.error} />
      {loaded(list, ({ items }) => (
        <Table label={t('My short names')} rows={items.filter((a) => a.state !== 'deleted')} rowKey={(a) => a.id} empty={t('You have none yet.')} columns={[
          { name: t('Short name'), cell: (a) => a.shown }, { name: t('Type'), cell: (a) => aliasKind(a.kind) }, { name: t('The money goes to'), cell: (a) => a.accounts.map((x) => x.account.number).join(', ') }, { name: t('Other banks find it'), cell: (a) => (a.wide ? t('Yes') : t('No')) },
          { name: t('State'), cell: (a) => <><State of={aliasState(a)} />{a.paused_until && ` ${dayText(a.paused_until)}`}</> },
          { name: t('Change'), cell: (a) => (
            <span className="row">
              {a.state === 'waiting' && <Button disabled={w.busy} onClick={() => w.run(async () => { setCode(''); setProves({ of: a, sent: await mine<AliasCode>('POST', `/aliases/${a.id}/code`) }); })}>{t('Send me the code')}</Button>}
              {a.state === 'active' && <Button disabled={w.busy} onClick={() => w.run(async () => { await to(a, 'paused'); await list.again(); })}>{t('Pause it')}</Button>}
              {a.state === 'paused' && <Button onClick={() => setAgain(a)}>{t('Use it again')}</Button>}
              <Button look="danger" disabled={w.busy} onClick={() => (sure === a.id ? w.run(async () => { await to(a, 'deleted'); await list.again(); setSure(''); }) : setSure(a.id))}>{sure === a.id ? t('Yes, take it away') : t('Take it away')}</Button>
            </span>
          ) },
        ]} />
      ))}
      {sure && <Note tone="wait">{t('Nobody can send money with it any more, and nobody can take it for some months.')}</Note>}
      {again && <section className="card narrow"><h2>{t('Use it again')}: {again.shown}</h2><WithCode action={t('Use it again')} onBack={() => setAgain(undefined)} onCode={async (pin) => { await to(again, 'active', pin); await list.again(); setAgain(undefined); }} /></section>}
      {proves && (
        <section className="card narrow">
          <h2>{t('Enter the code')}</h2>
          <p>{t('We sent 6 digits by SMS to {name}.', { name: proves.of.shown })}</p>
          <Form label={t('Enter the code')} onSend={() => { if (code.length === 6) void w.run(async () => { await mine('POST', `/aliases/${proves.of.id}/proof`, { code }); await list.again(); setProves(undefined); }); }}>
            <CodeField value={code} onChange={setCode} />
            {proves.sent?.test_code && <TestCode code={proves.sent.test_code} />}
            <div className="row"><Send label={t('Confirm')} busy={w.busy} off={code.length < 6} /><Button onClick={() => setProves(undefined)}>{t('Back')}</Button></div>
          </Form>
        </section>
      )}
      <div className="beside">{can.length ? <><Add can={can} usual={usual} done={list.again} /><Qr can={can} usual={usual} /></> : empty(t('You have no account that can get money.'))}</div>
    </Page>
  );
}
function Add({ can, usual, done }: { can: Own[]; usual?: Own; done: () => Promise<void> }) {
  const [id, setId] = useState(newId);
  const [f, setF] = useState({ what: 'phone' as 'phone' | 'name', value: '', into: '', wide: false });
  const [code, setCode] = useState(false);
  const into = can.find((a) => a.id === f.into) ?? usual ?? can[0]!;
  const save = async (pin: string) => {
    await mine('POST', '/aliases', { id, version: 0, kind: f.what, value: f.value.trim(), accounts: [into.id], wide: f.what === 'phone' && f.wide, pin } satisfies Input['alias']);
    await done();
    setId(newId());
    setF({ ...f, value: '' });
    setCode(false);
  };
  return (
    <Card title={t('Add a short name')}>
      {code ? <WithCode action={t('Add it')} onBack={() => setCode(false)} onCode={save}><p><strong>{f.value}</strong></p></WithCode> : (
        <Form label={t('Add a short name')} onSend={() => { if (f.value.trim().length >= 3) setCode(true); }}>
          <SelectField label={t('Type')} value={f.what} options={[{ value: 'phone', name: t('Phone number') }, { value: 'name', name: t('Chosen name') }]} onChange={(e) => setF({ ...f, what: e.target.value as 'phone', value: '' })} />
          {f.what === 'phone' ? <TextField key="phone" label={t('Your mobile number')} required type="tel" maxLength={30} value={f.value} hint={t('We send a code to it, to see that it is yours')} onChange={(e) => setF({ ...f, value: e.target.value })} /> : <TextField key="name" label={t('The name you want')} required maxLength={40} autoCapitalize="none" spellCheck={false} value={f.value} hint={t('Small letters, digits and points. It starts with a letter.')} onChange={(e) => setF({ ...f, value: e.target.value })} />}
          <SelectField label={t('The money goes to')} value={into.id} options={can.map((a) => ({ value: a.id, name: `${a.product} ${a.number}` }))} onChange={(e) => setF({ ...f, into: e.target.value })} />
          {f.what === 'phone' && <CheckField label={t('Other banks may find it too')} checked={f.wide} onChange={(e) => setF({ ...f, wide: e.target.checked })} />}
          <Send label={t('Continue')} off={f.value.trim().length < 3} />
        </Form>
      )}
    </Card>
  );
}
/** The own QR code. Who reads it still sees the name that the server gives. */
function Qr({ can, usual }: { can: Own[]; usual?: Own }) {
  const { start, me } = useBank();
  const [pick, setPick] = useState('');
  const [text, setText] = useState('');
  const a = can.find((x) => x.id === pick) ?? usual ?? can[0]!;
  const amount = plainAmount(text);
  const wants = amount && !isZero(amount) ? amount : undefined;
  const code = squares(written({ institution: start!.institution, to: a.number, amount: wants }));
  const svg = `<svg xmlns="http://www.w3.org/2000/svg" width="600" height="600" viewBox="-4 -4 ${code.size + 8} ${code.size + 8}"><rect x="-4" y="-4" width="100%" height="100%" fill="#fff"/><path d="${code.path}" fill="#0a1740"/></svg>`;
  const download = () => { const at = URL.createObjectURL(new Blob([svg], { type: 'image/svg+xml' })); const link = document.createElement('a'); link.href = at; link.download = `${a.number}.svg`; link.click(); setTimeout(() => URL.revokeObjectURL(at), 60_000); };
  return (
    <Card title={t('My QR code')}>
      <svg className="qr-own" role="img" aria-label={t('My QR code')} viewBox={`0 0 ${code.size} ${code.size}`}><path d={code.path} fill="#0a1740" /></svg>
      <p className="amount-big"><strong style={{ fontSize: '1.125rem' }}>{me!.name}</strong><span>{a.number}{wants ? `, ${a.currency} ${amountText(wants)}` : ''}</span></p>
      <p className="soft">{t('Show this to somebody who wants to pay you. The code has your account number and nothing else about you.')}</p>
      <SelectField label={t('The money goes to')} value={a.id} options={can.map((x) => ({ value: x.id, name: `${x.product} ${x.number}` }))} onChange={(e) => setPick(e.target.value)} />
      <MoneyField required={false} label={t('Amount, {currency}', { currency: a.currency })} value={text} onChange={setText} hint={t('You can leave it empty')} />
      <div className="row"><Button icon={Download} onClick={download}>{t('Download')}</Button><Button icon={Printer} onClick={() => print()}>{t('Print')}</Button></div>
    </Card>
  );
}
