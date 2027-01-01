'use client';

import { useState } from 'react';
import { Button, Chip, Dialog, Note, SearchBox, SelectField, Table, Tools, type Tone } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { amount } from '@binas/staff-web/amounts';
import { core } from '@binas/staff-web/core';
import { useCalm, useLoad, usePages } from '@binas/staff-web/data';
import { why } from '@binas/staff-web/outside/words';
import { fullTime, NewestFirst } from '@binas/staff-web/parts';
import { services } from '../words';

type Message = Schemas['PartnerMessage'];
const results: Record<NonNullable<Message['result']>, [string, Tone]> = { paid: ['Good', 'good'], failed: ['Refused', 'bad'], unknown: ['No clear answer', 'wait'], not_sent: ['Not sent', 'bad'] };
const resultOf = (m: Message): [string, Tone] => (m.result ? results[m.result] : ['No answer yet', 'wait']);

/** What went to the partner and came back. Names, numbers and keys are hidden before anything is kept. */
export function Messages({ id }: { id: string }) {
  const [text, setText] = useState('');
  const [result, setResult] = useState<NonNullable<Message['result']> | ''>('');
  const [open, setOpen] = useState<Message>();
  const reference = useCalm(text.trim());
  const key = `partner messages ${id} ${reference} ${result}`;
  const pages = usePages(key);
  const list = useLoad(`${key} ${pages.cursor}`, (signal) => core.GET('/partners/{id}/messages', { params: { path: { id }, query: { reference: reference || undefined, result: result || undefined, cursor: pages.cursor } }, signal }));
  return (
    <>
      <Tools>
        <SearchBox label="Our reference" value={text} onChange={setText} />
        <SelectField hideLabel label="Result" value={result} onChange={(e) => setResult(e.target.value as typeof result)} options={[{ value: '', name: 'All results' }, ...Object.entries(results).map(([value, [name]]) => ({ value, name }))]} />
      </Tools>
      {list.data?.away && <Note tone="wait">The program that talks to partners does not answer now, so its messages cannot be shown.</Note>}
      <Table label="Messages" rows={list.data?.items} rowKey={(m) => m.id} problem={list.problem?.text} empty="None here." columns={[
        { name: 'Time', cell: (m) => <span className="whole">{fullTime(m.at)}</span> },
        { name: 'Service', cell: (m) => <>{services[m.service]}{m.came && <small>, they asked us</small>}{m.test && <small>, test</small>}</> },
        { name: 'Reference', cell: (m) => <span className="num">{m.reference}</span> },
        { name: 'Amount', right: true, cell: (m) => m.amount && <span className="num">{amount(m.amount)}</span> },
        { name: 'Took', right: true, cell: (m) => m.took_ms !== undefined && `${m.took_ms} ms` },
        { name: 'Result', cell: (m) => { const [name, tone] = resultOf(m); return <><Chip tone={tone}>{name}</Chip>{(m.code || m.problem) && <small> {m.code ? `Code ${m.code}` : why(m.problem!)}</small>}</>; } },
        { name: '', cell: (m) => <Button aria-label={`Open the message ${m.reference}`} onClick={() => setOpen(m)}>Open</Button> },
      ]} />
      <NewestFirst pages={pages} next={list.data?.next} />
      {open && (
        <Dialog title={`${services[open.service]}, ${open.reference}`} onClose={() => setOpen(undefined)}>
          <h3>{open.came ? 'What they asked' : 'What we sent'}</h3>
          <pre className="query" tabIndex={0}>{open.sent || 'Nothing'}</pre>
          <h3>{open.came ? 'What we answered' : 'What came back'}</h3>
          <pre className="query" tabIndex={0}>{open.answered || 'Nothing'}</pre>
        </Dialog>
      )}
    </>
  );
}
