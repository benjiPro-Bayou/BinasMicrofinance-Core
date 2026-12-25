'use client';

import Link from 'next/link';
import { useState } from 'react';
import { Button, Card, Details, Note, PageHead, Table } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { money } from '@binas/staff-web/amounts';
import { core } from '@binas/staff-web/core';
import { correcting } from '@binas/staff-web/correcting';
import { useFresh, useForm, useLoad, usePages, useSaving } from '@binas/staff-web/data';
import { useRights } from '@binas/staff-web/me';
import { Form, fullDay, fullTime, Loaded, NewestFirst } from '@binas/staff-web/parts';
import { CashierForm } from '../../../../shared/cash/cashier-form';
import { type Counted, type Money } from '../../../../shared/cash/data';
import { DrawerForm } from '../../../../shared/cash/drawer-form';
import { DrawerState } from '../../../../shared/cash/drawer-table';
import { Lines } from '../../../../shared/cash/lists';
import { countFields, Counts, countsFor } from '../../../../shared/cash/notes';

type Drawer = Schemas['CashDrawer'];
type Open = 'edit' | 'cashier' | 'close' | Schemas['CashCashierRow'];

export function Teller({ id }: { id: string }) {
  const drawer = useLoad(id, (signal) => core.GET('/drawers/{id}', { params: { path: { id } }, signal }));
  useFresh(drawer.again);
  return <Loaded from={drawer}>{(d) => <Known drawer={d} again={drawer.again} />}</Loaded>;
}

function Known({ drawer: d, again }: { drawer: Drawer; again: () => void }) {
  const { makes } = useRights();
  const [open, setOpen] = useState<Open | undefined>(() => (correcting()?.action === 'cash.drawer.save' ? 'edit' : undefined));
  const office = useLoad(d.office.id, (signal) => core.GET('/offices/{id}/drawers', { params: { path: { id: d.office.id } }, signal }));
  const currencies = office.data?.currencies;
  const pages = usePages(d.id);
  const lines = useLoad(`${d.id} ${pages.cursor}`, (signal) => core.GET('/drawers/{id}/lines', { params: { path: { id: d.id }, query: { cursor: pages.cursor, limit: 20 } }, signal }));
  useFresh(lines.again);
  const close = () => setOpen(undefined);
  const done = () => { close(); again(); };
  return (
    <>
      <PageHead title={d.name} crumb={<><Link href="/supervisor/tellers">Tellers</Link> / {d.office.name}</>}>
        {makes('cash.drawer.save') && <Button onClick={() => setOpen('edit')}>Edit</Button>}
        {makes('cash.drawer.assign') && d.status === 'active' && <Button look="main" onClick={() => setOpen('cashier')}>Assign a cashier</Button>}
      </PageHead>
      {d.waits && <Note tone="wait">A change of this drawer waits for approval, <Link href={`/supervisor/to-check/${d.waits.request_id}`}>request {d.waits.number}</Link>.</Note>}
      {open === 'edit' && currencies && <DrawerForm key={d.version} drawer={d} office={d.office.id} currencies={currencies} cancel={close} done={done} />}
      {open === 'cashier' && <CashierForm drawers={[d]} office={d.office.id} cancel={close} done={done} />}
      {typeof open === 'object' && <CashierForm key={open.id} drawers={[d]} office={d.office.id} row={open} cancel={close} done={done} />}
      {open === 'close' && d.turn && currencies && <CloseForm drawer={d.id} turn={d.turn} currencies={currencies} cancel={close} done={done} />}
      <Card title="Drawer" right={<DrawerState of={d} />}>
        <Details items={[
          ['Description', d.note ?? 'None'], ['Most cash', d.most.length ? d.most.map((m) => money({ currency: m.currency, amount: m.most })).join(', ') : 'No limit'],
          ...(d.turn ? [
            ['Open for', d.turn.cashier.name], ['Opened', fullTime(d.turn.opened_at)], ['Cash now', d.turn.cash.map(money).join(', ') || 'None'],
          ] as [string, string][] : []),
        ]} />
        {d.turn && makes('cash.drawer.close') && <div className="row"><Button onClick={() => setOpen('close')}>Close it for {d.turn.cashier.name}</Button></div>}
      </Card>
      <Table label="Cashiers" rows={d.cashiers} rowKey={(c) => c.id} empty="Nobody has this drawer yet." columns={[
        { name: 'Cashier', cell: (c) => c.user.name },
        { name: 'From', cell: (c) => fullDay(c.starts_on) },
        { name: 'To', cell: (c) => fullDay(c.ends_on) },
        { name: 'Note', cell: (c) => c.note ?? '' },
        { name: '', cell: (c) => makes('cash.drawer.assign') ? <button type="button" className="text-button" aria-label={`Change the days of ${c.user.name}`} onClick={() => setOpen(c)}>Change days</button> : null },
      ]} />
      <h2>Cash in and out</h2>
      <Lines label="Cash in and out" from={lines} />
      <NewestFirst pages={pages} next={lines.data?.next} />
    </>
  );
}

const right = 'cash.drawer.close';
function CloseForm({ drawer, turn, currencies, cancel, done }: { drawer: string; turn: Schemas['CashTurn']; currencies: Money[]; cancel: () => void; done: () => void }) {
  const { f, set } = useForm({ counts: [] as Counted[] }, right);
  const saving = useSaving();
  return (
    <Form right={right} title={`Close the drawer of ${turn.cashier.name}`} saving={saving} fields={countFields(turn.cash.length)} onCancel={cancel} onSave={async () => {
      const body = { turn_id: turn.id, counts: countsFor(turn.cash, f.counts) };
      if (await saving.save({ drawer, ...body }, (header) => core.POST('/drawers/{id}/close', { params: { path: { id: drawer }, header }, body }))) done();
    }}>
      <Note tone="wait">Only when the cashier cannot do it. Count with a second person. Cash that is on its way stays where it was.</Note>
      <Counts should={turn.cash} currencies={currencies} counts={f.counts} onChange={(counts) => set('counts', counts)} at={saving.at} />
    </Form>
  );
}
