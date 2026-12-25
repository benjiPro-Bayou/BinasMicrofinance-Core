'use client';

import { useState } from 'react';
import { Button, Fields, Note, PageHead, TextField } from '@binas/ui-web';
import { amount, minus, money, typed } from '@binas/staff-web/amounts';
import { SheetView, from, type SheetFull } from '@binas/staff-web/collections/sheet';
import { core } from '@binas/staff-web/core';
import { useFresh, useLoad, useSaving } from '@binas/staff-web/data';
import { useRights } from '@binas/staff-web/me';
import { Form, Loaded } from '@binas/staff-web/parts';
import { useMyDrawer } from '../../../../shared/cash/data';
import { WithDrawer } from '../../../../shared/cash/drawer';

const right = 'collections.sheet.receive';

export function Receive({ id }: { id: string }) {
  const one = useLoad(`sheet ${id}`, (signal) => core.GET('/collection-sheets/{id}', { params: { path: { id } }, signal }));
  useFresh(one.again);
  const mine = useMyDrawer();
  const may = useRights().makes(right);
  return (
    <Loaded from={one}>{(of) => (
      <>
        <PageHead title={from(of.sheet)} crumb="Collection sheets" />
        {of.sheet.state === 'received' && <Note tone="good">{money({ currency: of.sheet.currency, amount: of.sheet.total })} was counted, and every payment is booked. Each amount leads to its receipt.</Note>}
        {of.sheet.state === 'open' && may && (of.own ? <Note tone="wait">You wrote this sheet, so somebody else counts its cash.</Note> : <WithDrawer from={mine}>{() => <Count key={of.sheet.version} of={of} done={() => { one.again(); mine.again(); }} />}</WithDrawer>)}
        <SheetView of={of} receipt="/teller/transactions" />
      </>
    )}</Loaded>
  );
}

function Count({ of: { sheet }, done }: { of: SheetFull; done: () => void }) {
  const [cash, setCash] = useState('');
  const [back, setBack] = useState(false);
  const saving = useSaving(right);
  const differs = cash.trim() !== '' && minus(typed(cash), sheet.total) !== '0.00';
  if (back) return <GiveBack sheet={sheet} close={() => setBack(false)} done={done} />;
  return (
    <>
      <Form title="Count the cash" right={right} atOnce action="Take the cash and book it" saving={saving} fields={['cash']} wrong={differs} onSave={async () => {
        if (!cash.trim()) return saving.miss('cash');
        const body = { version: sheet.version, cash: typed(cash) };
        if (await saving.save({ id: sheet.id, ...body }, (header) => core.POST('/collection-sheets/{id}/cash', { params: { path: { id: sheet.id }, header }, body }))) done();
      }}>
        <Fields><TextField label="Cash that you counted" required inputMode="decimal" autoComplete="off" value={cash} onChange={(e) => setCash(e.target.value)} problem={saving.at('cash')} hint={`${sheet.currency}. The sheet says ${amount(sheet.total)}`} /></Fields>
        {differs && <Note tone="bad">This is not what the sheet says: {minus(typed(cash), sheet.total)}. Count again, or give the sheet back.</Note>}
      </Form>
      <div className="row"><Button onClick={() => setBack(true)}>Give the sheet back</Button></div>
    </>
  );
}

function GiveBack({ sheet, close, done }: { sheet: SheetFull['sheet']; close: () => void; done: () => void }) {
  const [reason, setReason] = useState('');
  const saving = useSaving(right);
  return (
    <Form title="Give the sheet back" right={right} atOnce action="Give it back" saving={saving} fields={['reason']} onCancel={close} onSave={async () => {
      const body = { version: sheet.version, reason: reason.trim() };
      if (!body.reason) return saving.miss('reason');
      if (await saving.save({ id: sheet.id, ...body }, (header) => core.POST('/collection-sheets/{id}/return', { params: { path: { id: sheet.id }, header }, body }))) done();
    }}>
      <Note>The cash stays with {sheet.by.name}, who corrects the sheet.</Note>
      <Fields><TextField label="Reason" required wide maxLength={300} value={reason} onChange={(e) => setReason(e.target.value)} problem={saving.at('reason')} hint={`${sheet.by.name} reads it`} /></Fields>
    </Form>
  );
}
