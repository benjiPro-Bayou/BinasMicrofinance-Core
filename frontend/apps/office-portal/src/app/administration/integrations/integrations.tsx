'use client';

import Link from 'next/link';
import { useState } from 'react';
import { ButtonLink, Note, PageHead, SearchBox, SelectField, Table, Tools } from '@binas/ui-web';
import { core } from '@binas/staff-web/core';
import { useLoad } from '@binas/staff-web/data';
import { useRights } from '@binas/staff-web/me';
import { directions, home, named, settlements, StateChip, types, type Partner } from './words';

/** All partners. They are a few dozen at most, so the page has them all and searches by itself. */
export function Integrations() {
  const { makes, sees } = useRights();
  const [text, setText] = useState('');
  const [type, setType] = useState<Partner['type'] | ''>('');
  const list = useLoad('partners', (signal) => core.GET('/partners', { signal }));
  const words = text.trim().toLowerCase();
  const rows = list.data?.items.filter((p) => (!type || p.type === type) && `${p.code} ${p.name}`.toLowerCase().includes(words));
  return (
    <>
      <PageHead title="Partner integrations" crumb="Partners">
        {makes('partners.partner.save') && <ButtonLink look="main" href={`${home}/new`}>Add a partner</ButtonLink>}
        {sees('partners.bank.view') && <ButtonLink href={`${home}/banks`}>Bank list</ButtonLink>}
        {sees('partners.choice.view') && <ButtonLink href={`${home}/partner-choice`}>Partner choice</ButtonLink>}
      </PageHead>
      <Note>A partner takes real payments only after its tests have passed and a second person has approved the start.</Note>
      <Tools>
        <SearchBox label="Partner name or code" value={text} onChange={setText} />
        <SelectField hideLabel label="Type" value={type} onChange={(e) => setType(e.target.value as typeof type)} options={[{ value: '', name: 'All types' }, ...named(types)]} />
      </Tools>
      <Table label="Partners" rows={rows} rowKey={(p) => p.id} problem={list.problem?.text} empty={words || type ? 'None fits this search.' : 'No partner yet.'} columns={[
        { name: 'Partner', cell: (p) => <Link href={`${home}/${p.id}`}>{p.name}</Link> },
        { name: 'Code', cell: (p) => p.code },
        { name: 'Type', cell: (p) => types[p.type] },
        { name: 'Direction', cell: (p) => (p.direction ? directions[p.direction] : 'Not set') },
        { name: 'Money out settles by', cell: (p) => (p.out ? settlements[p.out] : 'Not set') },
        { name: 'Status', cell: (p) => <><StateChip of={p} />{p.waits && <small> Request {p.waits.number} waits</small>}</> },
      ]} />
      <p className="soft">Debit only: money can only leave the account of the client. Credit only: money can only enter it.</p>
    </>
  );
}
