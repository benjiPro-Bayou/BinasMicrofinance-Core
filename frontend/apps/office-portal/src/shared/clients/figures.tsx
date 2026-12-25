'use client';

import { Figures } from '@binas/ui-web';
import { core } from '@binas/staff-web/core';
import { useLoad } from '@binas/staff-web/data';

const home = '/back-office/clients';
const some = (count: number) => (count > 1000 ? 'Over 1,000' : count.toLocaleString('en'));

/** How many clients there are and what to do about them. Each number leads to its list. */
export function ClientFigures({ below }: { below?: string }) {
  const sum = useLoad(`sum ${below}`, (signal) => core.GET('/clients/summary', { params: { query: { below } }, signal })).data;
  if (!sum) return null;
  return (
    <Figures items={[
      { name: 'Active clients', value: sum.active.toLocaleString('en'), note: `${sum.joined.toLocaleString('en')} joined this month`, href: home },
      { name: 'Pending', value: sum.pending.toLocaleString('en'), note: 'Before the first account', href: `${home}?view=pending` },
      { name: 'To check again', value: some(sum.check_due), note: 'The day of the check has come', href: `${home}?view=check` },
      { name: 'Papers that end', value: some(sum.paper_due), note: 'Soon or already', href: `${home}?view=paper` },
      { name: 'Data missing', value: some(sum.data_due), note: 'Mostly from an old system', href: `${home}?view=data` },
    ]} />
  );
}
