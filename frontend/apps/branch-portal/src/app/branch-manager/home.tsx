'use client';

import { useState } from 'react';
import { Button, ButtonLink, Figures, Note, PageHead, Table } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { amount } from '@binas/staff-web/amounts';
import { core } from '@binas/staff-web/core';
import { useFresh, useLoad } from '@binas/staff-web/data';
import { useMe, useRights } from '@binas/staff-web/me';
import { ReportTiles } from '@binas/staff-web/reports';
import { some, waitingFor } from '@binas/staff-web/requests';

const requests = '/branch-manager/to-check';

/** The first page of a manager: what waits, the numbers of the branch, or of each branch of a district, and the reports that stand on a first page. The core gives only the own offices. */
export function Home() {
  const { me } = useMe();
  const { sees } = useRights();
  const { data: n, problem, again } = useLoad('numbers', (signal) => core.GET('/requests/numbers', { signal }));
  useFresh(again);
  const many = (x?: number) => (x === undefined ? '…' : x >= 100 ? '100 or more' : String(x));
  return (
    <>
      <PageHead title="Overview" crumb={me?.office.name}>
        <ButtonLink look="main" href={requests}>To check</ButtonLink>
        {sees('reports.report.view') && <ButtonLink href="/branch-manager/reports">Reports</ButtonLink>}
      </PageHead>
      {problem ? <Note tone="bad">{problem.text}</Note> : (
        <>
          <h2>Waiting</h2>
          <Figures items={[
            { name: 'For you', value: many(n?.to_check), note: n?.oldest ? `Oldest: ${waitingFor(n.oldest)}` : 'Made by others', href: requests },
            ...(sees('clients.client.view') ? [{ name: 'About clients', value: many(n?.clients), href: '/branch-manager/clients' }] : []),
            ...(sees('loans.application.view') ? [{ name: 'About loans', value: many(n?.loans), href: '/branch-manager/loans' }] : []),
            ...(sees('loans.account.view') ? [{ name: 'Loans to pay out', value: many(n?.payouts), href: '/branch-manager/payouts' }, { name: 'New terms and losses', value: many(n?.terms), href: '/branch-manager/new-terms' }] : []),
            ...(n?.committee ? [{ name: 'Votes of the committee', value: many(n.committee), href: '/branch-manager/committee' }] : []),
            { name: 'My requests', value: n ? String(n.waiting + n.sent_back) : '…', note: n?.sent_back ? `${n.sent_back} sent back` : 'Waiting or sent back', href: requests },
          ]} />
        </>
      )}
      {sees('clients.officer.view') && <Branches />}
      {sees('reports.report.view') && <ReportTiles fits={() => true} />}
    </>
  );
}

function Branches() {
  const { sees } = useRights();
  const { data, problem, again } = useLoad('branches', (signal) => core.GET('/branches/overview', { signal }));
  useFresh(again);
  if (problem) return <Note tone="bad">{problem.text}</Note>;
  const [first, ...others] = data?.items ?? [];
  if (data && !first) return <Note>There is no branch in your offices yet.</Note>;
  const n = data?.total;
  const place = (path: string, right: string) => (sees(right) ? `/branch-manager/${path}` : undefined);
  return (
    <>
      <h2>{!data ? 'My branches' : others.length ? `My ${data.offices} branches` : first?.office.name}</h2>
      <Figures items={[
        { name: 'Clients', value: n ? String(n.clients) : '…', note: n && `${some(n.groups, 'group')}, ${n.pending} not active yet`, href: place('loan-officers', 'clients.officer.view') },
        { name: 'Savings and deposits', value: n ? amount(n.savings) : '…', note: data?.currency },
        { name: 'Cash', value: n ? amount(n.cash) : '…', note: 'Vault and drawers', href: place('branch-cash', 'cash.vault.view') },
        { name: 'Loans', value: n ? amount(n.loans.balance) : '…', note: n && `${some(n.loans.loans, 'loan')}, ${some(n.applications, 'open application')}` },
        { name: 'Portfolio at risk', value: n ? `${n.loans.share}%` : '…', note: n && `${some(n.loans.late_loans, 'late loan')}, ${amount(n.loans.late_balance)}`, href: place('portfolio-at-risk', 'loans.account.view') },
      ]} />
      {data && others.length > 0 && <SideBySide of={data} />}
    </>
  );
}

/** So many branches at first, those where something waits before the others. */
const few = 10;
type Row = Schemas['BranchNumbers'];
function SideBySide({ of: { items, currency, offices, total: t } }: { of: Schemas['BranchOverview'] }) {
  const [all, setAll] = useState(items.length <= few * 2);
  const count = (name: string, of: 'clients' | 'pending' | 'applications') => ({ name, right: true, cell: (r: Row) => r.numbers[of] });
  return (
    <>
      <Table label="Branch by branch" rows={all ? items : items.slice(0, few)} rowKey={(r) => r.office.id} total={['All branches', t.clients, t.pending, amount(t.savings), amount(t.cash), t.applications, amount(t.loans.balance), `${t.loans.share}%`, t.waiting, '']} columns={[
        { name: 'Branch', cell: (r) => r.office.name }, count('Clients', 'clients'), count('Not active yet', 'pending'),
        { name: `Savings, ${currency}`, right: true, cell: (r) => amount(r.numbers.savings) },
        { name: 'Cash', right: true, cell: (r) => amount(r.numbers.cash) },
        count('Loan applications', 'applications'),
        { name: 'Loans', right: true, cell: (r) => amount(r.numbers.loans.balance) },
        { name: 'At risk', right: true, cell: (r) => `${r.numbers.loans.share}%` },
        { name: 'Waiting requests', right: true, cell: (r) => r.numbers.waiting },
        { name: 'Oldest', cell: (r) => r.numbers.oldest && waitingFor(r.numbers.oldest) },
      ]} />
      {!all && <div className="row"><Button onClick={() => setAll(true)}>{offices > items.length ? `Show ${items.length} branches` : `Show all ${offices} branches`}</Button></div>}
      <p className="soft">Branches where requests wait come first. When a manager is away, a request that waits too long comes to the district.</p>
    </>
  );
}
