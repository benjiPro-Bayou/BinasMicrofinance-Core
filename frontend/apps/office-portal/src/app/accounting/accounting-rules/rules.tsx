'use client';

import { useState } from 'react';
import { Button, CheckField, Chip, Fields, FindField, PageHead, SelectField, Table, TextField, type Choice } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { core } from '@binas/staff-web/core';
import { findOffices, useForm, useLoad, useSaving } from '@binas/staff-web/data';
import { AccountField, accountName, takes, useChart, type Account } from '@binas/staff-web/ledger';
import { Can } from '@binas/staff-web/me';
import { Form, Loaded } from '@binas/staff-web/parts';
import { newId } from '@binas/staff-web/new-id';

type Rule = Schemas['LedgerRule'];
type Side = Schemas['LedgerRuleSide'];

export function Rules() {
  const [edit, setEdit] = useState<Rule | 'new'>();
  const chart = useChart();
  const list = useLoad('rules', (signal) => core.GET('/ledger/rules', { signal }));
  return (
    <>
      <PageHead title="Accounting rules" crumb="Ledger"><Can make="ledger.rule.save"><Button look="main" onClick={() => setEdit('new')}>New rule</Button></Can></PageHead>
      <Loaded from={chart}>{({ items }) => {
        const side = (s: Side) => s.tag ? `Tag: ${s.tag}` : s.accounts.map((id) => accountName(items.find((a) => a.id === id))).join(', ');
        return (
          <>
            {edit && <Edit key={edit === 'new' ? 'new' : edit.id} accounts={items} rule={edit === 'new' ? undefined : edit} cancel={() => setEdit(undefined)} done={() => { setEdit(undefined); list.again(); }} />}
            <Table label="Accounting rules" rows={list.data?.items} rowKey={(r) => r.id} problem={list.problem?.text} empty="No rule yet. A rule keeps the accounts of a posting that comes again and again, such as the rent." columns={[
              { name: 'Rule', cell: (r) => r.name },
              { name: 'Office', cell: (r) => r.office?.name ?? 'All offices' },
              { name: 'Debit', cell: (r) => side(r.debit) },
              { name: 'Credit', cell: (r) => side(r.credit) },
              { name: 'Status', cell: (r) => r.status === 'active' ? <Chip tone="good">Active</Chip> : <Chip tone="off">Disabled</Chip> },
              { name: '', cell: (r) => <button type="button" className="text-button" aria-label={`Edit ${r.name}`} onClick={() => setEdit(r)}>Edit</button> },
            ]} />
          </>
        );
      }}</Loaded>
    </>
  );
}

function Edit({ rule, accounts, done, cancel }: { rule?: Rule; accounts: Account[]; done: () => void; cancel: () => void }) {
  const [id] = useState(() => rule?.id ?? newId());
  const { f, set } = useForm({
    name: rule?.name ?? '', description: rule?.description ?? '', office: rule?.office as Choice | undefined, status: rule?.status ?? ('active' as const),
    debit: rule?.debit ?? { accounts: [], many: false } as Side, credit: rule?.credit ?? { accounts: [], many: false } as Side,
  }, 'ledger.rule.save');
  const saving = useSaving();
  const { at } = saving;
  return (
    <Form right="ledger.rule.save" title={rule ? 'Edit the rule' : 'New rule'} saving={saving} fields={['name', 'office_id', 'description', 'debit', 'credit']} onCancel={cancel} onSave={async () => {
      const { office, ...rest } = f;
      const body = { ...rest, office_id: office?.id, version: rule?.version ?? 0 };
      if (await saving.save({ id, ...body }, (header) => core.PUT('/ledger/rules/{id}', { params: { path: { id }, header }, body }))) done();
    }}>
      <Fields>
        <TextField label="Rule name" required maxLength={80} value={f.name} onChange={(e) => set('name', e.target.value)} problem={at('name')} />
        <FindField label="Office" placeholder="All offices" value={f.office} onChange={(c) => set('office', c)} find={findOffices} hint="Counts there and in the offices below" problem={at('office_id')} />
        <SelectField label="Status" value={f.status} onChange={(e) => set('status', e.target.value as 'active')} options={[{ value: 'active', name: 'Active' }, { value: 'disabled', name: 'Disabled' }]} />
        <TextField label="Description" wide maxLength={300} value={f.description} onChange={(e) => set('description', e.target.value)} problem={at('description')} />
      </Fields>
      <SideFields name="Debit" side={f.debit} accounts={accounts.filter(takes('debit'))} onChange={(s) => set('debit', s)} problem={at('debit')} />
      <SideFields name="Credit" side={f.credit} accounts={accounts.filter(takes('credit'))} onChange={(s) => set('credit', s)} problem={at('credit')} />
    </Form>
  );
}

function SideFields({ name, side, accounts, onChange, problem }: { name: string; side: Side; accounts: Account[]; onChange: (s: Side) => void; problem?: string }) {
  const [byTag, setByTag] = useState(side.tag !== undefined);
  const tags = [...new Set(accounts.flatMap((a) => a.tag ?? []))].sort();
  return (
    <fieldset className="line">
      <legend>{name}</legend>
      <Fields>
        <SelectField label="Rule type" value={byTag ? 'tag' : 'accounts'} options={[{ value: 'accounts', name: 'Chosen accounts' }, { value: 'tag', name: 'All accounts with a tag' }]}
          onChange={(e) => { const tag = e.target.value === 'tag'; setByTag(tag); onChange({ accounts: [], many: side.many, tag: tag ? tags[0] : undefined }); }} />
        {byTag
          ? <SelectField label={`${name} tag`} value={side.tag ?? ''} onChange={(e) => onChange({ ...side, tag: e.target.value })} problem={problem} options={tags.map((t) => ({ value: t, name: t }))} />
          : <AccountField label={`Add an account to ${name.toLowerCase()}`} accounts={accounts.filter((a) => !side.accounts.includes(a.id))} onChange={(a) => a && onChange({ ...side, accounts: [...side.accounts, a] })} problem={problem} />}
      </Fields>
      {side.accounts.length > 0 && <div className="row">{side.accounts.map((id) => {
        const text = accountName(accounts.find((a) => a.id === id)) || 'An account that is off now';
        return <Button key={id} aria-label={`Take out ${text}`} onClick={() => onChange({ ...side, accounts: side.accounts.filter((a) => a !== id) })}>{text} ×</Button>;
      })}</div>}
      <CheckField label={`Allow many ${name.toLowerCase()} lines`} checked={side.many} onChange={(e) => onChange({ ...side, many: e.target.checked })} />
    </fieldset>
  );
}
