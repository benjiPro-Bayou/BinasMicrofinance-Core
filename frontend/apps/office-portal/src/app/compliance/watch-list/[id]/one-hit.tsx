'use client';

import Link from 'next/link';
import { useState, type ReactNode } from 'react';
import { Button, Card, Chip, Details, Note, PageHead, Pills, Table, TextArea } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { countryName } from '@binas/staff-web/clients/countries';
import { statuses } from '@binas/staff-web/clients/words';
import { core } from '@binas/staff-web/core';
import { corrected } from '@binas/staff-web/correcting';
import { useForm, useLoad, useSaving } from '@binas/staff-web/data';
import { useRights } from '@binas/staff-web/me';
import { Form, fullDay, fullTime, Loaded, SentForApproval } from '@binas/staff-web/parts';
import { answers, born, differs, from, home, listKinds, nameKinds, type Hit } from '../words';

type Full = Schemas['WatchHitFull'];
type Decision = Schemas['WatchDecision']['decision'];
const right = 'watch.hit.decide';

export function OneHit({ id }: { id: string }) {
  const hit = useLoad(id, (signal) => core.GET('/watch-hits/{id}', { params: { path: { id } }, signal }));
  return <Loaded from={hit}>{(h) => <Known key={h.hit.state} full={h} again={hit.again} />}</Loaded>;
}

function Known({ full: { hit: h, others, decided_by, decided_at, reason }, again }: { full: Full; again: () => void }) {
  const { alike: { name: n, ...alike } } = h;
  const may = useRights().makes(right);
  const [change, setChange] = useState(() => corrected(right) !== undefined);
  const status = h.client_status as keyof typeof statuses | undefined;
  const rows: [what: string, ours: ReactNode, theirs: ReactNode, different?: typeof alike.differs[number]][] = [
    ['Name', h.name, <>{n.names[0]}{n.names.length > 1 && <div className="soft">Also {n.names.slice(1).join(', ')}</div>}</>, 'spelling'],
    ['Birth', h.born_on ? fullDay(h.born_on) : 'Not known', born(n) || 'Not on the list', 'birth'],
    ['Country', countryName(h.country) || 'Not known', from(n) || 'Not on the list', 'country'],
    ['Person or company', h.owner ? `Owner of ${h.client}` : 'The client', nameKinds[n.kind], 'kind'],
    ['Number', <span key="n" className="num">{h.client_number}</span>, <span key="t" className="num">{n.number}</span>],
    ['Note', h.office?.name, n.note],
  ];
  return (
    <>
      <PageHead title={h.name} crumb={<Link href={home}>Watch list</Link>}><Chip tone={answers[h.state][1]}>{answers[h.state][0]}</Chip></PageHead>
      <Card title={`${alike.percent}% alike`}>
        <Details items={[
          ['Client', <Link key="c" href={`/back-office/clients/${h.client_id}`}>{h.client}</Link>], ['Status', status && <Chip key="s" tone={statuses[status][1]}>{statuses[status][0]}</Chip>],
          ['List', alike.list.name], ['Kind of list', `${listKinds[alike.list_kind][0]}. ${listKinds[alike.list_kind][1]}`], ['Found', fullTime(h.found_at)],
        ]} />
      </Card>
      <Table label="Both names" rows={rows} rowKey={([what]) => what} columns={[
        { name: 'What', cell: ([what]) => what }, { name: 'Our record', cell: ([, ours]) => ours }, { name: 'On the list', cell: ([, , theirs]) => theirs },
        { name: '', cell: ([, , , d]) => d && alike.differs.includes(d) && <Chip tone="wait">{differs[d]} differs</Chip> },
      ]} />
      {h.state !== 'open' && <Card title="Decision" right={may && !change && !h.waits && <Button onClick={() => setChange(true)}>Decide again</Button>}><Details items={[
        ['Decided', answers[h.state][0]], ['Reason', reason ?? ''], ['By', decided_by ?? 'The system'], ['When', decided_at ? fullTime(decided_at) : ''],
      ]} /></Card>}
      {h.waits ? <Note tone="wait"><SentForApproval of={h.waits} /></Note> : may && (h.state === 'open' || change) && <Decide hit={h} done={again} cancel={h.state === 'open' ? undefined : () => setChange(false)} />}
      {others.length > 0 && <Table label="Other names for this client" rows={others} rowKey={(o) => o.id} columns={[
        { name: 'Name', cell: (o) => <Link href={`${home}/${o.id}`}>{o.name}</Link> }, { name: 'On the list', cell: (o) => o.alike.name.names[0] }, { name: 'List', cell: (o) => o.alike.list.name },
        { name: 'Alike', right: true, cell: (o) => `${o.alike.percent}%` }, { name: 'Status', cell: (o) => <Chip tone={answers[o.state][1]}>{answers[o.state][0]}</Chip> },
      ]} />}
    </>
  );
}

/** What each answer does with the client. */
function result(h: Hit, decision: Decision) {
  if (decision === 'cleared') return h.client_status === 'pending' || h.client_status === 'rejected' ? 'The client becomes active when no other name is open. The answer counts until the name or the entry on the list changes.' : 'The client goes on. The answer counts until the name or the entry on the list changes.';
  if (h.alike.list_kind === 'public_office') return 'The person can be a client. The risk counts the public office, and the data are checked more often.';
  return h.client_status === 'pending' ? 'The client is rejected. The branch sees "Compliance office" as the reason, and nothing about the list.' : 'The risk becomes high. A client who has accounts already keeps them: decide with the branch manager what happens with the money.';
}

function Decide({ hit: h, done, cancel }: { hit: Hit; done: () => void; cancel?: () => void }) {
  const other: Decision = h.state === 'cleared' ? 'confirmed' : 'cleared';
  const { f, set } = useForm({ decision: other, reason: '' }, right);
  const saving = useSaving();
  return (
    <Form title={cancel ? 'Decide again' : 'Is it the same person or company?'} right={right} saving={saving} fields={['reason']} onCancel={cancel} onSave={async () => {
      if (await saving.save({ id: h.id, ...f }, (header) => core.POST('/watch-hits/{id}/decision', { params: { path: { id: h.id }, header }, body: f }))) done();
    }}>
      <Pills label="Answer" value={f.decision} onChange={(decision) => set('decision', decision)} options={(['cleared', 'confirmed'] as const).filter((d) => d !== h.state).map((value) => ({ value, name: answers[value][0] }))} />
      <Note tone={f.decision === 'cleared' ? 'info' : 'wait'}>{result(h, f.decision)}</Note>
      <TextArea label="Reason" required maxLength={500} value={f.reason} onChange={(e) => set('reason', e.target.value)} problem={saving.at('reason')} hint="What you compared, for example the birth date on the passport" />
    </Form>
  );
}
