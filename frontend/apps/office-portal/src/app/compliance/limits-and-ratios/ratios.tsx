'use client';

import Link from 'next/link';
import { useState } from 'react';
import { Button, ButtonLink, Chip, Figures, Note, PageHead, Table } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { amount } from '@binas/staff-web/amounts';
import { core } from '@binas/staff-web/core';
import { useFresh, useLoad } from '@binas/staff-web/data';
import { useRights } from '@binas/staff-web/me';
import { fullDay, Loaded, SentForApproval } from '@binas/staff-web/parts';
import { problemOf } from '@binas/staff-web/problems';
import { percent, ratiosHome, ratioStates, reportsHome, rule, type Figure } from '../authority';

export function Ratios() {
  const { makes, sees } = useRights();
  const list = useLoad('ratios', (signal) => core.GET('/authority/ratios', { signal }));
  useFresh(list.again);
  const [now, setNow] = useState<Figure[]>();
  const [problem, setProblem] = useState<string>();
  const [busy, setBusy] = useState(false);
  const work = async () => {
    setBusy(true);
    setProblem(undefined);
    const { data, error } = await core.GET('/authority/ratios/now');
    setBusy(false);
    if (data) setNow(data.items); else setProblem(problemOf(error).text);
  };
  return (
    <>
      <PageHead title="Limits and ratios">
        {sees('authority.report.view') && <ButtonLink href={reportsHome}>Reports for the authority</ButtonLink>}
        <Button disabled={busy} onClick={() => void work()}>{busy ? 'Working it out' : 'Work out now'}</Button>
        {makes('authority.ratio.save') && <ButtonLink look="main" href={`${ratiosHome}/new`}>New ratio</ButtonLink>}
      </PageHead>
      {problem && <Note tone="bad">{problem}</Note>}
      <Loaded from={list}>{({ items, currency }) => {
        const shown = items.map((r) => ({ ...r, figure: now ? now.find((f) => f.ratio_id === r.id) : r.last }));
        const active = shown.filter((r) => r.content.active);
        const count = (state: Schemas['RatioState']) => String(active.filter((r) => r.figure?.state === state).length);
        const day = active.map((r) => r.figure?.day).find(Boolean);
        return (
          <>
            <Figures items={[{ name: now ? 'Worked out for' : 'Last day end', value: day ? fullDay(day) : 'Not yet', note: now ? 'The day is still open' : undefined }, { name: 'Close to a limit', value: count('warning') }, { name: 'Past a limit', value: count('broken') }]} />
            <Table label="Ratios" rows={shown} rowKey={(r) => r.id} empty="No ratio is written down." columns={[
              { name: 'Ratio', cell: (r) => <Link href={`${ratiosHome}/${r.id}`}>{r.content.name}</Link> },
              { name: 'Rule', cell: (r) => rule(r.content) }, { name: 'Warning at', cell: (r) => percent(r.content.warning) },
              { name: `Upper part, ${currency}`, right: true, cell: (r) => r.figure && amount(r.figure.top) }, { name: `Lower part, ${currency}`, right: true, cell: (r) => r.figure && amount(r.figure.bottom) },
              { name: 'Ratio is', right: true, cell: (r) => r.figure && <strong className="num">{percent(r.figure.percent)}</strong> },
              { name: 'State', cell: (r) => (r.waits ? <SentForApproval of={r.waits} /> : !r.content.active ? <Chip tone="off">Off</Chip> : r.figure ? <Chip tone={ratioStates[r.figure.state][1]}>{ratioStates[r.figure.state][0]}</Chip> : <Chip tone="off">No figure yet</Chip>) },
            ]} />
          </>
        );
      }}</Loaded>
      <Note>The limits are samples. Compliance must set them to the rules of the National Bank that are valid today.</Note>
      <p className="soft">Every day end keeps the ratios from the ledger. People who can change them get a message when one gets worse. Only the currency of the institution counts.</p>
    </>
  );
}
