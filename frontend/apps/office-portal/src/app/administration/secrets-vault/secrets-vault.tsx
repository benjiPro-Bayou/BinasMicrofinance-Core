'use client';

import Link from 'next/link';
import { useState } from 'react';
import { Button, Card, Chip, Confirm, Details, Figures, Note, PageHead, Table, Tabs, type Tone } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { core } from '@binas/staff-web/core';
import { useLoad, useSaving } from '@binas/staff-web/data';
import { useRights } from '@binas/staff-web/me';
import { fullTime, Loaded, Went } from '@binas/staff-web/parts';
import { some } from '@binas/staff-web/requests';
import { Activity } from './activity';

type Vault = Schemas['Vault'];
type Secret = Schemas['Secret'];
type Key = Schemas['VaultKey'];

export const home = '/administration/secrets-vault';
const programs: Record<string, string> = { core: 'Core', message: 'Messages', report: 'Reports', partner: 'Partners' };
export const usedBy = (names: string[]) => names.map((n) => programs[n] ?? n).join(', ');
export const states: Record<Secret['state'], [string, Tone]> = {
  good: ['Healthy', 'good'], soon: ['Due soon', 'wait'], due: ['Due', 'bad'], missing: ['Missing', 'bad'], not_needed: ['Not needed yet', 'off'], unknown: ['Not known now', 'wait'],
};
const vaultStates: Record<Vault['state'], [string, string]> = {
  open: ['Healthy', 'Open'], closed: ['Closed', 'People with parts of its key must open it'], away: ['No answer', 'Nothing can be changed now'],
};

export function SecretsVault() {
  const [open, setOpen] = useState(0);
  const vault = useLoad('vault', (signal) => core.GET('/vault', { signal }));
  const secrets = useLoad('secrets', (signal) => core.GET('/secrets', { signal }));
  const keys = useLoad('keys', (signal) => core.GET('/vault-keys', { signal }));
  const { sees } = useRights();
  const list = secrets.data?.items;
  const act = list?.filter((s) => ['due', 'missing', 'soon'].includes(s.state)).length ?? 0;
  const v = vault.data;
  return (
    <>
      <PageHead title="Secrets vault" crumb="Security"><Button onClick={() => { vault.again(); secrets.again(); keys.again(); }}>Look again</Button></PageHead>
      {v && <Danger of={v} />}
      <Figures items={[
        { name: 'Vault', value: v ? vaultStates[v.state][0] : '…', note: v ? `${vaultStates[v.state][1]}, answered ${fullTime(v.answered_at)}` : vault.problem?.text },
        { name: 'Secrets', value: list ? String(list.length) : '…', note: list && (act ? `${some(act, 'secret')} to change` : 'None to change') },
        { name: 'Encryption keys', value: keys.data ? String(keys.data.items.length) : '…', note: 'Never leave the vault' },
        { name: 'Last backup', value: v?.backup_at ? fullTime(v.backup_at) : v ? 'None' : '…', note: v && !v.backup_at ? 'No backup of the vault is known' : 'Of the vault' },
      ]} />
      <Tabs label="Secrets vault" open={open} onOpen={setOpen} items={[
        { name: 'Secrets', content: <Secrets list={list} problem={secrets.problem?.text} /> },
        { name: 'Encryption keys', content: <Keys list={keys.data?.items} problem={keys.problem?.text} again={keys.again} /> },
        { name: 'Access', content: <Loaded from={vault}>{(known) => <Access of={known} />}</Loaded> },
        ...(sees('audit.line.view') ? [{ name: 'Activity', content: <Activity secrets={list} /> }] : []),
        { name: 'Connection', content: <Loaded from={vault}>{(known) => <Connection of={known} />}</Loaded> },
      ]} />
    </>
  );
}

function Danger({ of: v }: { of: Vault }) {
  if (v.money_stopped) return <Note tone="bad">The vault does not answer since {fullTime(v.answered_at)}. No money moves until it is back.</Note>;
  if (v.state !== 'open') return <Note tone="bad">{v.state === 'closed' ? 'The vault is closed.' : 'The vault does not answer.'} {some(v.grace_minutes, 'minute')} after its last answer, money movements stop.</Note>;
  return null;
}

function Secrets({ list, problem }: { list?: Secret[]; problem?: string }) {
  const { makes } = useRights();
  return (
    <>
      <p>Only names and dates are shown here. Nobody can read a value on a screen.</p>
      <Table label="Secrets" rows={list} rowKey={(s) => s.name} problem={problem} empty="No secrets." columns={[
        { name: 'Secret', cell: (s) => <Link href={`${home}/${s.name}`}>{s.text}</Link> },
        { name: 'Used by', cell: (s) => usedBy(s.used_by) },
        { name: 'Last changed', cell: (s) => (s.changed_at ? <>{fullTime(s.changed_at)}{s.changed_by && <><br /><span className="soft">{s.changed_by}</span></>}</> : 'Never') },
        { name: 'Next change', cell: (s) => s.next_at && (s.fields.length ? fullTime(s.next_at).split(',')[0] : `By itself, ${fullTime(s.next_at).split(',')[0]}`) },
        { name: 'Status', cell: (s) => <Chip tone={states[s.state][1]}>{states[s.state][0]}</Chip> },
        { name: '', cell: (s) => makes('secrets.secret.save') && <Link href={`${home}/${s.name}`} aria-label={`${s.version || s.changed_at ? 'Change' : 'Add'}: ${s.text}`}>{s.version || s.changed_at ? 'Change' : 'Add'}</Link> },
      ]} />
      <Note>Passwords of the databases are not in this list: the vault makes new ones every hour. A secret for a new connection appears here when the connection is saved.</Note>
    </>
  );
}

function Keys({ list, problem, again }: { list?: Key[]; problem?: string; again: () => void }) {
  const { makes } = useRights();
  const saving = useSaving();
  const [turn, setTurn] = useState<Key>();
  return (
    <>
      <Went saving={saving} />
      {saving.saved && <Note tone="good">The new version is made within a minute.</Note>}
      <Table label="Encryption keys" rows={list} rowKey={(k) => k.name} problem={problem} empty="No keys." columns={[
        { name: 'Key', cell: (k) => k.text },
        { name: 'Protects', cell: (k) => k.protects },
        { name: 'Version', cell: (k) => String(k.version) },
        { name: 'Last new version', cell: (k) => fullTime(k.rotated_at) },
        { name: 'Changes', cell: (k) => (k.every_days ? `By itself every ${some(k.every_days, 'day')}` : 'Only here') },
        { name: '', cell: (k) => (k.busy ? <Chip tone="wait">Being made</Chip> : makes('secrets.key.rotate') && <button type="button" className="text-button" aria-label={`New version: ${k.text}`} onClick={() => setTurn(k)}>New version</button>) },
      ]} />
      <Note>Older versions stay in the vault, so everything from before can still be read and checked.</Note>
      <Confirm open={turn !== undefined} title="Make a new version?" action="Send for approval" busy={saving.busy} onClose={() => setTurn(undefined)} onConfirm={() => {
        const name = turn!.name;
        saving.begin('secrets.key.rotate');
        void saving.save({ rotate: name, from: turn!.version }, (header) => core.POST('/vault-keys/{vault_key}/rotate', { params: { path: { vault_key: name }, header } })).then((ok) => { setTurn(undefined); if (ok) again(); });
      }}>
        <p>{turn?.text}. New data is closed with the new version. Nothing stops, and old data still opens.</p>
      </Confirm>
    </>
  );
}

function Access({ of: v }: { of: Vault }) {
  return (
    <>
      <p>This is read from the rules of the vault itself. Each program reaches only what it needs, and only for this institution.</p>
      {v.programs.map((p) => (
        <Card key={p.name} title={programs[p.name] ?? p.name}>
          <ul>{p.may.map((text) => <li key={text}>{text}</li>)}</ul>
          <Details items={[['Signs in with', 'Its own identity, never a person’s password'], ['One sign in lasts', p.session_minutes ? some(p.session_minutes, 'minute') : 'As the vault says'], ['Signs in from', p.only_known_addresses ? 'Only its own server' : 'Every address inside']]} />
        </Card>
      ))}
      {v.programs.length === 0 && <Note tone="wait">The vault did not say who may do what.</Note>}
    </>
  );
}

function Connection({ of: v }: { of: Vault }) {
  return (
    <Card>
      <Details items={[
        ['State', vaultStates[v.state][0]], ['Last answer', fullTime(v.answered_at)], ['Version', v.version ?? 'Not known now'],
        ['Opened by', v.key_parts ? `${v.key_needed} of ${v.key_parts} parts of its key` : 'Not known now'],
        ['When it does not answer', `Work goes on for ${some(v.grace_minutes, 'minute')}. Then money stops until it is back; data can still be seen.`],
        ['Last backup', v.backup_at ? fullTime(v.backup_at) : 'None known'],
      ]} />
      <Note>Its address and how the programs sign in are set on the servers, because the system cannot start without them.</Note>
    </Card>
  );
}
