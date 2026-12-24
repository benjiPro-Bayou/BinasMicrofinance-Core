'use client';

import Link from 'next/link';
import { useState } from 'react';
import { Button, Card, Chip, Note, PageHead, Table } from '@binas/ui-web';
import { core } from '@binas/staff-web/core';
import { problemOf } from '@binas/staff-web/problems';
import { placeOfKind } from '@binas/staff-web/settings/kinds';
import { SettingList } from '../../../shared/settings/setting';

const path = { kind: 'calculation_rule' };
type Run = { id: string; name: string; matched: string; difference: string; good: boolean };

/** The rules, and a button that works out all their known results again, for example after a new version of the program. */
export function Calculation() {
  const [runs, setRuns] = useState<Run[]>();
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState<string>();
  const runAll = async () => {
    setBusy(true);
    setProblem(undefined);
    try {
      const { data, error } = await core.GET('/prices/{kind}', { params: { path } });
      if (!data) throw error;
      const active = data.items.filter((i) => i.status === 'active' && i.tested);
      setRuns(await Promise.all(active.map(async (i): Promise<Run> => {
        const a = await core.POST('/prices/{kind}/try', { params: { path }, body: { content: i.content, sample: i.tested!.sample } });
        const of = (name: string) => a.data?.facts.find((f) => f.name === name)?.value ?? '';
        const [right, all] = of('Results that match').split(' of ');
        return { id: i.id, name: i.name, matched: a.data ? of('Results that match') : problemOf(a.error).text, difference: of('Largest difference'), good: !!all && right === all };
      })));
    } catch (e) { setProblem(problemOf(e).text); }
    setBusy(false);
  };
  return (
    <>
      <PageHead title="Calculation rules" crumb="Products"><Button disabled={busy} onClick={() => void runAll()}>{busy ? 'Working them out' : 'Run all tests'}</Button></PageHead>
      <div aria-live="polite">
        {problem && <Note tone="bad">{problem}</Note>}
        {runs && (
          <Card title="All tests">
            <Table label="All tests" rows={runs} rowKey={(r) => r.id} empty="No rule is active yet." columns={[
              { name: 'Rule', cell: (r) => <Link href={`${placeOfKind(path.kind)}/${r.id}`}>{r.name}</Link> },
              { name: 'Results that match', cell: (r) => r.matched },
              { name: 'Largest difference', right: true, cell: (r) => r.difference },
              { name: 'Result', cell: (r) => <Chip tone={r.good ? 'good' : 'bad'}>{r.good ? 'Matched' : 'Not matched'}</Chip> },
            ]} />
          </Card>
        )}
      </div>
      <SettingList kind={path.kind} />
    </>
  );
}
