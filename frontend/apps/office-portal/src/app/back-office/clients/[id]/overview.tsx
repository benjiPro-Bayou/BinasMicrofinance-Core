'use client';

import Link from 'next/link';
import { useState } from 'react';
import { Button, Card, Chip, Details, Note, Table } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { amount } from '@binas/staff-web/amounts';
import { countryName } from '@binas/staff-web/clients/countries';
import { addressTypes, risks, settlements } from '@binas/staff-web/clients/words';
import { core } from '@binas/staff-web/core';
import { useRights } from '@binas/staff-web/me';
import { fullDay } from '@binas/staff-web/parts';
import { problemOf, type Problem } from '@binas/staff-web/problems';
import type { Known } from './client';

const not = 'Not given';
type Pair = [string, React.ReactNode];

export function Overview({ c, form }: Known) {
  const { client, details: { person: p, company, work, ...d } } = c;
  const yes = (v?: boolean) => (v ? 'Yes' : 'No');
  return (
    <>
      <Card title={p ? 'Personal data' : 'Company'}>
        <Details items={p ? [
          ['Date of birth', fullDay(p.born_on)], ['Gender', p.gender ?? not], ['Citizenship', countryName(p.citizenship) || not], ['Marital status', p.marital_status ?? not], ['Education', p.education ?? not],
          ['Profession', p.profession ?? not], ['Classification', d.classification ?? not], ['High public office', p.public_office ?? 'None'], ...(p.employee_id ? [['Works here too', 'Yes'] as Pair] : []),
        ] : [
          ['Legal form', company?.legal_form ?? not], ['Business line', company?.business_line ?? not], ['Founded on', company?.founded_on ? fullDay(company.founded_on) : not], ['Classification', d.classification ?? not],
        ]} />
      </Card>
      <Contact c={c} language={form.languages.find((l) => l.code === d.language)?.name} />
      <Card title="Work and income">
        <Details items={[
          ['Source of the money', work?.income_source ?? not], ['Business or employer', work?.business ?? not], ['Since', work?.years === undefined ? not : `${work.years} years`],
          ['Monthly income', work?.monthly_income ? amount(work.monthly_income) : not], ['Monthly expenses', work?.monthly_expenses ? amount(work.monthly_expenses) : not], ['Takes in much cash', yes(work?.much_cash)],
        ]} />
      </Card>
      <Card title="At the institution">
        <Details items={[
          ['Registered on', fullDay(client.registered_on)], ...(c.active_on ? [['Active since', fullDay(c.active_on)] as Pair] : []), ['Last checked', c.looked_on ? fullDay(c.looked_on) : 'Not yet'],
          ...(client.risk ? [['Risk', <><Chip tone={risks[client.risk][1]}>{risks[client.risk][0]}</Chip>{!!c.risk_reasons?.length && <span className="soft"> {c.risk_reasons.join(', ')}</span>}</>] as Pair] : []),
          ['Number in another system', d.external_id ?? 'None'], ...(c.old_numbers?.length ? [['Earlier numbers', c.old_numbers.join(', ')] as Pair] : []),
          ...(c.merged_from?.length ? [['Joined with', c.merged_from.map((m) => m.name).join(', ')] as Pair] : []),
        ]} />
      </Card>
      {!!c.groups?.length && <Table label="Groups" rows={c.groups} rowKey={(g) => `${g.id} ${g.since}`} columns={[
        { name: 'Group', cell: (g) => <Link href={`/back-office/groups/${g.id}`}>{g.name}</Link> },
        { name: 'Number', cell: (g) => <span className="num">{g.number}</span> },
        { name: 'Role', cell: (g) => g.roles.join(', ') || 'Member' },
        { name: 'Since', cell: (g) => fullDay(g.since) },
        { name: 'Until', cell: (g) => (g.until ? fullDay(g.until) : 'Today') },
      ]} />}
    </>
  );
}

/** Phone, email and paper numbers are hidden until somebody asks, and the trail keeps who did. */
function Contact({ c, language }: { c: Known['c']; language?: string }) {
  const may = useRights().sees('clients.number.view');
  const [full, setFull] = useState<Schemas['ClientNumbers']>();
  const [problem, setProblem] = useState<Problem>();
  const { client, email, papers } = c;
  const show = async () => {
    try {
      const { data, error } = await core.GET('/clients/{id}/full-numbers', { params: { path: { id: client.id } } });
      setFull(data);
      setProblem(data ? undefined : problemOf(error));
    } catch { setProblem(problemOf({})); }
  };
  const name = (id: string) => papers.find((p) => p.id === id)?.type ?? 'Paper';
  return (
    <Card title="Contact" right={may && !full && <Button onClick={() => void show()}>Show all digits</Button>}>
      <Details items={[
        ['Mobile number', full?.mobile ?? client.mobile ?? not], ['Email address', full?.email ?? email ?? not], ['Language for messages', language ?? not],
        ...(full?.papers ?? []).map((p): Pair => [name(p.id), p.number]),
      ]} />
      {full && <Note>The audit trail keeps that you looked at these numbers.</Note>}
      {problem && <Note tone="bad">{problem.text}</Note>}
    </Card>
  );
}

/** Addresses, and the family or the owners. */
export function People({ c: { details: { addresses, family, owners, person } }, form }: Known) {
  return (
    <>
      {(addresses ?? []).map((a, n) => (
        <Card key={n} title={`${addressTypes[a.type]} address`} right={a.current ? <Chip tone="good">Current</Chip> : <Chip tone="off">Before</Chip>}>
          <Details items={[
            ...(a.areas ?? []).flatMap((area, i): Pair[] => (area ? [[form.address_levels[i] ?? 'Area', area]] : [])),
            ...([['Town or city', a.city], ['Street and house', a.street], ['Postal code', a.postal_code], ['Country', countryName(a.country)], ['Town or countryside', a.settlement && settlements[a.settlement]], ['Place on the map', a.latitude && `${a.latitude}, ${a.longitude}`]] as Pair[]).filter(([, v]) => v),
          ]} />
        </Card>
      ))}
      {!addresses?.length && <Note>There is no address.</Note>}
      {person ? (
        <Table label="Family" rows={(family ?? []).map((r, n) => ({ ...r, n }))} rowKey={(r) => String(r.n)} empty="Nobody of the family is written down." columns={[
          { name: 'Name', cell: (r) => r.name }, { name: 'Relationship', cell: (r) => r.relationship }, { name: 'Gender', cell: (r) => r.gender }, { name: 'Date of birth', cell: (r) => r.born_on && fullDay(r.born_on) },
          { name: 'Profession', cell: (r) => r.profession }, { name: 'Dependent', cell: (r) => (r.dependent ? 'Yes' : 'No') },
        ]} />
      ) : (
        <Table label="Real owners" rows={owners ?? []} rowKey={(o) => o.id} empty="No owner is written down." columns={[
          { name: 'Name', cell: (o) => (o.client_id ? <Link href={`/back-office/clients/${o.client_id}`}>{o.name}</Link> : o.name) }, { name: 'Date of birth', cell: (o) => o.born_on && fullDay(o.born_on) },
          { name: 'Citizenship', cell: (o) => countryName(o.country) }, { name: 'Share', right: true, cell: (o) => o.share && `${o.share}%` }, { name: 'Decides', cell: (o) => (o.controls ? 'Yes' : 'No') },
        ]} />
      )}
    </>
  );
}
