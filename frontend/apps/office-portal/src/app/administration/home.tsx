'use client';

import Link from 'next/link';
import type { ReactNode } from 'react';
import { ButtonLink, Card, Chip, Figures, Note, PageHead, Table, type Figure, type Tone } from '@binas/ui-web';
import { core } from '@binas/staff-web/core';
import { useLoad } from '@binas/staff-web/data';
import { useRights } from '@binas/staff-web/me';
import { fullDay, fullTime } from '@binas/staff-web/parts';
import { some, waitingFor } from '@binas/staff-web/requests';

const at = '/administration';
type Matter = { name: string; note?: string; state: string; tone: Tone; href: string };

/** The core counts to 1,000. */
const many = (n: number) => (n > 1000 ? 'More than 1,000' : String(n));

/** Asks only for what the roles of this person let them see. */
function useSeen<T>(key: string, may: boolean, read: (signal: AbortSignal) => Promise<{ data?: T; error?: unknown }>) {
  return useLoad<T>(may ? key : `${key}-hidden`, may ? read : async () => ({}));
}

export function Home() {
  const { sees, makes } = useRights();
  const users = useSeen('users', sees('access.user.view'), (signal) => core.GET('/users', { params: { query: { limit: 1 } }, signal }));
  const locked = useSeen('locked', sees('access.user.view'), (signal) => core.GET('/users', { params: { query: { state: 'locked', limit: 1 } }, signal }));
  const offices = useSeen('offices', sees('organisation.office.view'), (signal) => core.GET('/offices', { params: { query: { status: 'open', limit: 1 } }, signal }));
  const jobs = useSeen('jobs', sees('jobs.job.view'), (signal) => core.GET('/jobs', { signal }));
  const setup = useSeen('setup', sees('setup.step.view'), (signal) => core.GET('/setup', { signal }));
  const secrets = useSeen('secrets', sees('secrets.secret.view'), (signal) => core.GET('/secrets', { signal }));
  const waits = useLoad('waits', (signal) => core.GET('/requests/numbers', { signal }));

  const figures: Figure[] = [];
  const loading = '…';
  if (sees('access.user.view')) figures.push({ name: 'Users', value: users.data ? many(users.data.count) : loading, note: locked.data && `${many(locked.data.count)} locked`, href: `${at}/users` });
  if (sees('organisation.office.view')) figures.push({ name: 'Open offices', value: offices.data ? many(offices.data.count) : loading, note: 'Head office, districts and branches', href: `${at}/offices` });
  if (sees('jobs.job.view')) figures.push({ name: 'Business date', value: jobs.data ? fullDay(jobs.data.business_date) : loading, note: 'Moves on with the day end', href: `${at}/jobs` });
  if (sees('setup.step.view')) figures.push({ name: 'Setup', value: setup.data ? `${setup.data.done} of ${setup.data.steps.length}` : loading, note: 'Steps done', href: `${at}/setup-wizard` });

  const matters: Matter[] = [];
  const w = waits.data;
  if (w?.to_check) matters.push({ name: `${w.to_check >= 100 ? '100 or more requests' : some(w.to_check, 'request')} to check`, note: w.oldest && `The oldest waits for ${waitingFor(w.oldest)}`, state: 'Waiting', tone: 'wait', href: `${at}/to-check` });
  if (w?.sent_back) matters.push({ name: `${some(w.sent_back, 'request')} of yours came back`, note: 'Correct it, or take it back', state: 'Sent back', tone: 'wait', href: `${at}/to-check` });
  for (const j of jobs.data?.items ?? []) {
    const run = j.last_run;
    if (run && (run.state === 'failed' || run.troubles > 0)) matters.push({ name: run.state === 'failed' ? `${j.name} stopped` : `${j.name}: ${some(run.troubles, 'record')} left out`, note: fullTime(run.started_at), state: 'Failed', tone: 'bad', href: `${at}/jobs/${j.job}` });
  }
  if (locked.data?.count) matters.push({ name: `${locked.data.count === 1 ? '1 user is' : `${many(locked.data.count)} users are`} locked`, note: 'Too many wrong tries', state: 'Locked', tone: 'bad', href: `${at}/users` });
  for (const s of secrets.data?.items ?? []) if (['due', 'soon', 'missing'].includes(s.state)) matters.push({ name: s.text, note: s.state === 'missing' ? 'It is needed and not in the vault' : 'Time for a new one', state: s.state === 'missing' ? 'Missing' : 'Due', tone: s.state === 'soon' ? 'wait' : 'bad', href: `${at}/secrets-vault/${s.name}` });
  const steps = setup.data?.steps.filter((s) => s.state === 'missing' || s.state === 'to_confirm').length;
  if (steps) matters.push({ name: 'Setup is not finished', note: `${some(steps, 'step')} left`, state: 'Open', tone: 'wait', href: `${at}/setup-wizard` });

  const all = [waits, users, locked, jobs, secrets, setup];
  const failed = all.find((x) => x.problem);
  const ready = waits.data !== undefined && [[users, 'access.user.view'], [jobs, 'jobs.job.view'], [secrets, 'secrets.secret.view'], [setup, 'setup.step.view']].every(([from, right]) => !sees(right as string) || (from as typeof waits).data !== undefined);
  const links = [
    ['New loan product', `${at}/all-products/loan/new`, 'products.product.save'], ['New charge', `${at}/all-products/charge/new`, 'products.price.save'], ['Import data', `${at}/all-organization/bulk-import`, 'imports.file.load'],
    ['New role', `${at}/roles`, 'access.role.save'], ['Who checks what', `${at}/maker-and-checker`, 'approvals.rule.save'], ['New holiday', `${at}/all-organization/calendar`, 'organisation.holiday.save'],
  ].filter(([, , right]) => makes(right!));
  return (
    <>
      <PageHead title="Administration">
        {makes('access.user.save') && <ButtonLink look="main" href={`${at}/users?new=yes`}>New user</ButtonLink>}
        {sees('setup.step.view') && <ButtonLink href={`${at}/setup-wizard`}>Setup wizard</ButtonLink>}
      </PageHead>
      {figures.length > 0 && <Figures items={figures} />}
      <Card title="Needs attention">
        {failed && <Note tone="bad">{failed.problem!.text}</Note>}
        {!ready && !failed && <><span className="loading-line" /><span className="loading-line" /></>}
        {ready && matters.length === 0 && <p>Nothing needs you now.</p>}
        {matters.length > 0 && <ul className="matters">{matters.map((m) => (
          <li key={m.href + m.name}><Link href={m.href}><span><strong>{m.name}</strong>{m.note && <small>{m.note}</small>}</span><Chip tone={m.tone}>{m.state}</Chip></Link></li>
        ))}</ul>}
      </Card>
      {links.length > 0 && <Card title="Often used"><div className="row">{links.map(([name, href]) => <ButtonLink key={href} href={href!}>{name}</ButtonLink>)}</div></Card>}
      {sees('audit.line.view') && <Changes />}
    </>
  );
}

const Titled = ({ title, children }: { title: string; children: ReactNode }) => <section className="stack"><h2>{title}</h2>{children}</section>;

function Changes() {
  const lines = useLoad('changes', (signal) => core.GET('/audit-trail', { params: { query: { kind: 'change', limit: 5 } }, signal }));
  return (
    <Titled title="Latest changes">
      <Table label="Latest changes" rows={lines.data?.items} rowKey={(l) => l.id} problem={lines.problem?.text} empty="No changes yet." columns={[
        { name: 'What', cell: (l) => <Link href={`${at}/audit-trail/${l.id}`}>{l.action_text}</Link> },
        { name: 'About', cell: (l) => l.name },
        { name: 'Who', cell: (l) => l.by },
        { name: 'Time', cell: (l) => fullTime(l.at) },
      ]} />
      <p><Link href={`${at}/audit-trail`}>Audit trail</Link></p>
    </Titled>
  );
}
