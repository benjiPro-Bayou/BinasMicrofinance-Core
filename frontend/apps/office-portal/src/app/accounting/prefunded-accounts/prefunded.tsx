'use client';

import Link from 'next/link';
import { Note, PageHead, Table } from '@binas/ui-web';
import { core } from '@binas/staff-web/core';
import { useLoad } from '@binas/staff-web/data';
import { settlements, StateChip } from '../../administration/integrations/words';
import { Levels } from './[id]/one-pot';

export function Prefunded() {
  const list = useLoad('partners', (signal) => core.GET('/partners', { signal }));
  return (
    <>
      <PageHead title="Prefunded accounts" crumb="Settlement" />
      <Note>Money that lies with a partner before clients send anything, and money that is not settled yet. A payment goes out only when its money is there.</Note>
      <Table label="Partners" rows={list.data?.items.filter((p) => p.out)} rowKey={(p) => p.id} problem={list.problem?.text} empty="No partner has settings yet." columns={[
        { name: 'Partner', cell: (p) => <Link href={`/accounting/prefunded-accounts/${p.id}`}>{p.name}</Link> },
        { name: 'Money out settles by', cell: (p) => settlements[p.out!] },
        { name: 'Money', cell: (p) => <Levels id={p.id} /> },
        { name: 'Status', cell: (p) => <StateChip of={p} /> },
      ]} />
    </>
  );
}
