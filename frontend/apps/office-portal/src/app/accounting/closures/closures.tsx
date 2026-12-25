'use client';

import { useState } from 'react';
import { Button, CheckField, Fields, FindField, Note, PageHead, SearchBox, Table, Tabs, TextField, Tools, type Choice } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { core } from '@binas/staff-web/core';
import { correctedHere } from '@binas/staff-web/correcting';
import { findOffices, useCalm, useForm, useLoad, usePages, useSaving } from '@binas/staff-web/data';
import { useRights } from '@binas/staff-web/me';
import { Form, fullDay, fullTime } from '@binas/staff-web/parts';
import { whole } from '../../../shared/periods';
import { YearEnd } from './year-end';

const close = 'ledger.closing.close';
const again = 'ledger.closing.open';

export function Closures({ tab, before }: { tab?: string; before?: string }) {
  const { sees } = useRights();
  const [open, setOpen] = useState<string | undefined>(tab === 'year' ? 'Year end' : undefined);
  const tabs = [
    ...(sees('ledger.closing.view') ? [{ name: 'Offices', content: <Offices first={before} /> }] : []),
    ...(sees('ledger.year.view') ? [{ name: 'Year end', content: <YearEnd /> }] : []),
  ];
  return (
    <>
      <PageHead title="Closures" crumb="Period end" />
      <Tabs label="Kinds of closures" open={Math.max(0, tabs.findIndex((t) => t.name === open))} onOpen={(at) => setOpen(tabs[at]?.name)} items={tabs} />
    </>
  );
}

type Asked = { what: typeof close | typeof again; of?: Schemas['LedgerClosing'] };

function Offices({ first }: { first?: string }) {
  const { makes } = useRights();
  const [ask, setAsk] = useState<Asked | undefined>(() => {
    const back = correctedHere()?.action;
    return back === close || back === again ? { what: back } : undefined;
  });
  const [search, setSearch] = useState('');
  const [below, setBelow] = useState<Choice>();
  const [before, setBefore] = useState(first ?? '');
  const query = { search: useCalm(search).trim() || undefined, below: below?.id, before: whole(before) ? before : undefined, limit: 20 };
  const key = JSON.stringify(query);
  const pages = usePages(key);
  const list = useLoad(`${key}${pages.cursor}`, (signal) => core.GET('/ledger/closings', { params: { query: { ...query, cursor: pages.cursor } }, signal }));
  return (
    <>
      <Note>After a day is closed, nobody books on it any more, and its figures stay as they are. An open office can be closed until any day before the business date.</Note>
      <div className="row">
        {makes(close) && <Button look="main" onClick={() => setAsk({ what: close })}>Close books</Button>}
        {makes(again) && <Button onClick={() => setAsk({ what: again })}>Open again</Button>}
      </div>
      {ask && <Ask key={`${ask.what} ${ask.of?.office.id}`} ask={ask} last={list.data?.last_day} cancel={() => setAsk(undefined)} done={() => { setAsk(undefined); list.again(); }} />}
      <Tools>
        <SearchBox label="Office name or code" value={search} onChange={setSearch} />
        <FindField hideLabel label="Below" placeholder="Below any office" value={below} onChange={setBelow} find={findOffices} />
      </Tools>
      <Fields><TextField label="Not closed until" type="date" value={before} onChange={(e) => setBefore(e.target.value)} hint="Shows only offices that still need closing" /></Fields>
      <Table label="Closures" rows={list.data?.items} rowKey={(c) => c.office.id} problem={list.problem?.text} empty={whole(before) ? 'Every office is closed until this day.' : 'No office fits.'} columns={[
        { name: 'Office', cell: (c) => c.office.name },
        { name: 'Closed until', cell: (c) => (c.until ? fullDay(c.until) : 'Never closed') },
        { name: 'Asked by', cell: (c) => c.by },
        { name: 'When', cell: (c) => c.at && fullTime(c.at) },
        { name: 'Comment', cell: (c) => c.comment },
        { name: '', cell: (c) => (
          <div className="row">
            {makes(close) && <button type="button" className="text-button" aria-label={`Close ${c.office.name}`} onClick={() => setAsk({ what: close, of: c })}>Close</button>}
            {makes(again) && c.until && (!list.data?.year_until || c.until > list.data.year_until) && <button type="button" className="text-button" aria-label={`Open ${c.office.name} again`} onClick={() => setAsk({ what: again, of: c })}>Open again</button>}
          </div>
        ) },
      ]} />
      {list.data && (
        <div className="pager">
          <span>{list.data.year_until ? `The year until ${fullDay(list.data.year_until)} ended and stays closed` : 'No year ended yet'}</span>
          <div className="row">
            <Button disabled={!pages.previous} onClick={pages.previous}>Previous</Button>
            <Button disabled={!list.data.next} onClick={pages.next(list.data.next)}>Next</Button>
          </div>
        </div>
      )}
    </>
  );
}

function Ask({ ask: { what, of }, last, done, cancel }: { ask: Asked; last?: string; done: () => void; cancel: () => void }) {
  const closing = what === close;
  const { f, set } = useForm({ office: of?.office as Choice | undefined, below: false, until: '', from: '', comment: '' }, what);
  const saving = useSaving();
  const { at } = saving;
  return (
    <Form right={what} title={closing ? 'Close books' : 'Open closed days again'} saving={saving} fields={['office_id', 'until', 'from', 'comment']} onCancel={cancel} onSave={async () => {
      if (!f.office) return saving.miss('office_id');
      const day = closing ? f.until || last || '' : f.from;
      if (!day) return saving.miss('from');
      const same = { office_id: f.office.id, below: f.below, comment: f.comment };
      if (await saving.save({ what, ...same, day }, (header) => closing
        ? core.POST('/ledger/closings', { params: { header }, body: { ...same, until: day } })
        : core.POST('/ledger/closings/open', { params: { header }, body: { ...same, from: day } }))) done();
    }}>
      <Fields>
        <FindField label="Office" required value={f.office} onChange={(c) => set('office', c)} find={findOffices} problem={at('office_id')} />
        {closing
          ? <TextField label="Close until" type="date" required max={last} value={f.until || last || ''} onChange={(e) => set('until', e.target.value)} problem={at('until')} hint={last && `At the latest ${fullDay(last)}`} />
          : <TextField label="Open again from" type="date" required value={f.from} onChange={(e) => set('from', e.target.value)} problem={at('from')} hint="This day and all days after it" />}
        <TextField label="Comment" required maxLength={300} value={f.comment} onChange={(e) => set('comment', e.target.value)} problem={at('comment')} />
      </Fields>
      <CheckField label="Also every office below it" checked={f.below} onChange={(e) => set('below', e.target.checked)} />
      {!closing && <Note tone="wait">Figures of these days that were already given to somebody can change. Close the days again after the correction.</Note>}
    </Form>
  );
}

