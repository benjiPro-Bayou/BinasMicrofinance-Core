'use client';

import Link from 'next/link';
import { ButtonLink, Chip, Note, PageHead, SelectField, Table } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { core } from '@binas/staff-web/core';
import { useForm, useLoad, useSaving } from '@binas/staff-web/data';
import { Form } from '@binas/staff-web/parts';
import { Can } from '@binas/staff-web/me';

export const uses: Record<Schemas['CurrencyUse'], string> = {
  exchange: 'Buy and sell at the counter', savings: 'Savings accounts', deposits: 'Deposits', loans: 'Loans', payments: 'Transfers and payments',
};

export function Currencies() {
  const list = useLoad('currencies', (signal) => core.GET('/currencies', { signal }));
  const institution = useLoad('institution', (signal) => core.GET('/institution', { signal }));
  return (
    <>
      <PageHead title="Currencies" crumb="Organization"><Can make="organisation.currency.save"><ButtonLink look="main" href="/administration/currencies/new">Add currency</ButtonLink></Can></PageHead>
      <Table label="Currencies" rows={list.data?.items} rowKey={(c) => c.code} problem={list.problem?.text} columns={[
        { name: 'Currency', cell: (c) => <Link href={`/administration/currencies/${c.code}`}>{c.name}</Link> },
        { name: 'Code', cell: (c) => c.code },
        { name: 'Decimals', right: true, cell: (c) => c.decimals },
        { name: 'Use', cell: (c) => c.base_of.length ? `Base currency of ${c.base_of.join(', ')}` : c.uses.map((u) => uses[u]).join(', ') },
        { name: 'Status', cell: (c) => c.status === 'active' ? <Chip tone="good">Active</Chip> : c.status === 'draft' ? <Chip tone="wait">Draft</Chip> : <Chip tone="off">Inactive</Chip> },
      ]} />
      <Note>The decimals and rounding of a currency stay once it is active. The base currency of a country stays once the country has an office.</Note>
      {institution.data && <GroupCurrency key={institution.data.version} institution={institution.data} currencies={list.data?.items ?? []} again={institution.again} />}
    </>
  );
}

function GroupCurrency({ institution: i, currencies, again }: { institution: Schemas['Institution']; currencies: Schemas['Currency'][]; again: () => void }) {
  const { f, set } = useForm(i);
  const saving = useSaving();
  return (
    <Form right="organisation.institution.save" title="Joint reports" saving={saving} fields={['group_currency']} onSave={async () => {
      if (await saving.save(f, (header) => core.PUT('/institution', { params: { header }, body: f }))) again();
    }}>
      <SelectField label="Group currency" hint="Reports over several countries are shown in it" value={f.group_currency} onChange={(e) => set('group_currency', e.target.value)} problem={saving.at('group_currency')}
        options={currencies.filter((c) => c.status === 'active').map((c) => ({ value: c.code, name: `${c.name}, ${c.code}` }))} />
    </Form>
  );
}
