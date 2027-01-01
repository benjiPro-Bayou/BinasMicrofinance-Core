'use client';

import Link from 'next/link';
import { useRouter } from 'next/navigation';
import { useEffect, useState } from 'react';
import { ButtonLink, Card, Chip, Figures, Note, PageHead, Tabs } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { tablesFor } from '@binas/staff-web/clients/entry';
import { Picture } from '@binas/staff-web/clients/files';
import { placeOfClient } from '@binas/staff-web/clients/find';
import { useClientForm, type ClientForm } from '@binas/staff-web/clients/form';
import { risks, statuses } from '@binas/staff-web/clients/words';
import { core } from '@binas/staff-web/core';
import { correctedHere } from '@binas/staff-web/correcting';
import { useLoad } from '@binas/staff-web/data';
import { LimitsOfClient } from '@binas/staff-web/limits/answer';
import { useRights } from '@binas/staff-web/me';
import { fullDay, Loaded, SentForApproval } from '@binas/staff-web/parts';
import { ExtraFields } from '@binas/staff-web/settings/extra';
import { AccountsOfClient } from '../../../../shared/accounts/list';
import { Actions, useActions } from '../../../../shared/clients/actions';
import { History } from '../../../../shared/clients/history';
import { Notes } from '../../../../shared/clients/notes';
import { AliasesOfClient } from '../../../../shared/aliases/of-client';
import { PhonesOfClient } from '../../../../shared/phones/of-client';
import { useOwnActions } from './actions';
import { Collateral } from './collateral';
import { Overview, People } from './overview';
import { Papers } from './papers';
import { Surveys } from './surveys';

export type Full = Schemas['ClientFull'];
export type Known = { c: Full; form: ClientForm; again: () => void };

export function ClientPage({ id }: { id: string }) {
  const router = useRouter();
  const client = useLoad(id, (signal) => core.GET('/clients/{id}', { params: { path: { id } }, signal }));
  const found = client.data?.client;
  const elsewhere = found?.kind === 'group' || found?.kind === 'center' ? placeOfClient(found) : undefined;
  const form = useClientForm(elsewhere ? undefined : found?.office.id);
  useEffect(() => { if (elsewhere) router.replace(elsewhere); }, [elsewhere, router]);
  return <Loaded from={client}>{(c) => <Loaded from={form}>{(f) => <OneClient key={c.version} c={c} form={f} again={client.again} />}</Loaded>}</Loaded>;
}

/** Which tab a request that was sent back belongs to. */
const tabOf: Record<string, string> = { 'clients.paper.save': 'Papers', 'clients.note.add': 'Notes', 'clients.client.save': 'Extra information', 'collateral.item.save': 'Securities', 'surveys.survey.take': 'Surveys', 'devices.access.reset': 'Phones', 'aliases.alias.save': 'Aliases', 'surveys.survey.cross_out': 'Surveys' };

function OneClient(known: Known) {
  const { c, form, again } = known;
  const { client, papers } = c;
  const { sees, makes } = useRights();
  const open = client.status === 'active' || client.status === 'pending';
  const person = client.kind === 'person';
  const of = { id: client.id, version: c.version, kind: client.kind, status: client.status, office: client.office, staff: client.staff, lists: form.lists };
  const actions = useActions({ of, done: again }, useOwnActions(known));
  const tabs = [
    { name: 'Overview', content: <Overview {...known} /> },
    { name: person ? 'Address and family' : 'Address and owners', content: <People {...known} /> },
    ...(sees('accounts.account.view') ? [{ name: 'Accounts', content: <AccountsOfClient id={client.id} open={client.status === 'active'} /> }] : []),
    ...(sees('limits.client.view') && client.status === 'active' ? [{ name: 'Limits', content: <LimitsOfClient id={client.id} /> }] : []),
    { name: 'Papers', content: <Papers {...known} /> },
    ...(tablesFor(form, person ? 'person' : 'company').length ? [{ name: 'Extra information', content: <ExtraFields of="clients" id={client.id} /> }] : []),
    ...(sees('collateral.item.view') ? [{ name: 'Securities', content: <Collateral id={client.id} open={open} /> }] : []),
    ...(sees('surveys.survey.view') ? [{ name: 'Surveys', content: <Surveys id={client.id} open={open} today={form.today} /> }] : []),
    ...(sees('aliases.alias.view') && client.status === 'active' ? [{ name: 'Aliases', content: <AliasesOfClient id={client.id} company={!person} open={client.status === 'active'} /> }] : []),
    ...(person && sees('devices.registration.view') ? [{ name: 'Phones', content: <PhonesOfClient id={client.id} /> }] : []),
    { name: 'Notes', content: <Notes id={client.id} /> },
    { name: 'History', content: <History id={client.id} periods={c.staff_history} /> },
    ...(actions.length ? [{ name: 'Actions', content: <Actions items={actions} /> }] : []),
  ];
  const [at, setAt] = useState(() => { const back = correctedHere(); return back ? Math.max(0, tabs.findIndex((t) => t.name === (tabOf[back.action] ?? 'Actions'))) : 0; });
  const photo = papers.find((p) => p.kind === 'photo' && p.status === 'active')?.files[0];
  const level = form.rules.levels[client.level - 1]?.name;
  return (
    <>
      <PageHead title={client.name} crumb={<><Link href="/back-office/clients">Clients</Link> / {client.office.name} / <span className="num">{client.number}</span></>}>
        <Chip tone={statuses[client.status][1]}>{statuses[client.status][0]}</Chip>
        {open && makes('clients.client.save') && <ButtonLink href={`/back-office/clients/${client.id}/edit`}>Change the data</ButtonLink>}
      </PageHead>
      <Card>
        <div className="who">
          {photo ? <Picture from={{ client: client.id }} file={photo} alt={`Photo of ${client.name}`} /> : <span className="picture empty">No photo</span>}
          <div className="stack">
            {client.local_name && <p>{client.local_name}</p>}
            <Figures items={[
              { name: 'Level', value: level ?? 'None', note: c.next_level.length ? `Next: ${c.next_level.map((m) => m.text).join(', ')}` : 'The highest one' },
              { name: 'Risk', value: client.risk ? risks[client.risk][0] : 'Not known', note: c.risk_by_hand ? 'Set by hand' : 'By the rules' },
              { name: 'Check again', value: client.check_on ? fullDay(client.check_on) : 'Not set', note: client.paper_until ? `Papers valid until ${fullDay(client.paper_until)}` : undefined },
              { name: 'Looked after by', value: client.staff?.name ?? 'Nobody' },
            ]} />
          </div>
        </div>
      </Card>
      <State c={c} />
      <Tabs label="Client" open={Math.min(at, tabs.length - 1)} onOpen={setAt} items={tabs} />
    </>
  );
}

/** What somebody must know before doing anything with this client. */
function State({ c }: { c: Full }) {
  const { status } = c.client;
  return (
    <>
      {c.waits && <Note tone="wait"><SentForApproval of={c.waits} /></Note>}
      {status === 'pending' && <Note tone="wait">The compliance office looks at this client first. Until it agrees there are no accounts.</Note>}
      {c.died_on && <Death id={c.client.id} on={c.died_on} />}
      {c.merged_into && <Note tone="wait">This record was joined with <Link href={`/back-office/clients/${c.merged_into.id}`}>{c.merged_into.name}</Link>. Everything is there now.</Note>}
      {!c.merged_into && !c.died_on && c.closed_on && <Note tone="wait">{statuses[status][0]} on {fullDay(c.closed_on)}. {c.reason}</Note>}
      {c.missing.length > 0 && !c.closed_on && !c.died_on && <Note tone="bad">Something is missing: {c.missing.map((m) => m.text).join(', ')}.{c.level_until && ` The present level ends on ${fullDay(c.level_until)}.`}</Note>}
    </>
  );
}

function Death({ id, on }: { id: string; on: string }) {
  const { sees } = useRights();
  const list = useLoad<Schemas['DeathList']>(`death of ${id}`, async (signal) => (sees('deaths.case.view') ? core.GET('/deaths', { params: { query: { client: id, limit: 5 } }, signal }) : {}));
  const one = list.data?.items.find((d) => d.state !== 'withdrawn');
  return <Note tone="wait">This client died on {fullDay(on)}. {one && <Link href={`/back-office/deaths/${one.id}`}>What is left to do</Link>}</Note>;
}
