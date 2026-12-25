'use client';

import { ButtonLink, Note, PageHead, Table } from '@binas/ui-web';
import { amount } from '@binas/staff-web/amounts';
import { useRights } from '@binas/staff-web/me';
import { useOffice, useOfficers } from '../../../shared/cash/data';
import { OfficeTools } from '../../../shared/cash/lists';

/** Who looks after how many clients of a branch. */
export function LoanOfficers() {
  const { office, choose } = useOffice();
  const { makes } = useRights();
  const list = useOfficers(office?.id);
  const sum = (of: 'clients' | 'groups' | 'pending' | 'applications') => String(list.data?.items.reduce((n, o) => n + o[of], 0) ?? '');
  const nobody = list.data?.items.find((o) => !o.staff);
  return (
    <>
      <PageHead title="Loan officers" crumb={office?.name} />
      <OfficeTools office={office} choose={choose} />
      {!!nobody && nobody.clients + nobody.groups + nobody.pending > 0 && <Note tone="wait">Nobody looks after some clients. Give them to a loan officer.</Note>}
      <Table label="Loan officers" rows={list.data?.items.filter((o) => o.staff || o.clients + o.groups + o.centers + o.pending > 0)} rowKey={(o) => o.staff?.id ?? 'nobody'} problem={list.problem?.text} empty="No loan officer works here yet."
        total={['Total', sum('clients'), sum('groups'), sum('pending'), sum('applications'), '', '', '', '']} columns={[
          { name: 'Officer', cell: (o) => o.staff?.name ?? 'Nobody' },
          { name: 'Clients', right: true, cell: (o) => o.clients },
          { name: 'Groups', right: true, cell: (o) => o.groups },
          { name: 'Not active yet', right: true, cell: (o) => o.pending },
          { name: 'Loan applications', right: true, cell: (o) => o.applications },
          { name: 'Loans', right: true, cell: (o) => o.loans?.loans },
          { name: 'Balance', right: true, cell: (o) => o.loans && amount(o.loans.balance) },
          { name: 'At risk', right: true, cell: (o) => o.loans && `${o.loans.share}%` },
          { name: '', cell: (o) => makes('clients.officer.change') && o.clients + o.groups + o.centers + o.pending > 0 && <ButtonLink href={`/branch-manager/move-clients?from=${o.staff?.id ?? 'nobody'}`}>Move clients</ButtonLink> },
        ]} />
    </>
  );
}
