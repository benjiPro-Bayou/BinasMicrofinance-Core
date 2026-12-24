'use client';

import Link from 'next/link';
import { Chip, Note, PageHead, Table } from '@binas/ui-web';
import { core } from '@binas/staff-web/core';
import { useCorrecting } from '@binas/staff-web/correcting';
import { useLoad } from '@binas/staff-web/data';
import { checks, kinds, partsText } from '../../../shared/numbers';
import { fullDay } from '@binas/staff-web/parts';

export function AccountNumbers() {
  const list = useLoad('number-formats', (signal) => core.GET('/number-formats', { signal }));
  const correcting = useCorrecting();
  return (
    <>
      <PageHead title="Account numbers" crumb="Partners" />
      {correcting?.action === 'numbers.format.save' && <Note tone="wait">Open the kind of number that you want to correct. What you sent is filled in there.</Note>}
      <Table label="Account numbers" rows={list.data?.items} rowKey={(k) => k.kind} problem={list.problem?.text} columns={[
        { name: 'For', cell: (k) => <Link href={`/administration/account-numbers/${k.kind}`}>{kinds[k.kind]}</Link> },
        { name: 'Length', cell: (k) => k.now?.format.length ?? 'None yet' },
        { name: 'Parts', cell: (k) => k.now && partsText(k.now.format.parts) },
        { name: 'Example', cell: (k) => <span className="num">{k.now?.shown}</span> },
        { name: 'Check digit', cell: (k) => k.now && checks[k.now.format.check] },
        { name: 'Used since', cell: (k) => k.now && fullDay(k.now.format.starts_on) },
        { name: 'Numbers left', right: true, cell: (k) => k.room && (k.room.few ? <Chip tone="wait">Only {k.room.left.toLocaleString('en')}</Chip> : k.room.left.toLocaleString('en')) },
      ]} />
      <Note>A new format is used only for new accounts. All others keep their number, and a number is never used twice.</Note>
    </>
  );
}
