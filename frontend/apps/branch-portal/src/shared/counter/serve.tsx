'use client';

import Link from 'next/link';
import { useState, type ReactNode } from 'react';
import { Card, Details, Fields, FindField, Note, PageHead, type Choice } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { isNothing, minus, worth } from '@binas/staff-web/amounts';
import { Loaded } from '@binas/staff-web/parts';
import { useMyDrawer, type Money, type Notes } from '../cash/data';
import { WithDrawer } from '../cash/drawer';
import { Pieces } from '../cash/notes';
import { WhoIsThis } from './client';
import { findAtCounter, useSentBefore, useServed, type Served } from './data';

export type Serving<T> = { of: Served; sent?: T; to?: Choice; currencies: Money[]; turn: Schemas['CashTurn']; next: () => void };

/** The frame of the work at the counter: an open drawer, then the client, then the form. `next` begins again with an empty page. */
export function Serve<T extends { account_id?: string }>({ title, crumb, right, choose, children }: { title: string; /** What is chosen before the client. */ choose?: ReactNode; crumb?: [name: string, path: string]; right: string; children: (serving: Serving<T>) => ReactNode }) {
  const mine = useMyDrawer();
  const before = useSentBefore<T>(right);
  const [round, setRound] = useState(0);
  return (
    <>
      <PageHead title={title} crumb={crumb && <Link href={crumb[1]}>{crumb[0]}</Link>} />
      <WithDrawer from={mine}>{(turn, { currencies }) => (
        <>{choose}<Loaded from={before}>{({ sent, from, to }) => (
          <Find key={round} first={round ? undefined : from}>{(of) => children({ of, sent: round || of.account.id !== from?.id ? undefined : sent, to: round ? undefined : to, currencies, turn, next: () => setRound((n) => n + 1) })}</Find>
        )}</Loaded></>
      )}</WithDrawer>
    </>
  );
}

function Find({ first, children }: { first?: Choice; children: (of: Served) => ReactNode }) {
  const [chosen, setChosen] = useState(first);
  const served = useServed(chosen?.id);
  return (
    <>
      <Card title="Client">
        <Fields>
          <FindField label="Client or account" required wide value={chosen} onChange={setChosen} find={findAtCounter()} placeholder="Name, number or phone" hint="A client of another branch: the whole account number" />
        </Fields>
      </Card>
      {chosen && <Loaded from={served}>{(of) => <div key={of.account.id} className="stack"><WhoIsThis of={of} />{children(of)}</div>}</Loaded>}
    </>
  );
}

/** Counts the notes on the table and compares them with the amount. It only helps, nothing of it is sent. */
export function OnTheTable({ currency, sum, currencies, out }: { currency: string; sum: string; currencies: Money[]; out?: boolean }) {
  const [notes, setNotes] = useState<Notes>({});
  const money = currencies.find((c) => c.code === currency);
  if (!money?.notes.length) return null;
  const difference = minus(worth(notes, money.decimals), sum, money.decimals);
  const counted = Object.keys(notes).length > 0;
  const missing = difference.startsWith('-');
  return (
    <Card title={out ? 'Notes to pay' : 'Notes received'}>
      <Pieces money={money} notes={notes} onChange={setNotes} />
      {counted && !isNothing(sum) && (isNothing(difference) ? <Note tone="good">This is the amount.</Note> : missing ? <Note tone="wait">{currency} {difference.slice(1)} is missing.</Note>
        : out ? <Note tone="wait">{currency} {difference} is too much.</Note> : <Details items={[['Change to give', <span key="c" className="num">{currency} {difference}</span>]]} />)}
    </Card>
  );
}
