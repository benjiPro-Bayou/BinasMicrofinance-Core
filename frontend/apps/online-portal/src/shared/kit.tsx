'use client';

import Link from 'next/link';
import { useRouter } from 'next/navigation';
import { useCallback, useEffect, useId, useRef, useState, type ReactNode } from 'react';
import { ChevronRight, type LucideIcon } from 'lucide-react';
import { amountText, codeOf, why as whyOnPhone, type Tone as Worth, type WebCode } from '@binas/client-parts';
import { typedMoney } from '@binas/format';
import { t } from '@binas/languages';
import { Button, Chip, Note, PageHead, TextField, type Tone } from '@binas/ui-web';
import { keep, mine, useBank } from './state';

/** What a no of the server means here. What is the same as in the app stands with the texts of the app. */
export function why(e: unknown): string {
  switch (codeOf(e)) {
    case 'pin_wrong': case 'code_wrong': return t('This code is wrong or too old. Take a new one.');
    case 'code_locked': case 'pin_locked': return t('There were too many wrong codes. Wait 30 minutes.');
    case 'app_code_wrong': return t('This is not the code that the new app shows now. Look at the clock of your phone and try again.');
    case 'app_not_linked': return t('No authenticator app is set up.');
    case 'forgot_wrong': return t('The username or the code is wrong.');
    case 'signed_out': case 'not_signed_in': return t('You were signed out. Sign in again.');
    case 'phone_blocked': return t('Online banking is blocked for you. Please go to a branch with your ID.');
    case 'phone_no_access': case 'phone_unknown': return t('You have no online banking yet. Create an access with the account number from your passbook.');
    case 'phone_waits': return t('Online banking is not open yet. We still check that it is you.');
    case 'account_joint': return t('This account has more than one owner, so it cannot be used in online banking.');
    case 'account_company': return t('An account of a company or a group cannot be used in online banking.');
    case 'repeat_here': return t('Only a payment to an account here can repeat itself.');
    case 'day_passed': return t('This day has passed. Choose a later one.');
    case 'survey_done': return t('You answered this already, or it is over.');
    case 'new_receiver': return t('You pay this receiver for the first time, so less can be sent in the first days. Choose a smaller amount.');
    case 'changed_meanwhile': return t('This page changed. Go back and open it again.');
    case 'loan_payment': return t('This loan cannot be paid here now. Please talk to your branch.');
    case 'phone_loan_no_new_phone': return t('You are new in online banking. You can take a loan here in a few days.');
    default: return whyOnPhone(e);
  }
}

export type Read<T> = { data?: T; error: string; again: () => Promise<void> };
/** Reads something of the client. What was read before shows at once and is read again. */
export function useMine<T>(path: string | null): Read<T> {
  const [, draw] = useState(0);
  const [error, setError] = useState('');
  const turn = useRef(0);
  const again = useCallback(async () => {
    if (!path) return;
    const own = ++turn.current;
    let no = '';
    try { keep.set(path, await mine<T>('GET', path)); } catch (e) { no = why(e); }
    if (own !== turn.current) return;
    setError(no);
    draw((n) => n + 1);
  }, [path]);
  useEffect(() => { setError(''); void again(); return () => { turn.current++; }; }, [again]);
  return { data: path ? keep.get(path) as T | undefined : undefined, error, again };
}
/** What was read, or why it is not there. */
export function loaded<T>(from: Read<T>, show: (data: T) => ReactNode): ReactNode {
  return (
    <>
      {from.error && <Note key="error" tone="bad">{from.error} <button type="button" className="text-button" onClick={() => void from.again()}>{t('Try again')}</button></Note>}
      {from.data ? show(from.data) : from.error ? null : <p key="wait" className="soft" role="status">{t('One moment')}</p>}
    </>
  );
}

/** Runs one thing at a time and keeps what went wrong. */
export function useWork() {
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const now = useRef(false);
  const run = async (what: () => Promise<unknown>) => {
    if (now.current) return;
    now.current = true;
    setBusy(true);
    setError('');
    try { await what(); } catch (e) { setError(why(e)); } finally { now.current = false; setBusy(false); }
  };
  return { busy, error, setError, run };
}
export type Work = ReturnType<typeof useWork>;

export const Failed = ({ text }: { text?: string }) => (text ? <Note tone="bad">{text}</Note> : null);
/** A button that says what goes on. */
export const Go = ({ label, busy, off, look = 'main', onClick }: { label: string; busy?: boolean; off?: boolean; look?: 'main' | 'plain' | 'danger'; onClick: () => void }) => <Button look={look} disabled={busy || off} onClick={onClick}>{busy ? t('One moment') : label}</Button>;
/** A form that Enter sends too. */
export const Form = ({ label, onSend, children }: { label: string; onSend: () => void; children: ReactNode }) => <form className="stack" aria-label={label} noValidate onSubmit={(e) => { e.preventDefault(); onSend(); }}>{children}</form>;
export const Send = ({ label, busy, off }: { label: string; busy?: boolean; off?: boolean }) => <Button look="main" type="submit" disabled={busy || off}>{busy ? t('One moment') : label}</Button>;

/** A page with its name, where it stands, and what can be done on it. */
export function Page({ title, back, right, children }: { title: string; back?: [href: string, name: string]; right?: ReactNode; children: ReactNode }) {
  const { start } = useBank();
  useEffect(() => { document.title = start ? `${title}, ${start.name}` : title; }, [title, start]);
  return (
    <>
      <PageHead title={title} crumb={back && <><Link href={back[0]}>{back[1]}</Link> / {title}</>}>{right}</PageHead>
      {children}
    </>
  );
}

const tones: Record<Worth, Tone> = { good: 'good', bad: 'bad', wait: 'wait', info: 'info' };
export const State = ({ of: [tone, text] }: { of: [Worth, string] }) => <Chip tone={tones[tone]}>{text}</Chip>;

export const DOTS = '••••••';
/** Amounts as the client wants to see them now. */
export function useMoney() {
  const { hide } = useBank();
  return {
    hide,
    /** Only the amount. */ show: (amount = '0') => (hide ? DOTS : amountText(amount)),
    /** With its currency. */ money: (currency: string, amount = '0') => (hide ? DOTS : `${currency} ${amountText(amount)}`),
  };
}

export type Item = { key: string; icon?: LucideIcon; title: string; sub?: ReactNode; value?: string; chip?: [Worth, string]; href?: string; onClick?: () => void; right?: ReactNode };
/** Things one below the other. Each can lead somewhere. */
export function List({ items, label }: { items: Item[]; label?: string }) {
  return (
    <ul className="line-list" aria-label={label}>
      {items.map(({ key, icon: Icon, title, sub, value, chip, href, onClick, right }) => {
        const inside = <>{Icon && <Icon size={21} aria-hidden />}<span className="what"><strong>{title}</strong>{sub && <small>{sub}</small>}</span>{chip && <State of={chip} />}{value && <span className="num">{value}</span>}{right ?? ((href || onClick) && <ChevronRight size={18} aria-hidden />)}</>;
        return <li key={key}>{href ? <Link href={href}>{inside}</Link> : onClick ? <button type="button" onClick={onClick}>{inside}</button> : <div>{inside}</div>}</li>;
      })}
    </ul>
  );
}
export type Pair = [name: string, value: ReactNode];
/** Names and values. What has no value is left out. */
export const Pairs = ({ rows }: { rows: (Pair | false | '' | undefined)[] }) => <dl className="pairs">{rows.filter((r): r is Pair => !!r && r[1] !== undefined && r[1] !== '').map(([name, value]) => <div key={name}><dt>{name}</dt><dd>{value}</dd></div>)}</dl>;
export const Big = ({ value, children }: { value: string; children?: ReactNode }) => <div className="amount-big"><strong>{value}</strong>{children && <span>{children}</span>}</div>;
export const Progress = ({ percent, over, label }: { percent: number; over?: boolean; label: string }) => <div className={`progress${over ? ' over' : ''}`} role="progressbar" aria-label={label} aria-valuenow={Math.min(100, percent)} aria-valuemin={0} aria-valuemax={100}><span style={{ width: `${Math.min(100, percent)}%` }} /></div>;

export const MoneyField = ({ label, value, onChange, hint, required = true }: { label: string; value: string; onChange: (typed: string) => void; hint?: ReactNode; required?: boolean }) => <TextField label={label} required={required} inputMode="decimal" autoComplete="off" value={value} maxLength={20} hint={hint} onChange={(e) => onChange(typedMoney(e.target.value))} />;

export const CodeField = ({ label = t('Code'), value, onChange, long, problem }: { label?: string; value: string; onChange: (code: string) => void; /** A recovery code has letters too. */ long?: boolean; problem?: string }) => (
  <div className="field">
    <TextField label={label} required value={value} problem={problem} autoComplete="one-time-code" inputMode={long ? 'text' : 'numeric'} maxLength={long ? 14 : 7} spellCheck={false} autoCapitalize="none" autoFocus onChange={(e) => onChange(long ? e.target.value : e.target.value.replace(/\D/g, '').slice(0, 6))} />
  </div>
);

/** Who pays somebody else or changes something for the safety gives a new code each time. */
export function WithCode({ action, children, onCode, onBack, danger }: { action: string; children?: ReactNode; onCode: (code: string) => Promise<unknown>; onBack?: () => void; danger?: boolean }) {
  const [asked, setAsked] = useState<WebCode>();
  const [code, setCode] = useState('');
  const asking = useWork();
  const w = useWork();
  const ask = () => asking.run(async () => { setAsked(undefined); setAsked(await mine<WebCode>('POST', '/me/code')); setCode(''); });
  const first = useRef(false);
  useEffect(() => { if (!first.current) { first.current = true; void ask(); } }, []); // eslint-disable-line react-hooks/exhaustive-deps
  return (
    <Form label={action} onSend={() => { if (code.length === 6) void w.run(async () => { try { await onCode(code); } catch (e) { setCode(''); throw e; } }); }}>
      {children}
      {asked && <p>{codeFrom(asked)}</p>}
      {asked && <CodeField value={code} onChange={(x) => { setCode(x); w.setError(''); }} />}
      {asked?.test_code && <TestCode code={asked.test_code} />}
      <Failed text={asking.error || w.error} />
      <div className="row">
        <Button look={danger ? 'danger' : 'main'} type="submit" disabled={w.busy || !asked || code.length < 6}>{w.busy ? t('One moment') : action}</Button>
        {asked?.by !== 'app' && <Button disabled={asking.busy} onClick={ask}>{t('Send again')}</Button>}
        {onBack && <Button onClick={onBack}>{t('Back')}</Button>}
      </div>
      <p className="soft">{t('Never give this code to anybody, also not to our staff.')}</p>
    </Form>
  );
}
export const codeFrom = (c: { by?: 'app' | 'sms'; end?: string }) => (c.by === 'app' ? t('Write the code that your authenticator app shows now.') : c.end ? t('We sent 6 digits by SMS to the number that ends with {end}.', { end: c.end.replace(/^.*\D/, '') }) : t('We sent 6 digits by SMS to the mobile number that your branch knows.'));
export const TestCode = ({ code }: { code: string }) => <Note>{t('This is a test copy. The code is {code}.', { code })}</Note>;

/** A box over the page. Escape and the button close it. */
export function Box({ title, children, onClose }: { title: string; children: ReactNode; onClose: () => void }) {
  const box = useRef<HTMLDialogElement>(null);
  const id = useId();
  useEffect(() => { box.current?.showModal(); }, []);
  return (
    <dialog ref={box} className="dialog" aria-labelledby={id} onClose={onClose}>
      <div className="stack">
        <div className="card-head"><h2 id={id}>{title}</h2><Button onClick={() => box.current?.close()}>{t('Close')}</Button></div>
        {children}
      </div>
    </dialog>
  );
}

/** What one page gives to the next. It never stands in an address, because addresses are written into lists. */
export const handed: { /** To keep somebody after the payment with this id. */ keep?: { id: string; of: Keep }; about?: string; /** The request that a new one takes the place of. */ instead?: string } = {};
/** How somebody is found again. */
export type Keep = { shown: string; alias?: string; bank_id?: string; number?: string };
export const Report = ({ about }: { about: string }) => { const router = useRouter(); return <Button onClick={() => { handed.about = about; router.push('/help'); }}>{t('Report a problem')}</Button>; };

/** Gives a file to the browser. */
export function save(f: { name: string; content: string }) {
  const at = URL.createObjectURL(new Blob([Uint8Array.from(atob(f.content), (c) => c.charCodeAt(0))], { type: 'application/pdf' }));
  const link = document.createElement('a');
  link.href = at;
  link.download = f.name;
  link.click();
  setTimeout(() => URL.revokeObjectURL(at), 60_000);
}
export const empty = (text: string) => <p className="soft">{text}</p>;
