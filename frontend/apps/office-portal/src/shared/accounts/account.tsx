'use client';

import Link from 'next/link';
import { useRouter } from 'next/navigation';
import { useEffect, useState, type ReactNode } from 'react';
import { Card, Chip, Details, Figures, Note, PageHead, Table, Tabs } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { amount, isNothing } from '@binas/staff-web/amounts';
import { chargeTimes, ends, every, homeOf, isOver, kinds, placeOfAccount, posted, roles, signings, sum, takeRules, terms, time, type Full, type Kind } from '@binas/staff-web/accounts/words';
import { placeOfClient } from '@binas/staff-web/clients/find';
import { core } from '@binas/staff-web/core';
import { correctedHere } from '@binas/staff-web/correcting';
import { useLoad } from '@binas/staff-web/data';
import { useRights } from '@binas/staff-web/me';
import { fullDay, Loaded, SentForApproval } from '@binas/staff-web/parts';
import { ExtraNumbers } from '../aliases/extra';
import { Actions } from '../clients/actions';
import { useAccountActions } from './actions';
import { Blocks, Charges, Notices, Orders, Standings } from './items';
import { State } from './list';
import { Movements } from './movements';

export type Known = { a: Full; done: () => void };

export function AccountPage({ id, kind }: { id: string; kind: Kind }) {
  const router = useRouter();
  const one = useLoad(id, (signal) => core.GET('/accounts/{id}', { params: { path: { id } }, signal }));
  // One address for each account, below the list where it stands.
  const elsewhere = one.data && one.data.account.kind !== kind ? placeOfAccount(one.data.account) : undefined;
  useEffect(() => { if (elsewhere) router.replace(elsewhere); }, [elsewhere, router]);
  // A new version or a movement begins the forms again.
  return <Loaded from={one}>{(a) => (elsewhere ? null : <One key={`${a.version} ${a.account.balance}`} a={a} done={one.again} />)}</Loaded>;
}

/** The tab of a request that was sent back. */
function tabOf(action: string, address: string) {
  if (action === 'accounts.movement.undo') return 'Movements';
  if (action === 'accounts.charge.change' && address.endsWith('/end')) return 'Charges';
  if (/^accounts\.(block|order)\.change$/.test(action) && address.endsWith('/end')) return 'Blocks';
  if (action === 'accounts.notice.change' && address.endsWith('/end')) return 'Notices';
  if (action === 'accounts.payment_order.change' && /\/(end|signatures)$/.test(address)) return 'Signatures';
  if (action === 'accounts.instruction.change' && address.endsWith('/end')) return 'Standing instructions';
  if (action === 'aliases.extra.save') return 'Extra numbers';
  return 'Actions';
}

function One({ a, done }: Known) {
  const { account: h, term } = a;
  const known = { a, done };
  const actions = useAccountActions(known);
  const { sees } = useRights();
  const deposit = h.kind !== 'savings';
  const tabs: { name: string; content: ReactNode }[] = [
    { name: 'Overview', content: <Overview {...known} /> },
    { name: 'Movements', content: <Movements id={h.id} done={done} /> },
    ...(term?.parts.length ? [{ name: 'Deposits', content: <Parts of={term} /> }] : []),
    { name: 'Charges', content: <Charges {...known} /> },
    { name: 'Blocks', content: <Blocks {...known} /> },
    ...(a.notices.length ? [{ name: 'Notices', content: <Notices {...known} /> }] : []),
    ...(a.payment_orders.length ? [{ name: 'Signatures', content: <Orders {...known} /> }] : []),
    ...(!deposit || a.standing.length ? [{ name: 'Standing instructions', content: <Standings {...known} /> }] : []),
    ...(!deposit && sees('aliases.extra.view') && h.client.kind === 'company' ? [{ name: 'Extra numbers', content: <ExtraNumbers id={h.id} open={h.status === 'active'} /> }] : []),
    ...(actions.length ? [{ name: 'Actions', content: <Actions items={actions} /> }] : []),
  ];
  const [at, setAt] = useState(() => { const back = correctedHere(); return back ? Math.max(0, tabs.findIndex((t) => t.name === tabOf(back.action, back.address))) : 0; });
  return (
    <>
      <PageHead title={h.product.name} crumb={<><Link href={homeOf(h.kind)}>{kinds[h.kind][1]}</Link> / <Link href={placeOfClient(h.client)}>{h.client.name}</Link> / <span className="num">{h.number}</span></>}>
        <State of={h} />
      </PageHead>
      <Figures items={[
        { name: 'Balance', value: amount(h.balance), note: h.currency },
        ...(term ? [
          { name: 'Interest', value: `${term.rate}%`, note: term.less ? `${term.less}% less, because deposits were missed` : 'A year' },
          { name: 'Ends on', value: term.until_on ? fullDay(term.until_on) : 'Not begun', note: ends[term.on_end] },
          { name: 'Earned and not paid in', value: amount(a.interest), note: until(a) },
        ] : [
          { name: 'Can be taken out', value: amount(h.available), note: h.held_for ? `All is held until the loan ${h.held_for} ends` : isNothing(a.held) ? undefined : `${amount(a.held)} is held` },
          { name: 'Interest', value: `${a.rules.rate}%`, note: 'A year' },
          { name: 'Earned and not paid in', value: amount(a.interest), note: until(a) },
        ]),
      ]} />
      <Alerts a={a} />
      <Tabs label="Account" open={Math.min(at, tabs.length - 1)} onOpen={setAt} items={tabs} />
    </>
  );
}
const until = (a: Full) => (a.interest_until ? `Until ${fullDay(a.interest_until)}` : undefined);

/** What somebody must know before doing anything with this account. */
function Alerts({ a }: { a: Full }) {
  const { account: h, term } = a;
  return (
    <>
      {a.waits.map((w) => <Note key={w.request_id} tone="wait"><SentForApproval of={w} /></Note>)}
      {h.status === 'pending' && <Note tone="wait">This account waits for the first deposit{term ? ` of ${sum(h.currency, term.amount)}` : ''}.</Note>}
      {h.status === 'dormant' && <Note tone="wait">The client did not use it since {fullDay(h.used_on)}. The client comes with an ID, then it is woken up under Actions.</Note>}
      {h.status === 'unclaimed' && <Note tone="bad">Nobody used it since {fullDay(h.used_on)}, so {sum(h.currency, a.unclaimed)} was moved to unclaimed money. It is given back under Actions when the client comes.</Note>}
      {h.status === 'active' && a.inactive && <Note tone="wait">Not used since {fullDay(h.used_on)}. It becomes dormant with the next day end.</Note>}
      {a.child_grown && <Note tone="wait">The child is old enough now. The account waits for the papers of the new owner: register the child as a client, then choose it under Actions, Owners and signing.</Note>}
      {isOver(h.status) && <Note>{h.status === 'closed' ? 'Closed' : 'Withdrawn'}{a.closed_on && ` on ${fullDay(a.closed_on)}`}. {a.reason}</Note>}
      {term && (term.status === 'ended' || term.status === 'waits') && <Note tone="wait">{terms[term.status][0]}.{term.pay_on && ` It is paid on ${fullDay(term.pay_on)}.`} {term.note}</Note>}
      {term?.status === 'open' && term.note && <Note tone="wait">{term.note}</Note>}
      {a.stops.filter((s) => !s.ended_on && s.source === 'system').map((s) => <Note key={s.id} tone="bad">The day end could not work on this account, so nothing is paid until somebody looks at it: {s.reason}</Note>)}
    </>
  );
}

function Overview({ a }: Known) {
  const { account: h, rules, term, goal, child } = a;
  return (
    <>
      {term && <Card title={term.round > 1 ? `Term, round ${term.round}` : 'Term'} right={<Chip tone={terms[term.status][1]}>{terms[term.status][0]}</Chip>}><Details items={[
        [term.every ? 'Each deposit' : 'Deposit', sum(h.currency, term.amount)],
        ...(term.every ? [['Deposits', `${every(term.every, term.every_unit ?? 'months')}, ${term.count} in all`] as [string, string], ['Missed', term.late ? `${term.late}` : 'None'] as [string, string]] : []),
        ['Time', time(term.term, term.unit)], ['Runs', term.from_on && term.until_on ? `${fullDay(term.from_on)} to ${fullDay(term.until_on)}` : 'From the first deposit on'], ['Interest', `${term.rate}% a year, paid in ${(posted[rules.posted] ?? rules.posted).toLowerCase()}`],
        ['At the end', ends[term.on_end]], ['Money at the end goes to', <Other key="to" of={term.to} none="Waits here for the client" />], ['Interest goes to', <Other key="interest" of={term.interest_to} none="Stays in the deposit" />],
      ]} /></Card>}
      <Card title="Account"><Details items={[
        ['Owner', <Link key="owner" href={placeOfClient(h.client)}>{h.client.name}</Link>], ['Office', h.office.name], ['Looked after by', h.staff?.name ?? 'Nobody'], ['Opened on', fullDay(h.opened_on)],
        ...(a.active_on ? [['Active since', fullDay(a.active_on)] as [string, string]] : []), ['Last used by the client', fullDay(h.used_on)],
        ...(a.old_numbers.length ? [['Numbers before', a.old_numbers.join(', ')] as [string, string]] : []),
        ...(rules.type ? [['Kind of account', rules.type] as [string, string]] : []),
        ...(term ? [] : [
          ['Interest', `${rules.rate}% a year, paid in ${(posted[rules.posted] ?? rules.posted).toLowerCase()}`], ['Always stays in the account', sum(h.currency, rules.balance_least)], ['Money can be taken out', takeRules[rules.withdraw]],
          ...(rules.free_from ? [['Free from', fullDay(rules.free_from)]] : []), ...(isNothing(a.overdraft) ? [] : [['May go below zero, up to', sum(h.currency, a.overdraft)]]),
        ] as [string, string][]),
        ...(rules.balance_most ? [['Highest balance', sum(h.currency, rules.balance_most)] as [string, string]] : []),
      ]} /></Card>
      {child && <Card title="Child"><Details items={[['Name', child.name], ['Born on', fullDay(child.born_on)], ...(child.gender ? [['Gender', child.gender] as [string, string]] : [])]} /></Card>}
      {goal && <Card title="Goal"><Details items={[['Saves for', goal.name], ['Amount', sum(h.currency, goal.amount)], ...(goal.until ? [['Until', fullDay(goal.until)] as [string, string]] : [])]} /></Card>}
      {a.people.length > 0 && (
        <Table label="Owners and signing" rows={[{ client: h.client, role: 'owner' as const, from_on: h.opened_on }, ...a.people]} rowKey={(p) => p.client.id} columns={[
          { name: 'Name', cell: (p) => <Link href={placeOfClient(p.client)}>{p.client.name}</Link> }, { name: 'Number', cell: (p) => <span className="num">{p.client.number}</span> }, { name: 'Role', cell: (p) => roles[p.role] }, { name: 'Since', cell: (p) => fullDay(p.from_on) },
        ]} />
      )}
      {a.people.length > 0 && <Note>{signings[a.signing]} must sign.{a.all_above && ` Above ${sum(h.currency, a.all_above)} all sign.`}</Note>}
      {rules.charges.length > 0 && <Card title="Charges of the product"><Details items={rules.charges.map((c) => [c.name, chargeTimes[c.when] ?? c.when])} /></Card>}
    </>
  );
}

const Other = ({ of, none }: { of?: Schemas['AccountOther']; none: string }) => (of ? <><Link href={`${homeOf('savings')}/${of.id}`}>{of.number}</Link>, {of.name}</> : <>{none}</>);

const Parts = ({ of }: { of: Schemas['AccountTerm'] }) => (
  <Table label="Deposits" rows={of.parts} rowKey={(p) => String(p.number)} columns={[
    { name: 'Number', cell: (p) => p.number }, { name: 'Due on', cell: (p) => fullDay(p.due_on) }, { name: 'Amount', right: true, cell: (p) => amount(p.amount) }, { name: 'Paid', right: true, cell: (p) => amount(p.paid) },
    { name: 'Paid on', cell: (p) => p.paid_on && fullDay(p.paid_on) },
    { name: 'Status', cell: (p) => (p.late ? <Chip tone="bad">{isNothing(p.paid) ? 'Missed' : 'Paid late'}</Chip> : p.paid_on ? <Chip tone="good">Paid</Chip> : <Chip tone="info">To come</Chip>) },
  ]} />
);
