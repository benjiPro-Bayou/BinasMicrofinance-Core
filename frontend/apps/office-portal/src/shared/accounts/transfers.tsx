'use client';

import { useState, type ReactNode } from 'react';
import { Button, Card, Fields, FindField, Note, PageHead, SearchBox, SelectField, Tools, type Choice } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { findAccounts } from '@binas/staff-web/accounts/find';
import { standings } from '@binas/staff-web/accounts/words';
import { core } from '@binas/staff-web/core';
import { findOffices, useCalm, useLoad, usePages } from '@binas/staff-web/data';
import { useRights } from '@binas/staff-web/me';
import { Loaded, NewestFirst } from '@binas/staff-web/parts';
import { NewStanding, Transfer } from './actions';
import type { Known } from './account';
import { StandingTable } from './items';

/** First the account that pays, because it decides who must sign and how much is free. */
function FromAccount({ form: Shown, wrong }: { form: (known: Known) => ReactNode; wrong: (a: Known['a']) => string | undefined }) {
  const [from, setFrom] = useState<Choice>();
  const one = useLoad(`from ${from?.id}`, async (signal) => (from ? core.GET('/accounts/{id}', { params: { path: { id: from.id } }, signal }) : { data: undefined }));
  return (
    <>
      <Card title="From"><Fields><FindField label="Account that pays" required value={from} onChange={setFrom} find={findAccounts()} placeholder="Account number or name" hint={from?.note} /></Fields></Card>
      {from && <Loaded from={one}>{(a) => {
        const why = wrong(a);
        return why ? <Note tone="bad">{why}</Note> : <Shown key={`${a.account.id} ${a.version} ${a.account.balance}`} a={a} done={one.again} />;
      }}</Loaded>}
    </>
  );
}
const runs = ({ account, term }: Known['a']) => (account.status !== 'active' ? 'This account is not active.' : term?.status === 'open' || term?.status === 'waits' ? 'This deposit has a term. Its money stays until the end.' : undefined);

export function TransfersPage() {
  const may = useRights().makes('accounts.transfer.make');
  return (
    <>
      <PageHead title="Transfer between accounts" />
      {may ? <FromAccount form={Transfer} wrong={runs} /> : <Note>You can look at accounts, but your role moves no money.</Note>}
    </>
  );
}

export function StandingPage() {
  const may = useRights().makes('accounts.instruction.change');
  const [text, setText] = useState('');
  const [status, setStatus] = useState<Schemas['StandingStatus'] | ''>('');
  const [below, setBelow] = useState<Choice>();
  const [fresh, setFresh] = useState(false);
  const search = useCalm(text);
  const query = { search: search || undefined, status: status || undefined, below: below?.id, limit: 25 };
  const key = JSON.stringify(query);
  const pages = usePages(key);
  const list = useLoad(`${key}${pages.cursor}`, (signal) => core.GET('/standing-instructions', { params: { query: { ...query, cursor: pages.cursor } }, signal }));
  return (
    <>
      <PageHead title="Standing instructions">{may && <Button look={fresh ? 'plain' : 'main'} onClick={() => setFresh(!fresh)}>{fresh ? 'Back to the list' : 'New instruction'}</Button>}</PageHead>
      {fresh ? <FromAccount form={NewStanding} wrong={(a) => (a.rules.withdraw === 'notice' ? 'This account needs a notice for each payment.' : runs(a))} /> : (
        <>
          <Tools>
            <SearchBox label="Client or account number" value={text} onChange={setText} />
            <SelectField hideLabel label="Status" value={status} onChange={(e) => setStatus(e.target.value as Schemas['StandingStatus'])} options={[{ value: '', name: 'All' }, ...Object.entries(standings).map(([value, [name]]) => ({ value, name }))]} />
            <FindField hideLabel label="Office" placeholder="All offices" value={below} onChange={setBelow} find={findOffices} />
          </Tools>
          <StandingTable rows={list.data?.items} problem={list.problem?.text} done={list.again} empty="No standing instruction fits this search." from />
          {list.data && <NewestFirst pages={pages} next={list.data.next} />}
        </>
      )}
    </>
  );
}
