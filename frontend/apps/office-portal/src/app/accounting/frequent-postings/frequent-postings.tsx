'use client';

import { useState } from 'react';
import { ButtonLink, Card, Fields, Note, PageHead, SelectField } from '@binas/ui-web';
import { core } from '@binas/staff-web/core';
import { useLoad } from '@binas/staff-web/data';
import { EntryForm } from '../../../shared/entry-form';
import { useChart } from '@binas/staff-web/ledger';
import { useRights } from '@binas/staff-web/me';
import { Loaded } from '@binas/staff-web/parts';

export function FrequentPostings() {
  const { makes } = useRights();
  const chart = useChart();
  const rules = useLoad('rules', (signal) => core.GET('/ledger/rules', { signal }));
  const [id, setId] = useState('');
  return (
    <>
      <PageHead title="Frequent postings" crumb="Journal"><ButtonLink href="/accounting/accounting-rules">{makes('ledger.rule.save') ? 'Manage rules' : 'See rules'}</ButtonLink></PageHead>
      <Loaded from={rules}>{({ items }) => {
        const active = items.filter((r) => r.status === 'active');
        const rule = active.find((r) => r.id === id);
        if (active.length === 0) return <Note>There is no accounting rule yet. A rule keeps the accounts of a posting that comes again and again, so only the amount is left to fill in.</Note>;
        return (
          <>
            <Card>
              <Fields><SelectField label="Accounting rule" required value={id} onChange={(e) => setId(e.target.value)} hint={rule?.office && `Only for ${rule.office.name} and below`}
                options={[{ value: '', name: 'Choose a rule' }, ...active.map((r) => ({ value: r.id, name: r.name }))]} /></Fields>
            </Card>
            {rule && <Loaded from={chart}>{({ items: accounts }) => <EntryForm key={rule.id} accounts={accounts} rule={rule} />}</Loaded>}
          </>
        );
      }}</Loaded>
    </>
  );
}
