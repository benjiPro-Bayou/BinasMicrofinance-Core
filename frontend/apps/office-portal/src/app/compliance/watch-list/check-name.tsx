'use client';

import { useState } from 'react';
import { Button, Card, Fields, Note, SelectField, Table, TextField } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { countries } from '@binas/staff-web/clients/countries';
import { core } from '@binas/staff-web/core';
import { useSaving } from '@binas/staff-web/data';
import { Went } from '@binas/staff-web/parts';
import { born, differs, from, listKinds } from './words';

/** Compares a name without any client, for example of somebody who sends money. */
export function CheckName() {
  const [f, set] = useState({ name: '', born_on: '', country: '' });
  const [found, setFound] = useState<Schemas['WatchAlike'][]>();
  const { busy, problem, at, ...saving } = useSaving();
  const check = async () => {
    const body = { name: f.name, born_on: f.born_on || undefined, country: f.country || undefined };
    let got: Schemas['WatchAlike'][] | undefined;
    if (await saving.save(body, async () => {
      const a = await core.POST('/watch-names/check', { body });
      got = a.data?.items;
      return a;
    })) setFound(got);
  };
  const change = (next: Partial<typeof f>) => { set({ ...f, ...next }); setFound(undefined); };
  return (
    <>
      <form noValidate onSubmit={(e) => { e.preventDefault(); if (!busy) void check(); }}>
        <Card title="Compare one name with all lists">
          <Fields>
            <TextField label="Name" required maxLength={200} value={f.name} onChange={(e) => change({ name: e.target.value })} problem={at('name')} hint="In Latin letters" />
            <TextField label="Birth date" type="date" value={f.born_on} onChange={(e) => change({ born_on: e.target.value })} problem={at('born_on')} />
            <SelectField label="Country" value={f.country} onChange={(e) => change({ country: e.target.value })} problem={at('country')} options={[{ value: '', name: 'Not known' }, ...countries()]} />
          </Fields>
          {problem && !['name', 'born_on', 'country'].includes(problem.field ?? '') && <Went saving={{ busy, problem, at, ...saving }} />}
          <div className="row"><Button look="main" type="submit" disabled={busy}>{busy ? 'Comparing' : 'Check'}</Button></div>
        </Card>
      </form>
      {found && (found.length ? (
        <Table label="Names alike" rows={found} rowKey={(a) => `${a.list.id} ${a.name.number} ${a.name.names[0]}`} columns={[
          { name: 'On the list', cell: (a) => <>{a.name.names[0]}{a.name.note && <div className="soft">{a.name.note}</div>}</> },
          { name: 'List', cell: (a) => <>{a.list.name}<div className="soft">{listKinds[a.list_kind][0]}</div></> },
          { name: 'Born', cell: (a) => born(a.name) },
          { name: 'Country', cell: (a) => from(a.name) },
          { name: 'Alike', right: true, cell: (a) => `${a.percent}%` },
          { name: 'What differs', cell: (a) => a.differs.map((d) => differs[d]).join(', ') || 'Nothing' },
        ]} />
      ) : <Note tone="good">No list has a name like this one.</Note>)}
    </>
  );
}
