'use client';

import Link from 'next/link';
import { useState } from 'react';
import { ButtonLink, Chip, FindField, PageHead, SelectField, Table, Tools, type Choice } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { core } from '@binas/staff-web/core';
import { findOffices, useFresh, useLoad, usePages } from '@binas/staff-web/data';
import { useRights } from '@binas/staff-web/me';
import { fullDay, NewestFirst } from '@binas/staff-web/parts';
import { home, states } from './words';

type State = Schemas['DeathState'];

export function Deaths() {
  const { makes } = useRights();
  const [state, setState] = useState<State | ''>('open');
  const [office, setOffice] = useState<Choice>();
  const query = { state: state || undefined, below: office?.id, limit: 25 };
  const key = JSON.stringify(query);
  const pages = usePages(key);
  const list = useLoad(`${key}${pages.cursor}`, (signal) => core.GET('/deaths', { params: { query: { ...query, cursor: pages.cursor } }, signal }));
  useFresh(list.again);
  return (
    <>
      <PageHead title="Deaths" crumb="Clients">{makes('deaths.case.record') && <ButtonLink look="main" href={`${home}/new`}>A client died</ButtonLink>}</PageHead>
      <Tools>
        <SelectField hideLabel label="Which" value={state} onChange={(e) => setState(e.target.value as typeof state)} options={[...Object.entries(states).map(([value, [name]]) => ({ value, name })), { value: '', name: 'All' }]} />
        <FindField hideLabel label="Office" placeholder="All offices" value={office} onChange={setOffice} find={findOffices} />
      </Tools>
      <Table label="Clients who died" rows={list.data?.items} rowKey={(d) => d.id} problem={list.problem?.text} empty="Nobody is on this list." columns={[
        { name: 'Client', cell: (d) => <Link href={`${home}/${d.id}`}>{d.client.name}</Link> },
        { name: 'Died on', cell: (d) => fullDay(d.died_on) },
        { name: 'Office', cell: (d) => d.office.name },
        { name: 'State', cell: (d) => <Chip tone={states[d.state][1]}>{states[d.state][0]}</Chip> },
      ]} />
      {list.data && <NewestFirst pages={pages} next={list.data.next} />}
    </>
  );
}
