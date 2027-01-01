'use client';

import Link from 'next/link';
import { ButtonLink, Chip, Note, PageHead, Table } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { isNothing, money } from '@binas/staff-web/amounts';
import { core } from '@binas/staff-web/core';
import { useFresh, useLoad } from '@binas/staff-web/data';
import { Can } from '@binas/staff-web/me';
import { PaymentList } from '@binas/staff-web/outside/list';
import { pages } from '@binas/staff-web/outside/words';
import { fullDay } from '@binas/staff-web/parts';
import { FetchFile } from '../fetch-file';
import { home } from '../partner-settlement/partner-settlement';

const ways: Record<Schemas['BillerState']['arrives'], string> = { live: 'Asked live', file: 'File every day', none: 'Only a number and an amount', order: 'Orders of its mini app' };

/** Who gets money for bills, whether the file of the day is there, and what is open. */
export function Billers() {
  const list = useLoad('biller states', (signal) => core.GET('/biller-states', { signal }));
  useFresh(list.again);
  return (
    <>
      <PageHead title="Billers" crumb="Settlement"><Can make="payments.bill.save"><ButtonLink href="/administration/all-organization/bulk-import/bill_file">Load a bill file</ButtonLink></Can></PageHead>
      <Note>A bill file has all open bills of a biller. Only the bills of the last day on which a file came can be paid.</Note>
      <Table label="Billers" rows={list.data?.items} rowKey={(b) => b.partner.id} problem={list.problem?.text} empty="No partner takes bills yet. That is switched on in its settings." columns={[
        { name: 'Biller', cell: (b) => <><Link href={`${home}/${b.partner.id}`}>{b.partner.name}</Link>{b.state !== 'on' && <> <Chip tone="wait">Not working</Chip></>}</> },
        { name: 'Bills', cell: (b) => <>{ways[b.arrives]}{b.arrives === 'file' && <small>, {b.file_day ? `${b.file_bills} on ${fullDay(b.file_day)}` : 'none came yet'}</small>}{b.fetches && b.state === 'on' && <Can make="payments.bill.save"><div><FetchFile partner={b.partner.id} kind="bill_file" name={b.partner.name} /></div></Can>}</> },
        { name: 'Paid, not settled', right: true, cell: (b) => b.paid },
        { name: 'We keep', right: true, cell: (b) => money({ currency: b.currency, amount: b.commission }) },
        { name: 'Open now', cell: (b) => <>{isNothing(b.net) ? 'Nothing' : <>{b.we_pay ? 'We pay' : 'The biller pays'} <span className="num whole">{money({ currency: b.currency, amount: b.net })}</span></>}{b.differences > 0 && <> <Chip tone="bad">{b.differences} {b.differences === 1 ? 'difference' : 'differences'}</Chip></>}</> },
      ]} />
      <h2>Bills that were paid</h2>
      <PaymentList page={pages.payment} service="bill" />
    </>
  );
}
