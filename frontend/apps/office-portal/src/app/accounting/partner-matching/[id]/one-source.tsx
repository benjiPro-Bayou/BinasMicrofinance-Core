'use client';

import Link from 'next/link';
import { useEffect, useState } from 'react';
import { Button, ButtonLink, Card, Chip, Details, Fields, Note, PageHead, SearchBox, SelectField, Table, TextField, Tools } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { core } from '@binas/staff-web/core';
import { amount, change, isNothing, plus } from '@binas/staff-web/amounts';
import { corrected } from '@binas/staff-web/correcting';
import { useCalm, useForm, useLoad, usePages, useSaving } from '@binas/staff-web/data';
import { useRights } from '@binas/staff-web/me';
import { Form, fullDay, Loaded, Went } from '@binas/staff-web/parts';
import { some } from '@binas/staff-web/requests';
import { home, loading, StateOf } from '../partner-matching';
import { kinds, SourceForm } from '../source-form';

export type Line = Schemas['MatchingLine'];
type Side = Schemas['MatchingSide'];
const match = 'matching.match.add';
const sides: Record<Side, string> = { statement: 'On the statement', books: 'In the books' };
const states = { open: 'Not matched yet', late: 'Past the last day', matched: 'Matched' };
type State = keyof typeof states;

/** What came in is above zero, what went out below. */
export const signed = (l: Line) => (l.direction === 'out' ? `-${l.amount}` : l.amount);
const sum = (list: Line[]) => (list[0] ? plus(signed(list[0]), ...list.slice(1).map(signed)) : '0.00');
export const nameOf = (l: Line) => (l.entry ? `Entry ${l.entry.number}` : `Line ${l.number}`);

export function OneSource({ id }: { id: string }) {
  const { makes } = useRights();
  const source = useLoad(id, (signal) => core.GET('/matching/sources/{id}', { params: { path: { id } }, signal }));
  const [round, setRound] = useState(0);
  const [chosen, setChosen] = useState<Line[]>([]);
  const [ran, setRan] = useState<Schemas['MatchingRun']>();
  const running = useSaving();
  const again = () => { setChosen([]); setRound((n) => n + 1); source.again(); };
  useSentLines(setChosen);
  const run = async () => {
    setRan(undefined);
    if (await running.save(id, async (header) => {
      const got = await core.POST('/matching/sources/{id}/run', { params: { path: { id }, header } });
      if (got.data && 'matched' in got.data) setRan(got.data);
      return got;
    })) again();
  };
  const toggle = (l: Line) => setChosen((now) => (now.some((x) => x.id === l.id) ? now.filter((x) => x.id !== l.id) : [...now, l]));
  return (
    <Loaded from={source}>{({ source: s, ...sums }) => (
      <>
        <PageHead title={s.name} crumb={<Link href={home}>Partner matching</Link>}>
          {s.status === 'active' && makes('matching.line.save') && <ButtonLink href={loading}>Load a statement</ButtonLink>}
          {s.status === 'active' && makes('matching.source.run') && <Button look="main" disabled={running.busy} onClick={run}>{running.busy ? 'Matching' : 'Match what fits'}</Button>}
        </PageHead>
        <Went saving={running} />
        {ran && <Note tone="good">{ran.collected ? `${some(ran.collected, 'new line')} came from the books. ` : ''}{ran.matched ? `${some(ran.matched, 'pair')} matched.` : 'Nothing more fits by itself.'}</Note>}
        <Balances of={{ source: s, ...sums }} />
        {chosen.length > 0 && <Match source={s} lines={chosen} toggle={toggle} done={again} />}
        {(['statement', 'books'] as Side[]).map((side) => <Lines key={`${side} ${round}`} source={s} side={side} chosen={chosen} toggle={toggle} />)}
        <SourceForm key={s.version} of={s} done={source.again} />
      </>
    )}</Loaded>
  );
}

/** Lines of a request that was sent back are chosen again. */
function useSentLines(choose: (lines: Line[]) => void) {
  useEffect(() => {
    const sent = corrected(match)?.content.lines as string[] | undefined;
    if (!sent) return;
    let gone = false;
    Promise.all(sent.map((id) => core.GET('/matching/lines/{id}', { params: { path: { id } } }))).then((all) => {
      if (!gone) choose(all.flatMap((a) => (a.data && !a.data.line.match_id ? [a.data.line] : [])));
    }, () => undefined);
    return () => { gone = true; };
  }, [choose]);
}

function Balances({ of: { source: s, until, statement, books, open_statement, open_books, unexplained } }: { of: Schemas['MatchingSourceFull'] }) {
  return (
    <Card title={`Balances on ${fullDay(until)}`} right={<StateOf of={s} />}>
      <Details items={[
        ['Kind', kinds[s.kind]], ['Account in the ledger', s.account.name], ['Office', s.below ? `${s.office.name} and all below it` : s.office.name], ['Looks after it', s.owner.name],
        ['On the statement', statement ? `${s.currency} ${amount(statement)}` : 'The statement gave no balance'], ['In the books', `${s.currency} ${amount(books)}`],
        ['Only on the statement', amount(open_statement)], ['Only in the books', amount(open_books)],
      ]} />
      {unexplained && (isNothing(unexplained) ? <Note tone="good">The open lines explain the whole difference.</Note>
        : <Note tone="bad">{s.currency} {amount(unexplained)} of the difference has no line. A part of the statement is missing, or the balance before {fullDay(s.starts_on)} was different.</Note>)}
    </Card>
  );
}

function Lines({ source: s, side, chosen, toggle }: { source: Schemas['MatchingSource']; side: Side; chosen: Line[]; toggle: (l: Line) => void }) {
  const mayMatch = useRights().makes(match) && s.status === 'active';
  const [state, setState] = useState<State>('open');
  const [search, setSearch] = useState('');
  const query = { source: s.id, side, state, search: useCalm(search).trim() || undefined, limit: 20 };
  const key = JSON.stringify(query);
  const pages = usePages(key);
  const { data, problem } = useLoad(`${key}${pages.cursor}`, (signal) => core.GET('/matching/lines', { params: { query: { ...query, cursor: pages.cursor } }, signal }));
  return (
    <Card title={sides[side]}>
      <Tools>
        <SearchBox label={`Search ${sides[side].toLowerCase()}`} value={search} onChange={setSearch} />
        <SelectField hideLabel label={`State ${sides[side].toLowerCase()}`} value={state} onChange={(e) => setState(e.target.value as State)} options={(Object.keys(states) as State[]).map((value) => ({ value, name: states[value] }))} />
      </Tools>
      <Table label={sides[side]} rows={data?.items} rowKey={(l) => l.id} problem={problem?.text} empty={state === 'matched' ? 'Nothing is matched yet.' : 'Every line is matched.'} columns={[
        ...(mayMatch && state !== 'matched' ? [{ name: 'Choose', cell: (l: Line) => (
          <input type="checkbox" className="tick" aria-label={`Choose ${nameOf(l)}`} checked={chosen.some((x) => x.id === l.id)} onChange={() => toggle(l)} />
        ) }] : []),
        { name: 'Line', cell: (l) => <Link href={`${home}/lines/${l.id}`}>{nameOf(l)}</Link> },
        { name: 'Date', cell: (l) => fullDay(l.date) },
        { name: 'Amount', right: true, cell: (l) => amount(signed(l)) },
        { name: 'Reference', cell: (l) => l.reference ?? '' },
        { name: 'Text', cell: (l) => l.description },
        ...(state === 'matched' ? [{ name: 'Matched', cell: (l: Line) => <Link href={`${home}/matches/${l.match_id}`}>See both sides</Link> }] : [
          { name: 'Looks after it', cell: (l: Line) => l.owner.name },
          { name: 'Waits', cell: (l: Line) => some(l.days, 'day') },
          { name: 'Last day', cell: (l: Line) => <>{fullDay(l.due_on)} {l.late && <Chip tone="bad">Late</Chip>}</> },
        ]),
      ]} />
      <div className="pager">
        <span>{state === 'matched' ? 'The newest first' : 'The earliest last day first'}</span>
        <div className="row">
          <Button disabled={!pages.previous} onClick={pages.previous} aria-label={`Previous ${sides[side].toLowerCase()}`}>Previous</Button>
          <Button disabled={!data?.next} onClick={pages.next(data?.next)} aria-label={`Next ${sides[side].toLowerCase()}`}>Next</Button>
        </div>
      </div>
    </Card>
  );
}

function Match({ source: s, lines, toggle, done }: { source: Schemas['MatchingSource']; lines: Line[]; toggle: (l: Line) => void; done: () => void }) {
  const { f, set } = useForm({ comment: '' }, match);
  const saving = useSaving();
  const [statement, books] = (['statement', 'books'] as Side[]).map((side) => sum(lines.filter((l) => l.side === side))) as [string, string];
  const open = change(statement, books);
  return (
    <Form right={match} title="Match what you chose" saving={saving} fields={['comment']} wrong={lines.length < 2 || !isNothing(open)} onSave={async () => {
      const body = { source_id: s.id, lines: lines.map((l) => l.id), comment: f.comment };
      if (await saving.save(body, (header) => core.POST('/matching/matches', { params: { header }, body }))) done();
    }}>
      <Table label="Chosen lines" rows={lines} rowKey={(l) => l.id} columns={[
        { name: 'Line', cell: nameOf }, { name: 'Side', cell: (l) => sides[l.side] }, { name: 'Date', cell: (l) => fullDay(l.date) }, { name: 'Amount', right: true, cell: (l) => amount(signed(l)) },
        { name: 'Take out', cell: (l) => <Button onClick={() => toggle(l)} aria-label={`Take out ${nameOf(l)}`}>Take out</Button> },
      ]} />
      <p aria-live="polite" className="soft">On the statement {s.currency} {amount(statement)}, in the books {amount(books)}. {isNothing(open) ? (lines.length < 2 ? 'Choose the other line as well.' : 'Both sides are equal.') : `The difference is ${amount(open)}.`}</p>
      <Fields><TextField label="Why they belong together" wide required maxLength={300} value={f.comment} onChange={(e) => set('comment', e.target.value)} problem={saving.at('comment')} /></Fields>
    </Form>
  );
}
