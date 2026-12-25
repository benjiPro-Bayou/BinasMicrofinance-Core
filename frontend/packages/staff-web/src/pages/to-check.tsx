'use client';

import Link from 'next/link';
import { useParams } from 'next/navigation';
import { useEffect, useState, type ReactNode } from 'react';
import { Button, ButtonLink, Chip, Confirm, Figures, FindField, Note, PageHead, Pager, SearchBox, Table, Tabs, Tools, type Choice, type Column } from '@binas/ui-web';
import { newRequestNumber, type Schemas } from '@binas/api-client';
import { amount } from '../amounts';
import { core, newNotice } from '../core';
import { findOffices, useCalm, useLoad, usePages } from '../data';
import { fullTime } from '../parts';
import { problemOf } from '../problems';
import { stateOf, votesOf, waitingFor } from '../requests';

type Request = Schemas['Approval'];

type Kind = Schemas['ApprovalKind'];

/** One kind of requests, such as those about loans: what waits, and what this person answered. */
export function KindToCheck({ kind, title, more = [], children }: { kind: Kind; title: string; more?: { name: string; content: ReactNode }[]; children?: ReactNode }) {
  return (
    <>
      <PageHead title={title}>{children}</PageHead>
      <Tabs label={title} items={[
        { name: 'To check', content: <List key="to_check" list="to_check" kind={kind} /> },
        ...more,
        { name: 'Done', content: <List key="done" list="done" kind={kind} /> },
      ]} />
    </>
  );
}

export function ToCheck() {
  const numbers = useLoad('numbers', (signal) => core.GET('/requests/numbers', { signal }));
  const n = numbers.data;
  const [open, setOpen] = useState(0);
  const again = numbers.again;
  useEffect(() => { addEventListener(newNotice, again); return () => removeEventListener(newNotice, again); }, [again]);
  return (
    <>
      <PageHead title="To check and my requests" />
      <Figures items={[
        { name: 'To check', value: n ? n.to_check >= 100 ? '100 or more' : String(n.to_check) : '…', note: 'Made by others' },
        { name: 'My requests', value: n ? String(n.waiting + n.sent_back) : '…', note: 'Waiting or sent back' },
        { name: 'Longest wait', value: n?.oldest ? waitingFor(n.oldest) : 'None', note: 'Of those to check' },
      ]} />
      <Tabs label="Requests" open={open} onOpen={setOpen} items={[
        { name: 'To check', content: <List key="to_check" list="to_check" /> },
        { name: 'My requests', content: <><List key="mine" list="mine" /><p className="soft">A request that you correct starts again and needs a new approval.</p></> },
        { name: 'Done', content: <List key="done" list="done" /> },
      ]} />
    </>
  );
}

/** For work that only makes requests, such as that of a teller. */
export const MyRequests = () => (
  <>
    <PageHead title="My requests" />
    <List list="mine" />
    <p className="soft">What you send waits here until a second person approves. A request that you correct starts again and needs a new approval.</p>
  </>
);

const what = (r: Request) => `${r.action_text}${r.name ? `, ${r.name}` : ''}`;

export function List({ list, kind }: { list: 'to_check' | 'mine' | 'done'; kind?: Kind }) {
  const { workspace } = useParams<{ workspace: string }>();
  const [text, setText] = useState('');
  const [below, setBelow] = useState<Choice>();
  const [chosen, setChosen] = useState<string[]>([]);
  const [ask, setAsk] = useState(false);
  const search = useCalm(text);
  const query = { list, kind, search, below: below?.id, limit: 25 };
  const key = JSON.stringify(query);
  const pages = usePages(key);
  const found = useLoad(`${key}${pages.cursor}`, (signal) => core.GET('/requests', { params: { query: { ...query, cursor: pages.cursor } }, signal }));
  const again = found.again;
  useEffect(() => { addEventListener(newNotice, again); return () => removeEventListener(newNotice, again); }, [again]);
  const check = list === 'to_check';
  const rows = found.data?.items;
  const marked = rows?.filter((r) => chosen.includes(r.id)) ?? [];
  const number: Column<Request> = { name: 'Number', cell: (r) => <Link href={`/${workspace}/to-check/${r.id}`}>{r.number}</Link> };
  const columns: Column<Request>[] = [
    number,
    { name: 'Made', cell: (r) => fullTime(r.asked_at) },
    { name: 'Action', cell: (r) => <>{r.action_text}{r.amount && <> <span className="num">{amount(r.amount)}</span></>}</> },
    { name: 'Record', cell: (r) => r.name ?? 'Not named' },
    { name: 'Office', cell: (r) => r.office?.name ?? 'Whole institution' },
    ...(list === 'mine' ? [] : [{ name: 'Maker', cell: (r: Request) => r.maker }]),
    ...(check ? [
      { name: 'Waiting', cell: (r: Request) => <span className="row">{waitingFor(r.asked_at)}{r.afterwards && <Chip tone="bad">Done already</Chip>}{r.raised && <Chip tone="wait">Late</Chip>}{r.votes ? <Chip>{votesOf(r)}</Chip> : r.checkers > 1 && <Chip>{r.yes.length} of {r.checkers} agreed</Chip>}</span> },
      { name: '', cell: (r: Request) => (
        <div className="row">
          <input type="checkbox" className="tick" aria-label={`Choose request ${r.number}`} checked={chosen.includes(r.id)} onChange={(e) => setChosen(e.target.checked ? [...chosen, r.id] : chosen.filter((x) => x !== r.id))} />
          <ButtonLink href={`/${workspace}/to-check/${r.id}`}>Check</ButtonLink>
        </div>
      ) },
    ] : [{ name: 'Result', cell: (r: Request) => { const [name, tone] = stateOf(r); return <Chip tone={tone}>{name}</Chip>; } }]),
  ];
  return (
    <>
      <Tools>
        <SearchBox label="Number, record or maker" value={text} onChange={setText} />
        <FindField hideLabel label="Office" placeholder="All offices" value={below} onChange={setBelow} find={findOffices} />
        {check && <Button disabled={!marked.length} onClick={() => setAsk(true)}>Approve selected</Button>}
      </Tools>
      <Table label={{ to_check: 'To check', mine: 'My requests', done: 'Done' }[list]} rows={rows} rowKey={(r) => r.id} problem={found.problem?.text} columns={columns}
        empty={{ to_check: 'Nothing waits for you.', mine: 'You have not asked for anything yet.', done: 'You have not answered anything yet.' }[list]} />
      {rows && (pages.previous || found.data?.next) && <Pager from={pages.page * 25 + 1} shown={rows.length} thing="requests" onPrevious={pages.previous} onNext={pages.next(found.data?.next)} />}
      {ask && <ApproveAll requests={marked} close={() => { setAsk(false); setChosen([]); again(); dispatchEvent(new Event(newNotice)); }} />}
    </>
  );
}

/** One after the other, each with its own checks. What is refused stays on the list. */
function ApproveAll({ requests, close }: { requests: Request[]; close: () => void }) {
  const [list] = useState(requests);
  const [busy, setBusy] = useState(false);
  const [results, setResults] = useState<Record<string, string>>();
  const run = async () => {
    setBusy(true);
    const got: Record<string, string> = {};
    for (const r of list) {
      try {
        const { data, error } = await core.POST('/requests/{id}/answer', { params: { path: { id: r.id }, header: { 'Request-Number': newRequestNumber() } }, body: { answer: 'approve' } });
        got[r.id] = data ? data.state === 'waiting' ? 'One more person must agree' : 'Approved' : problemOf(error).text;
      } catch { got[r.id] = problemOf({}).text; }
      setResults({ ...got });
    }
    setBusy(false);
  };
  const over = results !== undefined && !busy;
  return (
    <Confirm open title={over ? 'The answers' : `Approve ${list.length === 1 ? 'one request' : `${list.length} requests`}?`} action={over ? 'Close' : busy ? 'Working' : 'Approve'} busy={busy} onClose={close} onConfirm={over ? close : () => void run()}>
      <ul>{list.map((r) => <li key={r.id}><strong>{r.number}</strong> {what(r)}, by {r.maker}{results?.[r.id] && <>: <strong>{results[r.id]}</strong></>}</li>)}</ul>
      {!results && <Note tone="wait">Open a request to see what it changes.</Note>}
    </Confirm>
  );
}
