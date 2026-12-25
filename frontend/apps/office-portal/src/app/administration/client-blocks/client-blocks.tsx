'use client';

import { useState } from 'react';
import { ButtonLink, CheckField, Fields, Note, PageHead, SelectField, Tabs, TextField } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { core } from '@binas/staff-web/core';
import { corrected } from '@binas/staff-web/correcting';
import { useForm, useLoad, useSaving } from '@binas/staff-web/data';
import { ClientBlocks } from '@binas/staff-web/limits/lists';
import { levels, options } from '@binas/staff-web/limits/words';
import { Can } from '@binas/staff-web/me';
import { Form, Loaded } from '@binas/staff-web/parts';
import { ClientCan, useBlockRules } from './parts';

const at = '/administration/client-blocks';
const right = 'limits.rule.save';

export function ClientBlocksPage() {
  const [tab, setTab] = useState(() => (corrected(right) ? 1 : 0));
  return (
    <>
      <PageHead title="Client blocks"><Can make="limits.block.save"><ButtonLink look="main" href={`${at}/new`}>New block</ButtonLink></Can></PageHead>
      <Tabs label="Client blocks" open={tab} onOpen={setTab} items={[
        { name: 'Blocks', content: <ClientBlocks open={(b) => `${at}/${b.id}`} /> },
        { name: 'Levels of a block', content: <Levels /> },
      ]} />
    </>
  );
}

function Levels() {
  const rules = useBlockRules();
  return (
    <>
      <ClientCan />
      <Loaded from={rules}>{(r) => <Rules key={r.version} now={r} done={rules.again} />}</Loaded>
    </>
  );
}

function Rules({ now, done }: { now: Schemas['BlockRules']; done: () => void }) {
  const { f, set } = useForm({ level: now.level, most_days: String(now.most_days), urgent: now.urgent, urgent_hours: String(now.urgent_hours) }, right);
  const saving = useSaving();
  const { at } = saving;
  return (
    <Form title="Rules for blocks" right={right} saving={saving} fields={['most_days', 'urgent_hours']} onSave={async () => {
      const body = { version: now.version, level: f.level, most_days: Number(f.most_days), urgent: f.urgent, urgent_hours: Number(f.urgent_hours) };
      if (await saving.save({ rules: body }, (header) => core.PUT('/block-rules', { params: { header }, body }))) done();
    }}>
      <Fields>
        <SelectField label="Proposed for a new block" value={f.level} onChange={(e) => set('level', e.target.value as typeof f.level)} options={options(levels)} />
        <TextField label="Longest time in days" required type="number" min={1} max={90} value={f.most_days} onChange={(e) => set('most_days', e.target.value)} problem={at('most_days')} hint="More time needs a new approval" />
      </Fields>
      <CheckField label="One person at head office can start an urgent block" checked={f.urgent} onChange={(e) => set('urgent', e.target.checked)} />
      {f.urgent && <Fields><TextField label="It ends after so many hours" required type="number" min={1} max={24} value={f.urgent_hours} onChange={(e) => set('urgent_hours', e.target.value)} problem={at('urgent_hours')} hint="Unless a second person confirms it" /></Fields>}
      <Note>A block always leaves repayments and money that comes in open.</Note>
    </Form>
  );
}
