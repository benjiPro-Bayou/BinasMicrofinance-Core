'use client';

import Link from 'next/link';
import { Note, Table } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { core } from '@binas/staff-web/core';
import { useLoad } from '@binas/staff-web/data';
import { fullTime } from '@binas/staff-web/parts';

/** The first of the last 90 days. */
const since = () => new Date(Date.now() - 89 * 86_400_000).toISOString().slice(0, 10);

export function Activity({ secrets }: { secrets?: Schemas['Secret'][] }) {
  const lines = useLoad('activity', async (signal) => {
    const both = await Promise.all(['secrets.secret', 'secrets.key'].map((record) => core.GET('/audit-trail', { params: { query: { record, from: since(), limit: 50 } }, signal })));
    const wrong = both.find((b) => b.error !== undefined);
    if (wrong) return { error: wrong.error };
    return { data: both.flatMap((b) => b.data!.items).sort((a, b) => b.at.localeCompare(a.at)) };
  });
  const text = (name?: string) => secrets?.find((s) => s.name === name)?.text ?? name;
  return (
    <>
      <Table label="Activity" rows={lines.data} rowKey={(l) => l.id} problem={lines.problem?.text} empty="Nothing was changed in the last 90 days." columns={[
        { name: 'Time', cell: (l) => <Link href={`/administration/audit-trail/${l.id}`}>{fullTime(l.at)}</Link> },
        { name: 'Who', cell: (l) => l.by },
        { name: 'Action', cell: (l) => l.action_text },
        { name: 'Secret or key', cell: (l) => text(l.name) },
      ]} />
      <Note>These are the changes of the last 90 days. Every time a program reads a secret, the vault writes it into a log of its own. That log is on another machine, where this system cannot change it.</Note>
    </>
  );
}
