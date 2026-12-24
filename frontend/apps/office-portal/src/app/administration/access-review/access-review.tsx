'use client';

import Link from 'next/link';
import { useState } from 'react';
import { Button, CheckField, Chip, Confirm, Figures, FindField, Note, PageHead, Pager, Pills, SearchBox, Table, TextField, Tools, type Choice, type Tone } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { core } from '../../../core';
import { findOffices, useCalm, useLoad, usePages, useSaving } from '../../../shared/data';
import { Can, useRights } from '../../../shared/me';
import { fullDay, fullTime, Loaded } from '../../../shared/parts';

type User = Schemas['ReviewUser'];
const findings: Record<Schemas['ReviewFinding'], [string, Tone]> = {
  locked: ['Locked', 'bad'], unused: ['Not used for 60 days', 'wait'], together: ['Rights do not fit together', 'bad'], administrator: ['Administrator', 'info'], several_roles: ['Several roles', 'info'],
};

export function AccessReview() {
  const review = useLoad('review', (signal) => core.GET('/access-review', { signal }));
  const [ask, setAsk] = useState(false);
  const saving = useSaving();
  return (
    <>
      <PageHead title="Access review" crumb="Users">
        {review.data && !review.data.open && <Can make="access.review.start"><Button onClick={() => setAsk(true)}>Start a review now</Button></Can>}
      </PageHead>
      {saving.problem && <Note tone="bad">{saving.problem.text}</Note>}
      <Loaded from={review}>{(r) => (
        <>
          <Figures items={[
            { name: r.open ? 'This review' : 'Last review', value: r.starts_on && r.answers_until ? `${fullDay(r.starts_on)} to ${fullDay(r.answers_until)}` : 'None yet', note: r.every_months === 1 ? 'Every month' : `Every ${r.every_months} months` },
            { name: 'Checked', value: `${r.answered} of ${r.users}` },
            { name: 'Roles taken away', value: String(r.taken), note: 'Users' },
            { name: 'Not used for 60 days', value: String(r.unused), note: 'Users' },
          ]} />
          {r.open && r.answers_until && <Note>Managers answer for their own people. Nobody answers for themselves. Roles without an answer end after {fullDay(r.answers_until)}.</Note>}
          {r.starts_on ? <List open={r.open} changed={review.again} /> : <Note>The first review starts by itself {r.every_months} months after the first roles were made. The interval is in the security settings.</Note>}
        </>
      )}</Loaded>
      <Confirm open={ask} title="Start a review now?" action="Start" busy={saving.busy} onClose={() => setAsk(false)} onConfirm={() => {
        void saving.save({ start: true }, (header) => core.POST('/access-review', { params: { header } })).then(() => { setAsk(false); review.again(); });
      }}>
        <p>Everybody who can confirm roles gets a message. Roles that nobody confirms in time end.</p>
      </Confirm>
    </>
  );
}

function List({ open, changed }: { open: boolean; changed: () => void }) {
  const [text, setText] = useState('');
  const [below, setBelow] = useState<Choice>();
  const [state, setState] = useState<'all' | 'open' | 'answered'>(open ? 'open' : 'all');
  const [answer, setAnswer] = useState<User>();
  const { makes } = useRights();
  const search = useCalm(text);
  const query = { search, below: below?.id, state: state === 'all' ? undefined : state, limit: 25 };
  const key = JSON.stringify(query);
  const pages = usePages(key);
  const list = useLoad(`${key}${pages.cursor}`, (signal) => core.GET('/access-review/users', { params: { query: { ...query, cursor: pages.cursor } }, signal }));
  return (
    <>
      <Pills label="Answer" value={state} onChange={setState} options={[{ value: 'open', name: 'Not checked' }, { value: 'answered', name: 'Checked' }, { value: 'all', name: 'All' }]} />
      <Tools>
        <SearchBox label="Name or username" value={text} onChange={setText} />
        <FindField hideLabel label="Office" placeholder="All offices" value={below} onChange={setBelow} find={findOffices} />
      </Tools>
      <Table label="Users in the review" rows={list.data?.items} rowKey={(u) => u.user.id} problem={list.problem?.text} empty="Nobody is left here." columns={[
        { name: 'User', cell: (u) => <Link href={`/administration/users/${u.user.id}`}>{u.user.name}</Link> },
        { name: 'Office', cell: (u) => u.office.name },
        { name: 'Roles', cell: (u) => u.roles.map((r) => `${r.role.name}${r.office ? `, ${r.office.name}` : ''}${r.ends_on ? ` until ${fullDay(r.ends_on)}` : ''}`).join('; ') || 'None' },
        { name: 'Last sign in', cell: (u) => u.last_sign_in ? fullTime(u.last_sign_in) : 'Never' },
        { name: 'What we saw', cell: (u) => <span className="row">{u.findings.length ? u.findings.map((x) => <Chip key={x} tone={findings[x][1]}>{findings[x][0]}</Chip>) : 'Nothing special'}</span> },
        { name: 'Answer', cell: (u) => u.answer ? <>{u.taken?.length ? `Taken away: ${u.taken.join(', ')}` : 'Kept'}<br /><span className="soft">{u.by ?? 'Nobody answered in time'}{u.by && u.note ? `: ${u.note}` : ''}</span></>
          : u.own ? <Chip>This is you</Chip> : open && makes('access.review.answer') ? <Button aria-label={`Answer for ${u.user.name}`} onClick={() => setAnswer(u)}>Answer</Button> : 'Open' },
      ]} />
      {list.data && <Pager from={pages.page * 25 + 1} shown={list.data.items.length} count={list.data.count > 1000 ? undefined : list.data.count} thing="users"
        onPrevious={pages.previous} onNext={pages.next(list.data.next)} />}
      {answer && <Answer key={answer.user.id} user={answer} close={(done) => { setAnswer(undefined); if (done) { list.again(); changed(); } }} />}
    </>
  );
}

function Answer({ user: u, close }: { user: User; close: (done: boolean) => void }) {
  const roles = [...new Map(u.roles.map((r) => [r.role.id, r.role.name]))];
  const [keep, setKeep] = useState<string[]>(roles.map(([id]) => id));
  const [note, setNote] = useState('');
  const saving = useSaving();
  const take = roles.map(([id]) => id).filter((id) => !keep.includes(id));
  return (
    <Confirm open title={`Roles of ${u.user.name}`} action={take.length ? 'Take away what is not ticked' : 'Keep all'} danger={take.length > 0} busy={saving.busy} onClose={() => close(false)} onConfirm={() => {
      const body = { take, note: note.trim() || undefined };
      void saving.save({ id: u.user.id, ...body }, (header) => core.PUT('/access-review/users/{id}', { params: { path: { id: u.user.id }, header }, body })).then((ok) => { if (ok) close(true); });
    }}>
      <p>Which roles does this person still need for the work?</p>
      {roles.map(([id, name]) => <CheckField key={id} label={name} checked={keep.includes(id)} onChange={(e) => setKeep(e.target.checked ? [...keep, id] : keep.filter((x) => x !== id))} />)}
      <TextField label="Note for the report" maxLength={300} value={note} onChange={(e) => setNote(e.target.value)} />
      {saving.problem && <Note tone="bad">{saving.problem.text}</Note>}
    </Confirm>
  );
}
