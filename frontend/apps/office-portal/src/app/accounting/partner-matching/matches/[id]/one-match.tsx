'use client';

import Link from 'next/link';
import { Card, Chip, Details, Fields, Note, PageHead, Table, TextField } from '@binas/ui-web';
import { core } from '@binas/staff-web/core';
import { amount } from '@binas/staff-web/amounts';
import { useForm, useLoad, useSaving } from '@binas/staff-web/data';
import { Can } from '@binas/staff-web/me';
import { Form, fullDay, fullTime, Loaded } from '@binas/staff-web/parts';
import { nameOf, signed } from '../../[id]/one-source';
import { home } from '../../partner-matching';

export function OneMatch({ id }: { id: string }) {
  const match = useLoad(id, (signal) => core.GET('/matching/matches/{id}', { params: { path: { id } }, signal }));
  return (
    <Loaded from={match}>{(m) => (
      <>
        <PageHead title="Matched lines" crumb={<Link href={`${home}/${m.source.id}`}>{m.source.name}</Link>} />
        <Card title="Match" right={m.undone ? <Chip tone="off">Undone</Chip> : <Chip tone="good">Matched</Chip>}>
          <Details items={[['How', m.automatic ? 'By itself, because the lines fit' : 'By hand'], ['By', m.by], ['When', fullTime(m.at)], ...(m.comment ? [['Why', m.comment] as [string, string]] : [])]} />
        </Card>
        {m.undone ? <Note>This match was undone. Its lines are open again.</Note> : (
          <>
            <Table label="Lines of both sides" rows={m.lines} rowKey={(l) => l.id} columns={[
              { name: 'Side', cell: (l) => (l.side === 'statement' ? 'On the statement' : 'In the books') },
              { name: 'Line', cell: (l) => <Link href={`${home}/lines/${l.id}`}>{nameOf(l)}</Link> },
              { name: 'Date', cell: (l) => fullDay(l.date) }, { name: 'Amount', right: true, cell: (l) => amount(signed(l)) }, { name: 'Reference', cell: (l) => l.reference ?? '' }, { name: 'Text', cell: (l) => l.description },
            ]} />
            <Can make="matching.match.undo"><Undo id={id} done={match.again} /></Can>
          </>
        )}
      </>
    )}</Loaded>
  );
}

function Undo({ id, done }: { id: string; done: () => void }) {
  const { f, set } = useForm({ comment: '' }, 'matching.match.undo');
  const saving = useSaving();
  return (
    <Form right="matching.match.undo" title="Undo the match" saving={saving} fields={['comment']} onSave={async () => {
      if (await saving.save({ id, ...f }, (header) => core.POST('/matching/matches/{id}/undo', { params: { path: { id }, header }, body: f }))) done();
    }}>
      <Note>The lines are open again, and the system leaves them to a person from then on.</Note>
      <Fields><TextField label="Why they do not belong together" wide required maxLength={300} value={f.comment} onChange={(e) => set('comment', e.target.value)} problem={saving.at('comment')} /></Fields>
    </Form>
  );
}
