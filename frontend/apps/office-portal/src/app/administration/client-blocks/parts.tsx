'use client';

import { Chip, Table } from '@binas/ui-web';
import { core } from '@binas/staff-web/core';
import { useLoad } from '@binas/staff-web/data';
import { clientCan, levels, type Level } from '@binas/staff-web/limits/words';

export const useBlockRules = () => useLoad('block rules', (signal) => core.GET('/block-rules', { signal }));

const names = Object.keys(levels) as Level[];
/** What clients can still do, for all levels or for one. */
export const ClientCan = ({ level }: { level?: Level }) => (
  <Table label="What the client can do" rows={clientCan} rowKey={([what]) => what} columns={[
    { name: 'What the client can do', cell: ([what]) => what },
    ...names.filter((n) => !level || n === level).map((n) => ({ name: levels[n], cell: ([, ...can]: (typeof clientCan)[number]) => <Chip tone={can[names.indexOf(n)] ? 'good' : 'bad'}>{can[names.indexOf(n)] ? 'Yes' : 'No'}</Chip> })),
  ]} />
);
