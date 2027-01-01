'use client';

import { useState } from 'react';
import { Button, Chip, Fields, Note, PageHead, Table, TextField } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { money } from '@binas/staff-web/amounts';
import { core } from '@binas/staff-web/core';
import { useForm, useSaving } from '@binas/staff-web/data';
import { Form, fullTime } from '@binas/staff-web/parts';
import { useRights } from '@binas/staff-web/me';
import { pieces, useMyDrawer, type Move, type Notes } from '../../../shared/cash/data';
import { WithDrawer } from '../../../shared/cash/drawer';
import { Pieces } from '../../../shared/cash/notes';

/** Cash that comes to the own drawer, and what is on its way from it. */
export function ToAccept() {
  const mine = useMyDrawer();
  const [open, setOpen] = useState<{ id: string; what: 'accept' | 'refuse' }>();
  const [done, setDone] = useState<string>();
  const may = useRights().makes('cash.counter.accept');
  const end = (text: string) => { setOpen(undefined); setDone(text); mine.again(); };
  return (
    <>
      <PageHead title="Cash to accept" />
      <p>Count the cash with the person who brings it. It joins your drawer only after you accept.</p>
      {done && <Note tone="good">{done}</Note>}
      <WithDrawer from={mine}>{(_, { moves, currencies }) => {
        const one = moves.find((m) => m.id === open?.id);
        return (
          <>
            {one && open?.what === 'accept' && <Accept key={one.id} move={one} currencies={currencies} cancel={() => setOpen(undefined)} done={() => end(`${money(one)} is in your drawer now.`)} />}
            {one && open?.what === 'refuse' && <Refuse key={one.id} move={one} cancel={() => setOpen(undefined)} done={() => end(`${money(one)} stays where it was.`)} />}
            <Table label="Cash on its way" rows={moves} rowKey={(m) => m.id} empty="No cash is on its way." columns={[
              { name: 'From', cell: (m) => m.from },
              { name: 'To', cell: (m) => m.to },
              { name: 'Amount', right: true, cell: (m) => money(m) },
              { name: 'Sent', cell: (m) => fullTime(m.at) },
              { name: 'Note', cell: (m) => m.note ?? '' },
              { name: 'Status', cell: () => <Chip tone="wait">On its way</Chip> },
              { name: '', cell: (m) => may && (
                <span className="row">
                  {m.to_me && <Button look="main" onClick={() => { setDone(undefined); setOpen({ id: m.id, what: 'accept' }); }}>Count</Button>}
                  <Button onClick={() => { setDone(undefined); setOpen({ id: m.id, what: 'refuse' }); }}>{m.to_me ? 'Refuse' : 'Take back'}</Button>
                </span>
              ) },
            ]} />
          </>
        );
      }}</WithDrawer>
    </>
  );
}

function Accept({ move, currencies, done, cancel }: { move: Move; currencies: Schemas['CashMoney'][]; done: () => void; cancel: () => void }) {
  const [notes, setNotes] = useState<Notes>({});
  const saving = useSaving();
  return (
    <Form right="cash.counter.accept" atOnce action={`Accept ${money(move)}`} title={`${money(move)} from ${move.from}`} saving={saving} fields={['notes']} onCancel={cancel} onSave={async () => {
      const body = { notes: pieces(notes) };
      if (await saving.save({ id: move.id, ...body }, (header) => core.POST('/cash-moves/{id}/accept', { params: { path: { id: move.id }, header }, body }))) done();
    }}>
      <Pieces money={currencies.find((c) => c.code === move.currency)} notes={notes} onChange={setNotes} problem={saving.at('notes')} />
    </Form>
  );
}

function Refuse({ move, done, cancel }: { move: Move; done: () => void; cancel: () => void }) {
  const { f, set } = useForm({ reason: '' });
  const saving = useSaving();
  return (
    <Form right="cash.counter.refuse" atOnce action={move.to_me ? 'Refuse the cash' : 'Take it back'} title={`${money(move)}, ${move.from} to ${move.to}`} saving={saving} fields={['reason']} onCancel={cancel} onSave={async () => {
      const body = { reason: f.reason.trim() };
      if (!body.reason) return saving.miss('reason');
      if (await saving.save({ id: move.id, ...body }, (header) => core.POST('/cash-moves/{id}/refuse', { params: { path: { id: move.id }, header }, body }))) done();
    }}>
      <Fields><TextField label="Reason" required wide maxLength={300} value={f.reason} onChange={(e) => set('reason', e.target.value)} problem={saving.at('reason')} hint="The other person reads it" /></Fields>
    </Form>
  );
}
