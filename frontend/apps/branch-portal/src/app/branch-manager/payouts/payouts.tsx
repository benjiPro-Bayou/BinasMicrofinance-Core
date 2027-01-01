'use client';

import { Note, Table } from '@binas/ui-web';
import { amount } from '@binas/staff-web/amounts';
import { core } from '@binas/staff-web/core';
import { useLoad, usePages } from '@binas/staff-web/data';
import { useRights } from '@binas/staff-web/me';
import { KindToCheck } from '@binas/staff-web/pages/to-check';
import { fullDay, NewestFirst } from '@binas/staff-web/parts';
import { PortalLink } from '@binas/staff-web/portal';

/** Payouts that wait for a second person, and approved loans that nobody has asked to pay out yet. */
export function Payouts() {
  const { sees } = useRights();
  return <KindToCheck kind="payouts" title="Loans to pay out" more={sees('loans.application.view') ? [{ name: 'Ready to pay out', content: <Ready /> }] : []} />;
}

function Ready() {
  const pages = usePages('ready');
  const list = useLoad(`ready ${pages.cursor}`, (signal) => core.GET('/loan-applications', { params: { query: { stage: 'ready', limit: 25, cursor: pages.cursor } }, signal }));
  return (
    <>
      <Note>The client accepted these loans. Somebody else than the one who asked for the approval asks for the payout, and the checks run again before the money goes out.</Note>
      <Table label="Ready to pay out" rows={list.data?.items} rowKey={(a) => a.id} problem={list.problem?.text} empty="No approved loan waits for its payout." columns={[
        { name: 'Application', cell: (a) => <PortalLink href={`/back-office/loan-applications/${a.id}`}>{a.number}</PortalLink> },
        { name: 'Client', cell: (a) => a.client.name },
        { name: 'Product', cell: (a) => a.product.name },
        { name: 'Amount', right: true, cell: (a) => <>{amount(a.amount)}<br /><span className="soft">{a.currency}</span></> },
        { name: 'Accepted on', cell: (a) => fullDay(a.stage_since) },
        { name: 'Loan officer', cell: (a) => a.officer.name },
        { name: 'Office', cell: (a) => a.office.name },
      ]} />
      {list.data && <NewestFirst pages={pages} next={list.data.next} />}
    </>
  );
}
