'use client';

import { Chip, FindField, Table, Tools, type Choice, type Tone } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { amount, money } from '@binas/staff-web/amounts';
import { findOffices, usePages } from '@binas/staff-web/data';
import { fullTime, NewestFirst } from '@binas/staff-web/parts';
import type { Problem } from '@binas/staff-web/problems';
import type { Move } from './data';

const states: Record<Move['state'], [string, Tone]> = { on_the_way: ['On its way', 'wait'], done: ['Done', 'good'], refused: ['Refused', 'bad'] };
type Paged<T> = { data?: { items: T[]; next?: string }; problem?: Problem };

export function Moves({ label, from, pages, empty = 'No cash was moved yet.' }: { label: string; from: Paged<Move>; pages: ReturnType<typeof usePages>; empty?: string }) {
  return (
    <>
      <Table label={label} rows={from.data?.items} rowKey={(m) => m.id} problem={from.problem?.text} empty={empty} columns={[
        { name: 'Time', cell: (m) => fullTime(m.at) },
        { name: 'From', cell: (m) => m.from },
        { name: 'To', cell: (m) => m.to },
        { name: 'Amount', right: true, cell: (m) => money(m) },
        { name: 'Asked by', cell: (m) => <>{m.by}{m.slip && <small>, slip {m.slip}</small>}</> },
        { name: 'Status', cell: (m) => <><Chip tone={states[m.state][1]}>{states[m.state][0]}</Chip>{m.reason && <small> {m.reason}</small>}</> },
      ]} />
      <NewestFirst pages={pages} next={from.data?.next} />
    </>
  );
}

const kinds: Record<Schemas['CashLineKind'], string> = { start: 'Taken over from the books', vault: 'Vault', teller: 'Another teller', bank: 'Bank', payment: 'Client', difference: 'Difference of a count' };
export const Lines = ({ label, from, short }: { label: string; from: Paged<Schemas['CashLine']>; short?: boolean }) => (
  <Table label={label} rows={from.data?.items} rowKey={(l) => l.id} problem={from.problem?.text} empty="Nothing went in or out yet." columns={[
    { name: 'Time', cell: (l) => fullTime(l.at) },
    { name: 'With', cell: (l) => <>{kinds[l.kind]}{l.reference && `, ${l.reference}`}</> },
    { name: 'In', right: true, cell: (l) => l.amount.startsWith('-') ? '' : money(l) },
    { name: 'Out', right: true, cell: (l) => l.amount.startsWith('-') ? money({ ...l, amount: l.amount.slice(1) }) : '' },
    { name: 'Then there', right: true, cell: (l) => amount(l.after) },
    ...(short ? [] : [{ name: 'By', cell: (l: Schemas['CashLine']) => l.by }]),
  ]} />
);

/** Whoever looks after several offices chooses one of them. */
export const OfficeTools = ({ office, choose }: { office?: Choice; choose: (office?: Choice) => void }) => (
  <Tools><FindField label="Office" hideLabel value={office} onChange={choose} find={findOffices} placeholder="Another office" /></Tools>
);
