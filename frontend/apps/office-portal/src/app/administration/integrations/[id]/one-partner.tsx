'use client';

import Link from 'next/link';
import { useState } from 'react';
import { Button, Card, Chip, Details, Note, PageHead, Table, Tabs } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { core } from '@binas/staff-web/core';
import { corrected } from '@binas/staff-web/correcting';
import { useFresh, useLoad } from '@binas/staff-web/data';
import { useChart, useCurrencies } from '@binas/staff-web/ledger';
import { useRights } from '@binas/staff-web/me';
import { fullDay, fullTime, Loaded, SentForApproval } from '@binas/staff-web/parts';
import { PartnerForm } from '../partner-form';
import { begin, connections, directions, home, missing, settlements, StateChip, types } from '../words';
import { Messages } from './messages';
import { Health, Running } from './running';
import { FromFile, keepCopy } from './copies';
import { SettingsForm } from './settings-form';
import { Tests } from './tests';

type Full = Schemas['PartnerFull'];
const right = 'partners.settings.save';

/** One partner: who it is, its settings, and all versions of them. */
export function OnePartner({ id }: { id: string }) {
  const [version, setVersion] = useState<number>();
  const [copied, setCopied] = useState<Schemas['PartnerSettingsPasted']>();
  const [tab, setTab] = useState(() => (corrected(right) ? 1 : 0));
  const [edit, setEdit] = useState(() => !!corrected('partners.partner.save'));
  const { makes, sees } = useRights();
  const full = useLoad(`partner ${id} ${version ?? ''}`, (signal) => core.GET('/partners/{id}', { params: { path: { id }, query: { settings: version } }, signal }));
  useFresh(full.again);
  const chart = useChart();
  const currencies = useCurrencies();
  return (
    <Loaded from={full}>{(all) => {
      const { partner: p, settings: s } = all;
      const newest = all.versions[0]?.number ?? 0;
      const start = s ?? (currencies.items[0] && begin(currencies.items[0].code));
      return (
        <>
          <PageHead title={p.name} crumb={<Link href={home}>Partner integrations</Link>}>
            {makes('partners.partner.save') && !edit && <Button onClick={() => { setEdit(true); setTab(0); }}>Change who it is</Button>}
          </PageHead>
          {/* A form that was just sent says so itself. */}
          {p.waits && tab !== 1 && !edit && <Note tone="wait"><SentForApproval of={p.waits} /></Note>}
          <Tabs label="About this partner" open={tab} onOpen={setTab} items={[
            { name: 'Overview', content: edit ? <PartnerForm of={p} done={() => { setEdit(false); full.again(); }} cancel={() => setEdit(false)} /> : <Overview of={all} again={full.again} /> },
            { name: 'Settings', content: (
              <>
                {version && version !== newest && <Note tone="wait">These are the settings of version {version}. When you send them, they become version {newest + 1}.</Note>}
                {makes(right) && <FromFile take={setCopied} />}
                {copied && <Note tone="wait">These are the settings of {copied.partner_code}, version {copied.number}, from the file. Nothing is saved yet. Look at every part, above all the live address and the ledger accounts.{copied.not_found.length > 0 && ` These ledger accounts do not exist here: ${copied.not_found.join(', ')}.`}</Note>}
                <Loaded from={chart}>{({ items }) => start ? <SettingsForm key={`${all.settings_number ?? 0} ${newest} ${copied ? JSON.stringify(copied) : ''}`} id={id} of={copied?.settings ?? start} newest={newest} accounts={items} currencies={currencies} done={() => { setVersion(undefined); setCopied(undefined); full.again(); }} /> : null}</Loaded>
              </>
            ) },
            ...(s ? [{ name: 'Tests', content: version ? <Note>The tests are for the newest settings. <Button onClick={() => setVersion(undefined)}>Back to them</Button></Note> : <Tests id={id} tests={all.tests} settings={s} ran={full.again} /> }] : []),
            ...(sees('partners.message.view') ? [{ name: 'Messages', content: <Messages id={id} /> }] : []),
            { name: 'Versions', content: <Versions of={all} open={(n) => { setVersion(n); setCopied(undefined); setTab(1); }} /> },
          ]} />
        </>
      );
    }}</Loaded>
  );
}

function Overview({ of: { partner: p, missing: open, tests, secrets }, again }: { of: Full; again: () => void }) {
  const failed = tests.filter((t) => !t.ok).length;
  return (
    <>
      <Running of={p} ready={!open.length && !failed} again={again} />
      {p.state !== 'set_up' && <Health id={p.id} />}
      <Card title="Partner" right={<StateChip of={p} />}>
        <Details items={[
          ['Code', p.code], ['Type', types[p.type]], ['Country', p.country],
          ['Contract', p.contract_from ? `${fullDay(p.contract_from)}${p.contract_until ? ` until ${fullDay(p.contract_until)}` : ', no end'}` : 'Not filled in'],
          ['Contact for technical questions', p.contact_technical], ['Contact for money', p.contact_money],
          ['Connection', p.connection ? connections[p.connection] : 'Not set'], ['Direction', p.direction ? directions[p.direction] : 'Not set'], ['Currency', p.currency ?? 'Not set'],
          ['Money out settles by', p.out ? settlements[p.out] : 'Not set'], ['Money in settles by', p.in ? settlements[p.in] : 'Not set'],
          ['Settings that count now', p.settings ? `Version ${p.settings}` : 'None yet'],
        ]} />
      </Card>
      <Card title="Before real payments">
        {open.length ? <><p>Before tests can begin, this is missing:</p><ul>{open.map((m) => <li key={m}>{missing[m]}</li>)}</ul></> : <Note tone="good">Everything is filled in.</Note>}
        {!open.length && (failed ? <Note tone="wait">{failed === 1 ? '1 test has' : `${failed} tests have`} not passed yet.</Note> : <Note tone="good">All tests have passed.</Note>)}
        {!!secrets?.length && <p className="soft">Its passwords and keys belong in the <Link href="/administration/secrets-vault">secrets vault</Link>, as {secrets.join(' and ')}.</p>}
      </Card>
    </>
  );
}

function Versions({ of: { partner: { id }, versions }, open }: { of: Full; open: (number: number) => void }) {
  const [problem, setProblem] = useState<string>();
  return (
    <>
      {problem && <Note tone="bad">{problem}</Note>}
      <Table label="Versions of the settings" rows={versions} rowKey={(v) => String(v.number)} empty="No settings yet." columns={[
        { name: 'Version', cell: (v) => v.number },
        { name: 'Counts from', cell: (v) => fullTime(v.starts_at) },
        { name: 'What changed', cell: (v) => v.note },
        { name: 'State', cell: (v) => v.now ? <Chip tone="good">Now</Chip> : new Date(v.starts_at) > new Date() ? <Chip tone="wait">Later</Chip> : <Chip tone="off">Before</Chip> },
        { name: '', cell: (v) => <Button aria-label={`Open version ${v.number}`} onClick={() => open(v.number)}>Open</Button> },
        { name: '', cell: (v) => <Button aria-label={`Save version ${v.number} as a file`} onClick={() => void keepCopy(id, v.number).then(setProblem)}>Save as a file</Button> },
      ]} />
      <Note>To go back, open an older version and send it again. Payments on the way finish with the settings with which they began.</Note>
      <Note>A version saved as a file can be read on the Settings page of this partner in another system, such as from the test system in the live one. Passwords and keys are not in it.</Note>
    </>
  );
}
