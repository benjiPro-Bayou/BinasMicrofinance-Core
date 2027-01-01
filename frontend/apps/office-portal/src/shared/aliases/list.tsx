'use client';

import Link from 'next/link';
import { useState } from 'react';
import { Card, CheckField, Fields, Figures, Note, PageHead, SearchBox, SelectField, Table, Tabs, TextArea, TextField, Tools } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { placeOfClient } from '@binas/staff-web/clients/find';
import { core } from '@binas/staff-web/core';
import { useCalm, useForm, useFresh, useLoad, usePages, useSaving } from '@binas/staff-web/data';
import { useRights } from '@binas/staff-web/me';
import { Form, fullTime, Loaded, NewestFirst } from '@binas/staff-web/parts';
import { AliasState, kinds, Listed, listed, options, paysInto, placeOfAlias, proofs, states, type Kind } from './words';

const right = 'aliases.rule.save';

/** Aliases of the whole institution: the rules, all of them, and the national list. */
export function Aliases() {
  const { sees } = useRights();
  const [open, setOpen] = useState(0);
  const tabs = [
    ...(sees('aliases.rule.view') ? [{ name: 'Rules', content: <Rules /> }] : []),
    ...(sees('aliases.alias.view') ? [{ name: 'All aliases', content: <All /> }, { name: 'National list', content: <NationalList /> }] : []),
  ];
  return (
    <>
      <PageHead title="Alias" crumb="Partners" />
      <p className="soft">A short name with which a client is paid, such as a phone number. Clients give themselves aliases in the app, and staff do it on the page of the client.</p>
      <Tabs label="Alias" open={Math.min(open, tabs.length - 1)} onOpen={setOpen} items={tabs} />
    </>
  );
}

function All() {
  const [text, setText] = useState('');
  const [kind, setKind] = useState<Kind | ''>('');
  const [state, setState] = useState<Schemas['AliasState'] | ''>('');
  const [known, setKnown] = useState<Schemas['AliasListedState'] | ''>('');
  const query = { text: useCalm(text) || undefined, kind: kind || undefined, state: state || undefined, listed: known || undefined, limit: 25 };
  const key = `aliases ${JSON.stringify(query)}`;
  const pages = usePages(key);
  const list = useLoad(`${key}${pages.cursor}`, (signal) => core.GET('/aliases', { params: { query: { ...query, cursor: pages.cursor } }, signal }));
  const first = <T extends string>(of: Record<T, [string, unknown]>) => Object.fromEntries((Object.entries(of) as [T, [string, unknown]][]).map(([k, v]) => [k, v[0]])) as Record<T, string>;
  return (
    <>
      <Tools>
        <SearchBox label="Alias or client" value={text} onChange={setText} />
        <SelectField hideLabel label="Type" value={kind} onChange={(e) => setKind(e.target.value as typeof kind)} options={options({ '': 'All types', ...kinds })} />
        <SelectField hideLabel label="Status" value={state} onChange={(e) => setState(e.target.value as typeof state)} options={options({ '': 'All but deleted', ...first(states) })} />
        <SelectField hideLabel label="National list" value={known} onChange={(e) => setKnown(e.target.value as typeof known)} options={options({ '': 'National list: all', ...first(listed) })} />
      </Tools>
      <Table label="Aliases" rows={list.data?.items} rowKey={(a) => a.id} problem={list.problem?.text} empty="No alias fits this search." columns={[
        { name: 'Alias', cell: (a) => <Link href={placeOfAlias(a.id)}>{a.shown}</Link> },
        { name: 'Type', cell: (a) => kinds[a.kind] },
        { name: 'Client', cell: (a) => <Link href={placeOfClient({ kind: 'person', id: a.client.id })}>{a.client.name}</Link> },
        { name: 'Pays into', cell: (a) => <span className="num">{paysInto(a)}</span> },
        { name: 'National list', cell: (a) => <Listed of={a} /> },
        { name: 'Status', cell: (a) => <AliasState of={a} /> },
      ]} />
      {list.data && <NewestFirst pages={pages} next={list.data.next} />}
      <p className="soft">A phone, an email or an ID is found only when it is typed completely.</p>
    </>
  );
}

function NationalList() {
  const now = useLoad('alias list', (signal) => core.GET('/alias-list', { signal }));
  useFresh(now.again);
  return (
    <Loaded from={now}>{(l) => (
      <>
        {!l.partner && <Note>No partner keeps the national list yet. Choose one in the rules. Until then aliases work only between clients of this institution.</Note>}
        <Figures items={[
          { name: 'On the list', value: String(l.listed), note: l.partner?.name }, { name: 'Will be told', value: String(l.waiting) },
          { name: 'Not taken', value: String(l.problems), note: 'Look at them with the filter' }, { name: 'Compared last', value: l.compared_at ? fullTime(l.compared_at) : 'Not yet' },
        ]} />
        <Card title="Always so"><p>The list hears of an alias only after the client agreed. When an alias is paused or deleted, or when the client takes the yes back, it is taken off the list. Each alias is compared with the list once a day. When a client took one to another institution, we leave it alone there.</p></Card>
      </>
    )}</Loaded>
  );
}

function Rules() {
  const now = useLoad('alias rule', (signal) => core.GET('/alias-rule', { signal }));
  return <Loaded from={now}>{(r) => <Rule key={r.version} of={r} done={now.again} />}</Loaded>;
}

type RuleOf = Schemas['AliasRule'];
const numbers = ['shortest', 'longest', 'changes', 'pause_days', 'free_days', 'searches_client', 'searches_staff'] as const;
const shownAs: Record<RuleOf['shown'], string> = { first_name: 'First name, first letters of the others', first_letters: 'First letters only' };
function Rule({ of, done }: { of: RuleOf; done: () => void }) {
  const { sees } = useRights();
  const partners = useLoad('partners for aliases', (signal) => (sees('partners.partner.view') ? core.GET('/partners', { signal }) : Promise.resolve({ data: { items: [] } })));
  const { f, set } = useForm({ kinds: of.kinds, dot: of.dot, letter_first: of.letter_first, shown: of.shown, partner_id: of.partner_id ?? '', forbidden: of.forbidden }, right);
  const typed = useForm(Object.fromEntries(numbers.map((n) => [n, String(of[n])])) as Record<(typeof numbers)[number], string>, right);
  const [words, setWords] = useState(f.forbidden.join(', '));
  const saving = useSaving(right);
  const number = (key: (typeof numbers)[number], label: string, hint?: string) => <TextField label={label} inputMode="numeric" required value={String(typed.f[key])} onChange={(e) => typed.set(key, e.target.value)} problem={saving.at(key)} hint={hint} />;
  const change = (kind: Kind, more: Partial<Schemas['AliasKindRule']>) => set('kinds', f.kinds.map((k) => (k.kind === kind ? { ...k, ...more } : k)));
  const row = (k: Schemas['AliasKindRule'], n: number) => ({
    on: <CheckField label={`${kinds[k.kind]} can be used`} checked={k.allowed} onChange={(e) => change(k.kind, { allowed: e.target.checked })} />,
    most: <TextField hideLabel label={`Most for one client, ${kinds[k.kind]}`} inputMode="numeric" value={String(k.most || '')} onChange={(e) => change(k.kind, { most: parseInt(e.target.value.replace(/\D/g, '') || '0', 10) })} problem={saving.at(`kinds.${n}.most`)} />,
    wide: <CheckField label="May go to the list" checked={k.wide} onChange={(e) => change(k.kind, { wide: e.target.checked })} />,
  });
  return (
    <Form right={right} saving={saving} fields={[...numbers, 'forbidden', 'forbidden.', 'kinds.', 'partner_id']} onSave={async () => {
      const whole = (text: string) => (/^\d+$/.test(String(text).trim()) ? parseInt(text, 10) : -1);
      for (const n of numbers) if (whole(typed.f[n]) < 0) return saving.miss(n);
      const empty = f.kinds.findIndex((k) => !k.most);
      if (empty >= 0) return saving.miss(`kinds.${empty}.most`);
      const body: RuleOf = { version: of.version, kinds: f.kinds, dot: f.dot, letter_first: f.letter_first, shown: f.shown, partner_id: f.partner_id || undefined, forbidden: words.split(/[,\n]/).map((w) => w.trim()).filter(Boolean),
        ...Object.fromEntries(numbers.map((n) => [n, whole(typed.f[n])])) as Record<(typeof numbers)[number], number> };
      if (await saving.save(body, (header) => core.PUT('/alias-rule', { params: { header }, body }))) done();
    }}>
      <Table label="Types of aliases" rows={f.kinds.map((k, n) => ({ k, ...row(k, n) }))} rowKey={(r) => r.k.kind} columns={[
        { name: 'Type', cell: (r) => r.on }, { name: 'Proof', cell: (r) => proofs[r.k.kind] }, { name: 'Most for one client', cell: (r) => r.most }, { name: 'National list', cell: (r) => r.wide },
      ]} />
      <h3>Chosen name</h3>
      <Fields>
        {number('shortest', 'Shortest')}
        {number('longest', 'Longest')}
        <TextArea label="Forbidden words" value={words} onChange={(e) => setWords(e.target.value)} problem={saving.within('forbidden')} hint="With a comma between them. No name can have one of them in it" />
      </Fields>
      <CheckField label="A name can have points" checked={f.dot} onChange={(e) => set('dot', e.target.checked)} />
      <CheckField label="A name begins with a letter" checked={f.letter_first} onChange={(e) => set('letter_first', e.target.checked)} />
      <h3>Use</h3>
      <Fields>
        {number('changes', 'Changes of the account in one day')}
        {number('pause_days', 'Pause after the phone number changes', 'Days')}
        {number('free_days', 'Free for somebody else after it is deleted', 'Days')}
        <SelectField label="Name shown to the sender" value={f.shown} onChange={(e) => set('shown', e.target.value as RuleOf['shown'])} options={options(shownAs)} hint="The name of a company is always shown" />
        {number('searches_client', 'Searches of one client in one day')}
        {number('searches_staff', 'Searches of one employee in one day')}
        <SelectField label="Partner with the national list" value={f.partner_id} onChange={(e) => set('partner_id', e.target.value)} problem={saving.at('partner_id')}
          options={[{ value: '', name: 'None' }, ...(partners.data?.items ?? []).map((p) => ({ value: p.id, name: p.name })), ...(f.partner_id && !partners.data?.items.some((p) => p.id === f.partner_id) ? [{ value: f.partner_id, name: 'The partner of now' }] : [])]} />
      </Fields>
    </Form>
  );
}
