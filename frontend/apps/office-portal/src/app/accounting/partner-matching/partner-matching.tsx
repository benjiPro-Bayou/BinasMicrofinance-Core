'use client';

import Link from 'next/link';
import { useState } from 'react';
import { Button, ButtonLink, Chip, Note, PageHead, Table } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { core } from '@binas/staff-web/core';
import { correctedHere } from '@binas/staff-web/correcting';
import { useLoad } from '@binas/staff-web/data';
import { useRights } from '@binas/staff-web/me';
import { fullDay } from '@binas/staff-web/parts';
import { some } from '@binas/staff-web/requests';
import { SourceForm, kinds, save } from './source-form';

export type Source = Schemas['MatchingSource'];
export const home = '/accounting/partner-matching';
export const loading = '/administration/all-organization/bulk-import/bank_statement';

export const StateOf = ({ of: s }: { of: Source }) => (
  s.status === 'closed' ? <Chip tone="off">Closed</Chip> : s.late ? <Chip tone="bad">{s.late} late</Chip> : s.open_statement + s.open_books ? <Chip tone="wait">Open lines</Chip> : <Chip tone="good">All matched</Chip>
);

/** Accounts at banks, mobile money companies and payment switches, with what does not match yet. */
export function PartnerMatching() {
  const { makes } = useRights();
  const [fresh, setFresh] = useState(() => correctedHere()?.action === save);
  const list = useLoad('sources', (signal) => core.GET('/matching/sources', { signal }));
  return (
    <>
      <PageHead title="Partner matching" crumb="Settlement">
        {makes('matching.line.save') && <ButtonLink href={loading}>Load a statement</ButtonLink>}
        {makes(save) && !fresh && <Button look="main" onClick={() => setFresh(true)}>Add an account</Button>}
      </PageHead>
      <Note>The statement of each bank or company lies beside the books. What fits is matched at every day end. Every other line has somebody who looks after it and a last day.</Note>
      {fresh && <SourceForm cancel={() => setFresh(false)} done={() => { setFresh(false); list.again(); }} />}
      <Table label="Accounts at banks and companies" rows={list.data?.items} rowKey={(s) => s.id} problem={list.problem?.text} empty="No account yet. Add the first one, then load its statement." columns={[
        { name: 'Name', cell: (s) => <Link href={`${home}/${s.id}`}>{s.name}</Link> },
        { name: 'Kind', cell: (s) => kinds[s.kind] },
        { name: 'Account in the ledger', cell: (s) => `${s.account.name}, ${s.currency}` },
        { name: 'Statement until', cell: (s) => (s.last_statement ? fullDay(s.last_statement) : 'None yet') },
        { name: 'Only on the statement', right: true, cell: (s) => String(s.open_statement) },
        { name: 'Only in the books', right: true, cell: (s) => String(s.open_books) },
        { name: 'The oldest waits', cell: (s) => (s.open_statement + s.open_books ? some(s.oldest, 'day') : 'None') },
        { name: 'State', cell: (s) => <StateOf of={s} /> },
      ]} />
    </>
  );
}
