'use client';

import Link from 'next/link';
import { useRouter } from 'next/navigation';
import { useState } from 'react';
import { Note, PageHead } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { staffOf } from '@binas/staff-web/clients/find';
import { core } from '@binas/staff-web/core';
import { corrected } from '@binas/staff-web/correcting';
import { useLoad } from '@binas/staff-web/data';
import { newId } from '@binas/staff-web/new-id';
import { Loaded } from '@binas/staff-web/parts';
import { emptyEntry, fromInput, type Entry } from './entry';
import { ApplicationForm, namesIn, WithProducts } from './form';

export const home = '/back-office/loan-applications';
export const homeLink = <Link href={home}>Loan applications</Link>;
type Input = Schemas['LoanApplicationInput'];

async function sentBack(): Promise<Entry | undefined> {
  const back = corrected('loans.application.save');
  if (!back) return undefined;
  const input = back.content as unknown as Input;
  const [{ kind, names }, officer] = await Promise.all([namesIn(input), staffOf(input.officer_id)]);
  return fromInput(input, kind, names, officer, back.files);
}

export function NewApplication() {
  const router = useRouter();
  const [id] = useState(newId);
  const start = useLoad('new application', async () => ({ data: { entry: await sentBack() } }));
  return (
    <>
      <PageHead title="New loan application" crumb={homeLink} />
      <WithProducts>{(products) => (
        <Loaded from={start}>{({ entry }) => <ApplicationForm id={id} version={0} first={entry ?? emptyEntry(products.today)} products={products} close={() => router.push(home)} done={() => router.push(`${home}/${id}`)} />}</Loaded>
      )}</WithProducts>
    </>
  );
}

export function EditApplication({ id }: { id: string }) {
  const router = useRouter();
  const back = () => router.push(`${home}/${id}`);
  const start = useLoad(`edit ${id}`, async (signal) => {
    const { data, error } = await core.GET('/loan-applications/{id}', { params: { path: { id } }, signal });
    if (!data) return { error };
    const [{ names }, sent] = await Promise.all([namesIn(data.details), sentBack()]);
    const { client, kind, officer, number } = data.application;
    names.set(client.id, client);
    const own = data.files.filter((f) => data.details.files.includes(f.id));
    return { data: { number, version: data.version, may: data.may_change, entry: { ...(sent ?? fromInput(data.details, kind as 'person', names, officer, own)), kind: kind as 'person' } } };
  });
  return (
    <>
      <PageHead title="Change the application" crumb={<>{homeLink} / <Link href={`${home}/${id}`}>{start.data?.number ?? 'Application'}</Link></>} />
      <Loaded from={start}>{({ version, may, entry }) => (may
        ? <WithProducts>{(products) => <ApplicationForm id={id} version={version} first={entry} products={products} close={back} done={back} />}</WithProducts>
        : <Note tone="wait">This application is decided or over. Take back the yes first.</Note>)}</Loaded>
    </>
  );
}
