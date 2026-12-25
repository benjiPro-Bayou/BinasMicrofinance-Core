'use client';

import { useState } from 'react';
import { Button, Figures, Note, PageHead, Tabs } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { amount } from '@binas/staff-web/amounts';
import { core } from '@binas/staff-web/core';
import { useLoad } from '@binas/staff-web/data';
import { ExceptionForm, OfficeLimitForm, SpecialForm } from '@binas/staff-web/limits/forms';
import { ClientBlocks, Exceptions, OfficeLimits, SpecialLimits, StoppedPayments } from '@binas/staff-web/limits/lists';
import { useRights } from '@binas/staff-web/me';
import { useOffice } from '../../../shared/cash/data';
import { OfficeTools } from '../../../shared/cash/lists';

type Limit = Schemas['OfficeLimit'];
type Named = Schemas['Named'];

/** The limits and blocks that touch one branch, and what its manager may ask for. */
export function LimitsAndBlocks() {
  const { office, choose } = useOffice();
  return (
    <>
      <PageHead title="Limits and blocks" crumb={office?.name} />
      <OfficeTools office={office} choose={choose} />
      {office && <OfBranch key={office.id} office={office} />}
    </>
  );
}

/** The strictest of the limits for one thing, by the amounts as they are written. */
function strictest(limits: Limit[], what: 'each' | 'client_day'): [string, string] {
  const [first] = limits.filter((l) => l[what]).sort((a, b) => { const [x, y] = [BigInt(a[what]!.replace('.', '')), BigInt(b[what]!.replace('.', ''))]; return x < y ? -1 : x > y ? 1 : 0; });
  return first ? [amount(first[what]!), `${first.temporary ? 'Temporary, from' : 'From'} ${first.offices.map((o) => o.name).join(', ')}`] : ['No limit', 'The National Bank and the client level still count'];
}

function OfBranch({ office }: { office: Named }) {
  const { sees, makes } = useRights();
  const now = useLoad(`now at ${office.id}`, async (signal) => {
    const query = { below: office.id, state: 'active' as const, limit: 50 };
    const [limits, blocks] = await Promise.all([core.GET('/office-limits', { params: { query }, signal }), core.GET('/client-blocks', { params: { query }, signal })]);
    return { data: limits.data && blocks.data && { limits: limits.data.items, blocks: blocks.data.items }, error: limits.error ?? blocks.error };
  });
  const each = now.data && strictest(now.data.limits, 'each');
  const day = now.data && strictest(now.data.limits, 'client_day');
  return (
    <>
      <Figures items={[
        { name: 'One payment', value: each?.[0] ?? '', note: each?.[1] }, { name: 'One client, one day', value: day?.[0] ?? '', note: day?.[1] },
        { name: 'Client blocks', value: now.data ? String(now.data.blocks.length) : '', note: now.data?.blocks.length ? undefined : `None in ${office.name}` },
      ]} />
      <Tabs label="Limits and blocks" items={[
        { name: 'Limits of my branch', content: <><OfficeLimits branch={office.id} />{makes('limits.limit.save') && <Ask name="Ask for a stricter limit">{(close) => <OfficeLimitForm branch={office} close={close} done={close} />}</Ask>}</> },
        ...(sees('limits.exception.view') ? [{ name: 'Exceptions', content: <>{makes('limits.exception.save') && <Ask name="Ask for an exception">{(close) => <ExceptionForm close={close} done={close} />}</Ask>}<Exceptions branch={office.id} /></> }] : []),
        ...(sees('limits.special.view') ? [{ name: 'Special limits', content: <><Note>For clients with a permit of the National Bank, for example high tax payers. Keep enough cash in the vault on the days when such a client comes.</Note>{makes('limits.special.save') && <Ask name="Ask for a special limit">{(close) => <SpecialForm close={close} done={close} />}</Ask>}<SpecialLimits branch={office.id} /></> }] : []),
        { name: 'Stopped', content: <StoppedPayments branch={office.id} /> },
        ...(sees('limits.block.view') ? [{ name: 'Client blocks', content: <ClientBlocks branch={office.id} /> }] : []),
      ]} />
    </>
  );
}

function Ask({ name, children }: { name: string; children: (close: () => void) => React.ReactNode }) {
  const [open, setOpen] = useState(false);
  return open ? children(() => setOpen(false)) : <div className="row"><Button look="main" onClick={() => setOpen(true)}>{name}</Button></div>;
}
