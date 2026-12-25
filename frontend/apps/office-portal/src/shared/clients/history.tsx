'use client';

import { Card, Table } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { Changes } from '@binas/staff-web/changes';
import { core } from '@binas/staff-web/core';
import { useLoad, usePages } from '@binas/staff-web/data';
import { fullDay, fullTime, Loaded, NewestFirst } from '@binas/staff-web/parts';

/** A new client comes with papers, and each of them has its own entry. */
const nameOf = ({ action_text, values }: Schemas['ClientEvent']) => { const paper = values.find((v) => v.field === 'paper')?.new; return paper ? `${action_text}, ${paper}` : action_text; };

/** What happened to a client, a group or a center, and who looked after it. */
export function History({ id, periods }: { id: string; periods: Schemas['ClientPeriod'][] }) {
  const pages = usePages(id);
  const list = useLoad(`history ${id} ${pages.cursor}`, (signal) => core.GET('/clients/{id}/history', { params: { path: { id }, query: { cursor: pages.cursor, limit: 25 } }, signal }));
  return (
    <>
      <Loaded from={list}>{({ items, next }) => (
        <Card title="What happened">
          <ul className="notices">{items.map((e) => (
            <li key={e.id}>
              <details>
                <summary><strong>{nameOf(e)}</strong> <span className="soft">{e.by}, {fullTime(e.at)}</span></summary>
                <Changes label={`${nameOf(e)}, ${fullTime(e.at)}`} values={e.values} empty="No values." />
              </details>
            </li>
          ))}</ul>
          {(next || pages.previous) && <NewestFirst pages={pages} next={next} />}
        </Card>
      )}</Loaded>
      <Table label="Offices and staff" rows={periods.map((p, n) => ({ ...p, n }))} rowKey={(p) => String(p.n)} columns={[
        { name: 'What', cell: (p) => (p.what === 'office' ? 'Office' : 'Looked after by') },
        { name: 'Name', cell: (p) => p.name ?? 'Nobody' },
        { name: 'From', cell: (p) => fullDay(p.from) },
        { name: 'Until', cell: (p) => (p.until ? fullDay(p.until) : 'Today') },
      ]} />
    </>
  );
}
