'use client';

import Link from 'next/link';
import { ButtonLink, Chip, Note, PageHead, Table } from '@binas/ui-web';
import { core } from '@binas/staff-web/core';
import { useLoad } from '@binas/staff-web/data';
import { Can } from '@binas/staff-web/me';

export function Countries() {
  const list = useLoad('countries', (signal) => core.GET('/countries', { signal }));
  return (
    <>
      <PageHead title="Countries" crumb="Organization"><Can make="organisation.country.save"><ButtonLink look="main" href="/administration/countries/new">Add country</ButtonLink></Can></PageHead>
      <Note>Each country keeps its own rules. An office takes the rules of its country, so one system can serve several countries.</Note>
      <Table label="Countries" rows={list.data?.items} rowKey={(c) => c.code} problem={list.problem?.text} columns={[
        { name: 'Country', cell: (c) => <Link href={`/administration/countries/${c.code}`}>{c.name}</Link> },
        { name: 'Base currency', cell: (c) => c.base_currency },
        { name: 'Offices', right: true, cell: (c) => c.offices },
        { name: 'Languages', cell: (c) => c.rules.languages.map((l) => l.name).join(', ') },
        { name: 'Status', cell: (c) => c.status === 'active' ? <Chip tone="good">Active</Chip> : <Chip tone="wait">Draft</Chip> },
      ]} />
    </>
  );
}
