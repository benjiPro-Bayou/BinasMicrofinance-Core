'use client';

import Link from 'next/link';
import { useEffect, useState } from 'react';
import { ArrowDown, ArrowUp } from 'lucide-react';
import { addAmounts, amountText, COLORS, dayText, isZero, kindName, lineTitle, lookOf, signedText, until, type Account as One, type AccountPage, type Card as Held, type Line, type LoanPage, type LookName } from '@binas/client-parts';
import { t } from '@binas/languages';
import { Button, ButtonLink, Card, CheckField, Chip, Figures, Note, Pills, SelectField, Table, Tabs, TextField, type Column } from '@binas/ui-web';
import { hrefOf, saveCards, useAccounts, type Own } from '../shared/accounts';
import { Box, DOTS, empty, Failed, Go, loaded, Page, Pairs, Report, useMine, useMoney, useWork, type Pair } from '../shared/kit';
import { mine } from '../shared/state';

const paints: Record<LookName, string> = { Sapphire: '#0b62d6', Midnight: '#0a1740', Pearl: '#c9d6ee', Gold: '#b98a2f', Emerald: '#0b7a58', Wine: '#8c1d3f' };
export const Name = ({ of: a, all }: { of: Own; all: Own[] }) => <span className="row"><span className="color-dot" style={{ background: paints[lookOf(a, all)] }} /><Link href={hrefOf(a)}>{a.product}</Link></span>;
const stateOf = (a: One) => (a.state === 'pending' ? <Chip tone="wait">{t('Not open yet')}</Chip> : a.state === 'dormant' ? <Chip tone="wait">{t('Not used for long')}</Chip> : a.state === 'unclaimed' ? <Chip tone="wait">{t('Unclaimed')}</Chip> : a.late ? <Chip tone="bad">{t('Late')}</Chip> : <Chip tone="good">{t('Active')}</Chip>);

export function Accounts() {
  const { accounts, own } = useAccounts();
  const { money } = useMoney();
  const number: Column<Own> = { name: t('Number'), cell: (a) => a.number };
  const name: Column<Own> = { name: t('Account'), cell: (a) => <Name of={a} all={own} /> };
  const state: Column<Own> = { name: t('State'), cell: stateOf };
  const part = (title: string, rows: Own[], columns: Column<Own>[]) => (rows.length ? <section className="stack"><h2>{title}</h2><Table label={title} rows={rows} rowKey={(a) => a.id} empty={t('Nothing here yet.')} columns={columns} /></section> : null);
  return (
    <Page title={t('My accounts')} right={<><ButtonLink look="main" href="/send">{t('Send money')}</ButtonLink><ButtonLink href="/statements">{t('Statement')}</ButtonLink></>}>
      {loaded(accounts, () => (own.length ? (
        <>
          {part(t('Savings and deposits'), own.filter((a) => a.kind !== 'loan' && a.kind !== 'share'), [name, number, { name: t('Type'), cell: (a) => (a.wallet ? t('Mobile wallet') : kindName(a.kind)) }, { name: t('Balance'), right: true, cell: (a) => money(a.currency, a.balance) }, { name: t('Can use'), right: true, cell: (a) => money(a.currency, a.free) }, { name: t('Ends'), cell: (a) => (a.ends_on ? dayText(a.ends_on) : '') }, state])}
          {part(t('Loans'), own.filter((a) => a.kind === 'loan'), [name, number, { name: t('Borrowed'), right: true, cell: (a) => money(a.currency, a.amount) }, { name: t('Still owed'), right: true, cell: (a) => money(a.currency, a.balance) }, { name: t('Next payment'), cell: (a) => (a.next_on ? `${dayText(a.next_on)}, ${amountText(a.next_amount ?? '0')}` : '') }, state])}
          {part(t('Shares'), own.filter((a) => a.kind === 'share'), [name, number, { name: t('Number of shares'), right: true, cell: (a) => a.shares ?? '' }, { name: t('What they are worth'), right: true, cell: (a) => money(a.currency, a.balance) }, state])}
        </>
      ) : empty(t('You have no account that can be used here. Please ask your branch.'))))}
    </Page>
  );
}

/** Movements with what came in, what went out and, where it is known, the balance after each. */
export function Lines({ rows, loan, below, of }: { rows: Line[]; loan?: boolean; /** With the balance after each. */ below?: boolean; of?: (l: Line) => string }) {
  const { hide } = useMoney();
  const [open, setOpen] = useState<Line>();
  const show = (x: string) => (hide ? DOTS : x);
  const out = (l: Line) => l.amount.startsWith('-');
  return (
    <>
      <Table label={t('Payments')} rows={rows} rowKey={(l) => l.id + l.kind + l.amount} empty={t('Nothing here yet.')} columns={[
        { name: t('What'), cell: (l) => <><button type="button" className="text-button" onClick={() => setOpen(l)}>{lineTitle(l)}</button>{l.undone && <> <Chip tone="off">{t('Taken back later')}</Chip></>}</> },
        { name: t('Day'), cell: (l) => dayText(l.date) },
        ...(of ? [{ name: t('Account'), cell: of }] : []),
        { name: t('About'), cell: (l) => l.text ?? '' },
        ...(loan ? [{ name: t('Amount'), right: true, cell: (l: Line) => show(signedText(l.amount)) }] : [
          { name: t('Money in'), right: true, cell: (l: Line) => (out(l) ? '' : <span className="good-text">{show(signedText(l.amount))}</span>) },
          { name: t('Money out'), right: true, cell: (l: Line) => (out(l) ? show(amountText(l.amount)) : '') },
        ]),
        ...(below ? [{ name: t('Balance'), right: true, cell: (l: Line) => (l.balance === undefined ? '' : show(amountText(l.balance))) }] : []),
      ]} />
      {open && (
        <Box title={lineTitle(open)} onClose={() => setOpen(undefined)}>
          <Pairs rows={[[t('Amount'), show(amountText(open.whole ?? open.amount))], [t('Day'), dayText(open.date)], [t('About'), open.text], open.whole !== undefined && [t('Of it from the loan itself'), show(amountText(open.amount))], [t('Reference'), open.id.slice(-12).toUpperCase()]]} />
          {open.undone && <Note>{t('This was taken back later.')}</Note>}
          <Report about={`${lineTitle(open)}, ${amountText(open.whole ?? open.amount)}, ${dayText(open.date)}, ${open.id.slice(-12).toUpperCase()}: `} />
        </Box>
      )}
    </>
  );
}

/** A savings account, a deposit or shares. */
export function Account({ id }: { id: string }) {
  const page = useMine<AccountPage>(`/accounts/${id}`);
  const { own } = useAccounts();
  const { money, show } = useMoney();
  const a = own.find((x) => x.id === id) ?? page.data?.account;
  const back: [string, string] = ['/accounts', t('My accounts')];
  return (
    <Page title={a?.product ?? t('Account')} back={back} right={a && a.kind !== 'share' && <>{a.kind === 'savings' && <ButtonLink look="main" href={`/send?from=${id}`}>{t('Send money')}</ButtonLink>}<ButtonLink href={`/statements?account=${id}`}>{t('Statement')}</ButtonLink></>}>
      {a?.state === 'dormant' && <Note tone="wait">{t('This account was not used for a long time. Go to your branch to use it again.')}</Note>}
      {a?.state === 'unclaimed' && <Note tone="wait">{t('The money of this account was set aside because nobody used it. It is still yours. Go to your branch with your ID.')}</Note>}
      {a?.state === 'pending' && <Note>{t('This account is not open yet. Your branch tells you when it is.')}</Note>}
      {loaded(page, (p) => {
        const share = p.account.kind === 'share';
        const c = p.account.currency;
        const details: (Pair | false | undefined)[] = [
          [t('Number'), p.account.number], [t('Type'), p.account.wallet ? t('Mobile wallet') : kindName(p.account.kind)], [t('Opened'), dayText(p.account.opened_on)], !!p.account.ends_on && [t('Ends'), until(p.account.ends_on)],
          !isZero(p.held) && [t('On hold'), show(p.held)], !!p.least && !isZero(p.least) && [t('Must stay on it'), amountText(p.least)], !!p.interest && !isZero(p.interest) && [t('Interest not paid yet'), show(p.interest)],
        ];
        return (
          <>
            <Figures items={share ? [{ name: t('What they are worth'), value: money(c, p.account.balance) }, { name: t('Number of shares'), value: String(p.account.shares ?? 0) }, { name: t('Price of one'), value: p.price ? amountText(p.price) : '' }]
              : [{ name: t('Balance'), value: money(c, p.account.balance) }, { name: t('Can use'), value: money(c, p.account.free) }, { name: t('Interest'), value: p.rate ? t('{rate}% a year', { rate: p.rate }) : t('None') }]} />
            <Tabs label={t('Parts of the account')} items={[
              { name: t('Payments'), content: <><Lines rows={p.lines} below={!share} />{!share && <p><Link href={`/statements?account=${id}`}>{t('See older payments')}</Link></p>}</> },
              { name: t('Details'), content: <div className="card"><Pairs rows={details} /></div> },
              ...(p.parts.length ? [{ name: t('What to save'), content: <Table label={t('What to save')} rows={p.parts} rowKey={(x) => String(x.number)} empty="" columns={[{ name: t('Day'), cell: (x) => dayText(x.due_on) }, { name: t('Amount'), right: true, cell: (x) => amountText(x.amount) }, { name: t('State'), cell: (x) => (isZero(addAmounts([x.amount, `-${x.paid}`])) ? <Chip tone="good">{t('Paid')}</Chip> : x.late ? <Chip tone="bad">{t('Late')}</Chip> : <Chip>{t('To pay')}</Chip>) }]} /> }] : []),
              { name: t('Charges'), content: <Table label={t('Charges')} rows={p.fees} rowKey={(f) => f.name + f.due_on} empty={t('There are no open charges.')} columns={[{ name: t('Charge'), cell: (f) => f.name }, { name: t('Due on'), cell: (f) => (f.due_on ? dayText(f.due_on) : '') }, { name: t('Amount'), right: true, cell: (f) => `${c} ${amountText(f.amount)}` }]} /> },
            ]} />
          </>
        );
      })}
    </Page>
  );
}

/** The newest movements of all savings and deposits. An account that does not come is only missing here. */
export function useLatest(all: Own[], most: number) {
  const [rows, setRows] = useState<{ line: Line; of: One }[]>();
  const ids = all.filter((a) => a.kind !== 'loan' && a.kind !== 'share').map((a) => a.id).join(' ');
  useEffect(() => {
    let on = true;
    void Promise.all(ids.split(' ').filter(Boolean).map((id) => mine<AccountPage>('GET', `/accounts/${id}`).then((p) => p.lines.map((line) => ({ line, of: p.account })), () => []))).then((lists) => {
      if (on) setRows(lists.flat().sort((a, b) => (a.line.date < b.line.date ? 1 : a.line.date > b.line.date ? -1 : 0)).slice(0, most));
    });
    return () => { on = false; };
  }, [ids, most]);
  return rows;
}
export function Activity() {
  const { accounts, own } = useAccounts();
  const rows = useLatest(own, 200);
  const [way, setWay] = useState<'all' | 'in' | 'out'>('all');
  const some = rows?.filter(({ line }) => way === 'all' || (way === 'out') === line.amount.startsWith('-'));
  const names = new Map(rows?.map(({ line, of }) => [line, own.find((a) => a.id === of.id)?.product ?? of.product]));
  return (
    <Page title={t('Activity')}>
      <p>{t('This page shows the newest payments of all accounts. A statement shows all of them.')}</p>
      <Pills label={t('Direction')} value={way} onChange={setWay} options={[{ value: 'all', name: t('All') }, { value: 'in', name: t('Money in') }, { value: 'out', name: t('Money out') }]} />
      {loaded(accounts, () => (some ? <Lines rows={some.map((x) => x.line)} of={(l) => names.get(l) ?? ''} /> : empty(t('One moment'))))}
    </Page>
  );
}

/** Everything that is not paid yet, of every account. What was paid stands in the movements. */
export function Charges() {
  const { accounts, own } = useAccounts();
  const [rows, setRows] = useState<{ of: Own; name: string; due?: string; amount: string }[]>();
  const [missing, setMissing] = useState(false);
  const ids = own.map((a) => a.id).join(' ');
  useEffect(() => {
    if (!accounts.data) return;
    let on = true;
    void Promise.all(own.map((a) => mine<AccountPage | LoanPage>('GET', hrefOf(a)).then((p) => p.fees.map((f) => ({ of: a, name: f.name, due: f.due_on, amount: f.amount })), () => undefined))).then((lists) => {
      if (on) { setRows(lists.flatMap((x) => x ?? [])); setMissing(lists.some((x) => !x)); }
    });
    return () => { on = false; };
  }, [ids, !!accounts.data]); // eslint-disable-line react-hooks/exhaustive-deps
  return (
    <Page title={t('Charges')}>
      <p>{t('What is taken from your accounts, or was taken when a loan began. Charges that were paid later stand in the statement of the account.')}</p>
      {missing && <Note tone="wait">{t('Not all accounts could be read. Try again later.')}</Note>}
      {loaded(accounts, () => <Table label={t('Charges')} rows={rows} rowKey={(r) => r.of.id + r.name + r.due} empty={t('There are no open charges.')} columns={[{ name: t('Charge'), cell: (r) => r.name }, { name: t('Account'), cell: (r) => <Link href={hrefOf(r.of)}>{`${r.of.product} ${r.of.number}`}</Link> }, { name: t('Due on'), cell: (r) => (r.due ? dayText(r.due) : r.of.kind === 'loan' ? t('At the start of the loan') : '') }, { name: t('Amount'), right: true, cell: (r) => `${r.of.currency} ${amountText(r.amount)}` }]} />)}
    </Page>
  );
}

/** Names, colors and order of the accounts, and the one that pays. The same as the cards in the app. */
export function Cards() {
  const { cards, own } = useAccounts();
  const w = useWork();
  const [open, setOpen] = useState<Own>();
  const items = cards.data?.items ?? [];
  const pays = cards.data?.default_id;
  const save = (list: Held[], first = pays) => w.run(async () => { try { await saveCards(list, first || undefined); } finally { await cards.again(); } });
  const move = (n: number, by: number) => { const list = [...items]; [list[n], list[n + by]] = [list[n + by]!, list[n]!]; void save(list); };
  return (
    <Page title={t('How accounts show')}>
      <p>{t('Names, colors and order are only for you. The app shows the same.')}</p>
      {cards.data?.lost && <Note tone="wait">{t('The account that paid by itself cannot be used any more. Choose another one.')}</Note>}
      <Failed text={w.error} />
      {loaded(cards, () => (
        <>
          <Table label={t('How accounts show')} rows={items} rowKey={(c) => c.account.id} empty={t('You have no account that can be used here. Please ask your branch.')} columns={[
            { name: t('Name'), cell: (c) => { const a = own.find((x) => x.id === c.account.id); return a ? <Name of={a} all={own} /> : c.account.product; } }, { name: t('Number'), cell: (c) => c.account.number },
            { name: t('Pays'), cell: (c) => (pays === c.account.id ? <Chip tone="good">{t('The usual one')}</Chip> : c.pays ? t('Yes') : t('No')) },
            { name: t('Order'), cell: (c) => { const n = items.indexOf(c); const name = `${c.name ?? c.account.product} ${c.account.number}`; return <span className="row"><button type="button" className="icon-button" disabled={!n || w.busy} aria-label={t('Move {name} up', { name })} onClick={() => move(n, -1)}><ArrowUp size={18} aria-hidden /></button><button type="button" className="icon-button" disabled={n === items.length - 1 || w.busy} aria-label={t('Move {name} down', { name })} onClick={() => move(n, 1)}><ArrowDown size={18} aria-hidden /></button></span>; } },
            { name: t('Change'), cell: (c) => <Button onClick={() => setOpen(own.find((x) => x.id === c.account.id))}>{t('Change')}</Button> },
          ]} />
          <div className="card narrow"><SelectField label={t('Which account pays?')} value={pays ?? ''} disabled={w.busy} options={[{ value: '', name: t('Ask me each time') }, ...items.filter((c) => c.may_pay && c.pays).map((c) => ({ value: c.account.id, name: `${c.name ?? c.account.product} ${c.account.number}` }))]} onChange={(e) => { const first = e.target.value; void w.run(async () => { await saveCards(items, first || undefined); await cards.again(); }); }} /></div>
        </>
      ))}
      {open?.card && <Change of={open.card} onClose={() => setOpen(undefined)} save={async (c) => { await saveCards(items.map((x) => (x.account.id === c.account.id ? c : x)), pays === c.account.id && !c.pays ? undefined : pays); await cards.again(); setOpen(undefined); }} />}
    </Page>
  );
}
function Change({ of: c, save, onClose }: { of: Held; save: (c: Held) => Promise<void>; onClose: () => void }) {
  const w = useWork();
  const [f, setF] = useState(c);
  return (
    <Box title={`${c.account.product} ${c.account.number}`} onClose={onClose}>
      <TextField label={t('Name')} value={f.name ?? ''} maxLength={40} placeholder={c.account.product} hint={t('For example: house money. Nobody else sees it.')} onChange={(e) => setF({ ...f, name: e.target.value })} />
      <SelectField label={t('Color')} value={f.color ?? ''} options={[{ value: '', name: t('As it is') }, ...COLORS.map((x) => ({ value: x.id, name: x.name() }))]} onChange={(e) => setF({ ...f, color: (e.target.value || undefined) as Held['color'] })} />
      <CheckField label={t('Show it on the first page')} checked={!f.hidden} onChange={(e) => setF({ ...f, hidden: !e.target.checked })} />
      {c.account.kind === 'savings' && <CheckField label={t('I want to pay with it')} checked={f.pays} onChange={(e) => setF({ ...f, pays: e.target.checked })} />}
      <Failed text={w.error} />
      <Go label={t('Save')} busy={w.busy} onClick={() => w.run(() => save({ ...f, name: f.name?.trim() || undefined }))} />
    </Box>
  );
}
