'use client';

import { useState } from 'react';
import { Fields, Note, PageHead, Table } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { core } from '@binas/staff-web/core';
import { useForm, useLoad, useSaving } from '@binas/staff-web/data';
import { AccountField, accountName, kinds, useChart, type Account } from '@binas/staff-web/ledger';
import { Form, Loaded } from '@binas/staff-web/parts';

type Activity = Schemas['LedgerActivity'];

export function Activities() {
  const [edit, setEdit] = useState<Activity>();
  const chart = useChart();
  const list = useLoad('activities', (signal) => core.GET('/ledger/activities', { signal }));
  return (
    <>
      <PageHead title="Activity mappings" crumb="Ledger" />
      <Note>The system books these by itself. Without an account, the work that needs it is refused.</Note>
      {edit && <Loaded from={chart}>{({ items }) => <Edit key={edit.activity} activity={edit} accounts={items} cancel={() => setEdit(undefined)} done={() => { setEdit(undefined); list.again(); }} />}</Loaded>}
      <Table label="Activity mappings" rows={list.data?.items} rowKey={(a) => a.activity} problem={list.problem?.text} columns={[
        { name: 'Activity', cell: (a) => a.text },
        { name: 'Kind', cell: (a) => a.kinds.map((k) => kinds[k]).join(' or ') },
        { name: 'Account', cell: (a) => accountName(a.account) || 'None yet' },
        { name: '', cell: (a) => <button type="button" className="text-button" aria-label={`Edit ${a.text}`} onClick={() => setEdit(a)}>Edit</button> },
      ]} />
    </>
  );
}

function Edit({ activity, accounts, done, cancel }: { activity: Activity; accounts: Account[]; done: () => void; cancel: () => void }) {
  const { f, set } = useForm({ account_id: activity.account?.id ?? '' });
  const saving = useSaving();
  return (
    <Form right="ledger.mapping.save" title={activity.text} saving={saving} fields={['account_id']} onCancel={cancel} onSave={async () => {
      if (!f.account_id) return saving.miss('account_id');
      const body = { ...f, version: activity.version };
      if (await saving.save({ activity: activity.activity, ...body }, (header) => core.PUT('/ledger/activities/{activity}', { params: { path: { activity: activity.activity }, header }, body }))) done();
    }}>
      <Fields>
        <AccountField label="Account" required accounts={accounts.filter((a) => !a.header && a.status === 'active' && activity.kinds.includes(a.kind))} value={f.account_id} onChange={(id) => set('account_id', id ?? '')} problem={saving.at('account_id')} />
      </Fields>
    </Form>
  );
}
