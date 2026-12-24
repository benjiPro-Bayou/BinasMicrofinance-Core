'use client';

import { useState } from 'react';
import { Button, Card, CheckField, Chip, Note, Pills, Table } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { newPaper, paperInput, spread, type Paper, type PaperKind } from '@binas/staff-web/clients/entry';
import { FileList, Picture, type FileFacts } from '@binas/staff-web/clients/files';
import { PaperFields } from '@binas/staff-web/clients/form';
import { countryName } from '@binas/staff-web/clients/countries';
import { paperKinds } from '@binas/staff-web/clients/words';
import { core } from '@binas/staff-web/core';
import { corrected, keyAfter } from '@binas/staff-web/correcting';
import { useSaving } from '@binas/staff-web/data';
import { useRights } from '@binas/staff-web/me';
import { Form, fullDay } from '@binas/staff-web/parts';
import type { Known } from './client';

type Saved = Schemas['ClientPaper'];
const right = 'clients.paper.save';
const inUse = (p: Saved) => p.status === 'active';

/** A request about a paper that was sent back. */
function sentBack(): { paper: Paper; old?: boolean } | undefined {
  const back = corrected(right);
  if (!back) return undefined;
  const { kind, files, version: _, status, ...row } = back.content as unknown as Schemas['ClientPaperInput'];
  return { paper: { ...newPaper(kind), id: keyAfter(back.address, 'papers') ?? newPaper(kind).id, row: spread(row), files: back.files.filter((f) => files.includes(f.id)) }, old: status === 'old' };
}

export function Papers(known: Known) {
  const { c: { client, papers }, form } = known;
  const may = useRights().makes(right) && (client.status === 'active' || client.status === 'pending');
  const [edit, setEdit] = useState(sentBack);
  const show = (kind: PaperKind) => {
    const p = papers.find((x) => x.kind === kind && inUse(x));
    return p?.files[0] ? <Picture from={{ client: client.id }} file={p.files[0]} alt={`${paperKinds[kind]} of ${client.name}`} /> : <span className="picture empty">None yet</span>;
  };
  const over = (p: Saved) => inUse(p) && p.valid_until !== undefined && p.valid_until < form.today;
  if (edit) return <OnePaper key={edit.paper.id} {...known} first={edit} close={() => setEdit(undefined)} />;
  return (
    <>
      <Card title="Photo and signature">
        <div className="row pictures">
          {(['photo', 'signature'] as const).map((kind) => <figure key={kind}>{show(kind)}<figcaption>{paperKinds[kind]}</figcaption>{may && <Button onClick={() => setEdit({ paper: newPaper(kind) })}>New {paperKinds[kind].toLowerCase()}</Button>}</figure>)}
        </div>
      </Card>
      <Table label="Papers" rows={papers.filter((p) => p.kind !== 'photo' && p.kind !== 'signature')} rowKey={(p) => p.id} empty="There are no papers yet." columns={[
        { name: 'Paper', cell: (p) => p.type ?? paperKinds[p.kind] },
        { name: 'Number', cell: (p) => <span className="num">{p.number}</span> },
        { name: 'About', cell: (p) => p.note ?? countryName(p.country) },
        { name: 'Valid until', cell: (p) => (p.valid_until ? <>{fullDay(p.valid_until)} {over(p) && <Chip tone="bad">Ended</Chip>}</> : '') },
        { name: 'Files', cell: (p) => (p.files.length ? <FileList from={{ client: client.id }} files={p.files} /> : 'None') },
        { name: 'Status', cell: (p) => (inUse(p) ? <Chip tone="good">In use</Chip> : <Chip tone="off">Old</Chip>) },
        { name: '', cell: (p) => may && inUse(p) && <Button aria-label={`Change ${p.type ?? paperKinds[p.kind]}`} onClick={() => setEdit({ paper: { id: p.id, kind: p.kind, row: spread({ type: p.type, country: p.country, issued_on: p.issued_on, valid_until: p.valid_until, note: p.note }), files: p.files } })}>Change</Button> },
      ]} />
      {may && <div className="row"><Button onClick={() => setEdit({ paper: newPaper('identity') })}>Add a paper</Button></div>}
      <Note>The audit trail keeps who opens a paper. Photo and signature are there for everybody who sees the client.</Note>
    </>
  );
}

const kinds: PaperKind[] = ['identity', 'address', 'income', 'other'];

function OnePaper({ c: { client, papers }, form, again, first, close }: Known & { first: { paper: Paper; old?: boolean }; close: () => void }) {
  const [paper, setPaper] = useState(first.paper);
  const [old, setOld] = useState(first.old ?? false);
  const saving = useSaving(undefined, paper.id);
  const now = papers.find((p) => p.id === paper.id);
  const there = new Set(papers.flatMap((p) => p.files.map((f) => f.id)));
  const alone = paper.kind === 'photo' || paper.kind === 'signature';
  const name = now?.type ?? paperKinds[paper.kind];
  return (
    <Form title={now ? `Change ${name}` : alone ? `New ${name.toLowerCase()}` : 'New paper'} right={right} saving={saving} onCancel={close}
      fields={['type', 'number', 'country', 'issued_on', 'valid_until', 'note', 'files']} onSave={async () => {
        const body = { ...paperInput(paper, now?.version), status: old ? 'old' as const : 'active' as const };
        if (await saving.save({ id: client.id, paper: paper.id, ...body }, (header) => core.PUT('/clients/{id}/papers/{paper}', { params: { path: { id: client.id, paper: paper.id }, header }, body }))) { close(); again(); }
      }}>
      {!now && !alone && <Pills label="What it proves" value={paper.kind} onChange={(kind) => setPaper({ ...paper, kind, row: {} })} options={kinds.map((value) => ({ value, name: paperKinds[value] }))} />}
      <PaperFields paper={paper} company={client.kind === 'company'} form={form} at={saving.at} saved={now?.number} onChange={setPaper} place={(f: FileFacts) => (there.has(f.id) ? { client: client.id } : 'own')} />
      {now && !alone && <CheckField label="This paper is not in use any more" checked={old} onChange={(e) => setOld(e.target.checked)} />}
      {alone && !now && papers.some((p) => p.kind === paper.kind && inUse(p)) && <Note>It takes the place of the one before, which stays in the history.</Note>}
    </Form>
  );
}
