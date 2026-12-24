'use client';

import { Button, Card, Chip, Details, Note, PageHead, Table, Tabs } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { core } from '@binas/staff-web/core';
import { useLoad, useSaving } from '@binas/staff-web/data';
import { Went, fullDay, Loaded } from '@binas/staff-web/parts';

export function Configuration() {
  const list = useLoad('settings', (signal) => core.GET('/settings', { signal }));
  const system = useLoad('system', (signal) => core.GET('/system', { signal }));
  const saving = useSaving('organisation.setting.save');
  const turn = async (s: Schemas['Setting']) => {
    const body = { version: s.version, on: !s.on };
    await saving.save({ name: s.name, ...body }, (header) => core.PUT('/settings/{setting}', { params: { path: { setting: s.name }, header }, body }));
    list.again();
  };
  return (
    <>
      <PageHead title="Configuration" crumb="All system" />
      <Tabs label="Configuration" items={[
        { name: 'Switches', content: <>
          <Went saving={saving} />
          <Table label="Switches" rows={list.data?.items} rowKey={(s) => s.name} problem={list.problem?.text} columns={[
            { name: 'Setting', cell: (s) => s.text },
            { name: 'Value', cell: (s) => s.on ? <Chip tone="good">On</Chip> : <Chip tone="off">Off</Chip> },
            { name: '', cell: (s) => s.fixed ? 'Always on' : <Button disabled={saving.busy} aria-label={`Turn ${s.on ? 'off' : 'on'}: ${s.text}`} onClick={() => void turn(s)}>Turn {s.on ? 'off' : 'on'}</Button> },
          ]} />
        </> },
        { name: 'Business date', content: (
          <Loaded from={system}>
            {(s) => <Card title="Business date"><Details items={[['Today in the books', fullDay(s.business_date)]]} /><p>The day end moves this date in the night, one day at a time. Nobody can change it by hand.</p></Card>}
          </Loaded>
        ) },
      ]} />
    </>
  );
}
