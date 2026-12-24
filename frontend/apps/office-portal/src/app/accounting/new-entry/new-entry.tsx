'use client';

import { PageHead } from '@binas/ui-web';
import { EntryForm } from '../../../shared/entry-form';
import { useChart } from '@binas/staff-web/ledger';
import { Loaded } from '@binas/staff-web/parts';

export function NewEntry() {
  const chart = useChart();
  return (
    <>
      <PageHead title="New journal entry" crumb="Journal" />
      <Loaded from={chart}>{({ items }) => <EntryForm accounts={items} />}</Loaded>
    </>
  );
}
