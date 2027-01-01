'use client';

import Link from 'next/link';
import { useEffect, useMemo, useState } from 'react';
import { ChevronDown, ChevronUp, Trash2 } from 'lucide-react';
import { Button, Card, Chip, Fields, Note, PageHead, Table, TextArea, TextField } from '@binas/ui-web';
import { core } from '@binas/staff-web/core';
import { corrected } from '@binas/staff-web/correcting';
import { useForm, useFresh, useLoad, useSaving } from '@binas/staff-web/data';
import { useRights } from '@binas/staff-web/me';
import { iconOf } from '@binas/staff-web/menus/icons';
import { Form, fullTime, Loaded, Went } from '@binas/staff-web/parts';
import { ItemForm } from './item';
import { Preview } from './preview';
import { addTo, flat, itemAt, itemOf, menusHome, nameOf, newKey, placeOf, portals, removeAt, replaceAt, saveMenu, swapAt, tidy, type At, type Full, type Item, type Name } from './words';

export function Editor({ menu }: { menu: Name }) {
  const now = useLoad(`menu ${menu}`, (signal) => core.GET('/menus/{menu}', { params: { path: { menu } }, signal }));
  useFresh(now.again);
  return <Loaded from={now}>{(of) => <Menu key={of.newest} of={of} done={now.again} />}</Loaded>;
}

const draftOf = (menu: Name) => `binas-menu-${menu}`;
type Draft = { number: number; items: Item[] };
/** Changes that were not sent yet stay on this computer, as long as nobody published another version. */
function readDraft(of: Full): Item[] | undefined {
  try {
    const draft = JSON.parse(localStorage.getItem(draftOf(of.menu.menu)) ?? 'null') as Draft | null;
    return draft?.number === of.newest ? draft.items : undefined;
  } catch { return undefined; }
}

function Menu({ of, done }: { of: Full; done: () => void }) {
  const { menu, name } = of.menu;
  const { makes } = useRights();
  const address = `/menus/${menu}/versions`;
  const correcting = !!corrected(saveMenu, address);
  const [kept] = useState(() => (correcting ? undefined : readDraft(of)));
  const { f, set } = useForm({ items: kept ?? of.items, note: '', starts_at: '' }, saveMenu, address);
  const [at, setAt] = useState<At>(() => (portals.includes(menu) ? [0, 0] : [0]));
  const saving = useSaving();
  const changed = useMemo(() => JSON.stringify(f.items.map(tidy)) !== JSON.stringify(of.items.map(tidy)), [f.items, of.items]);
  useEffect(() => {
    if (correcting) return;
    if (changed) localStorage.setItem(draftOf(menu), JSON.stringify({ number: of.newest, items: f.items } satisfies Draft));
    else localStorage.removeItem(draftOf(menu));
  }, [changed, correcting, f.items, menu, of.newest]);
  // The item that the core does not like is opened.
  const wrong = saving.problem?.field;
  useEffect(() => { const to = itemOf(wrong); if (to) setAt(to); }, [wrong]);

  const x = itemAt(f.items, at);
  const change = (items: Item[], to?: At) => { set('items', items); if (to) setAt(to); };
  const moveTo = (group: At) => {
    if (!x) return;
    const list = addTo(f.items, group, x);
    const there = [...group, (group.length ? itemAt(list, group)?.items : list)!.length - 1];
    const rest = removeAt(list, at);
    change(rest, flat(rest).find((i) => i.x.key === x.key)?.at ?? there);
  };
  const begin = (group: At, kind: Item['opens']) => {
    const key = newKey(f.items, kind === 'group' ? 'group' : 'item');
    const list = addTo(f.items, group, { key, opens: kind, names: { [of.languages[0]!.language]: '' }, icon: kind === 'group' ? 'LayoutGrid' : 'Link', items: kind === 'group' ? [] : undefined });
    change(list, flat(list).find((i) => i.x.key === key)?.at);
  };
  const back = useSaving();
  async function use(number: number) {
    const { data } = await core.GET('/menus/{menu}', { params: { path: { menu }, query: { number } } });
    const body = { number: of.newest, note: number ? `Back to version ${number}` : 'Back to the menu as it came', items: data?.items ?? [] };
    if (data && await back.save(body, (header) => core.POST('/menus/{menu}/versions', { params: { path: { menu }, header }, body }))) done();
  }
  const not = of.screens.filter((s) => !flat(f.items).some((i) => i.x.opens === 'screen' && i.x.screen === s.screen));
  const may = makes(saveMenu);
  return (
    <div className="stack">
      <PageHead title={`Menu: ${name}`} crumb={<Link href={menusHome}>Menus</Link>} />
      {of.menu.waits && <Note tone="wait">Request {of.menu.waits.number} about this menu waits for a second person.</Note>}
      {of.menu.next && <Note>Version {of.menu.next.number} begins on {fullTime(of.menu.next.starts_at)}. A version that is published now takes its place.</Note>}
      {changed && may && !saving.sent && (
        <Note tone="wait"><span className="row"><span>Nobody else sees your changes yet. They are kept on this computer until you send them.</span><Button onClick={() => { change(of.items, [0]); set('note', ''); }}>Throw them away</Button></span></Note>
      )}
      <div className="home">
        <div className="stack">
          <Card title="Items" right={<span className="soft">{of.menu.number ? `Version ${of.menu.number}` : 'As it came'}</span>}>
            <ol className="menu-tree">
              {flat(f.items).map(({ at: place, x: item }) => {
                const Icon = iconOf(item.icon);
                const here = place.join() === at.join();
                const last = ((place.length > 1 ? itemAt(f.items, place.slice(0, -1))?.items : f.items)?.length ?? 0) - 1;
                return (
                  <li key={item.key} style={{ paddingInlineStart: (place.length - 1) * 26 }}>
                    <button type="button" className="menu-link" aria-pressed={here} onClick={() => setAt(place)}>
                      <span><Icon size={18} aria-hidden /> {nameOf(item)}</span>
                      <small>{[item.who && Object.values(item.who).some((v) => (Array.isArray(v) ? v.length : v)) ? 'not for everybody' : '', of.screens.find((s) => s.screen === item.screen)?.waits ? 'comes later' : ''].filter(Boolean).join(', ')}</small>
                    </button>
                    {may && (
                      <>
                        <Button aria-label={`Move ${nameOf(item)} up`} disabled={place.at(-1) === 0} onClick={() => change(swapAt(f.items, place, -1), here ? [...place.slice(0, -1), place.at(-1)! - 1] : [0])}><ChevronUp size={18} aria-hidden /></Button>
                        <Button aria-label={`Move ${nameOf(item)} down`} disabled={place.at(-1) === last} onClick={() => change(swapAt(f.items, place, 1), here ? [...place.slice(0, -1), place.at(-1)! + 1] : [0])}><ChevronDown size={18} aria-hidden /></Button>
                        <Button aria-label={`Remove ${nameOf(item)}`} onClick={() => change(removeAt(f.items, place), [0])}><Trash2 size={18} aria-hidden /></Button>
                      </>
                    )}
                  </li>
                );
              })}
            </ol>
            {may && (
              <div className="row">
                <Button onClick={() => begin(x?.opens === 'group' ? at : at.slice(0, -1), 'screen')} disabled={portals.includes(menu) && f.items.length === 0}>Add an item{x && (x.opens === 'group' || at.length > 1) ? ` to ${nameOf(x.opens === 'group' ? x : itemAt(f.items, at.slice(0, -1))!)}` : ''}</Button>
                <Button onClick={() => begin([], 'group')}>Add a group</Button>
              </div>
            )}
            {not.length > 0 && <p className="soft">Not in the menu: {not.map((s) => s.name).join(', ')}.</p>}
          </Card>
          {x && <Card title={nameOf(x)}><fieldset className="only-look" disabled={!may}><ItemForm key={x.key} of={of} items={f.items} at={at} x={x} set={(next) => set('items', replaceAt(f.items, at, next))} moveTo={moveTo} problem={(field) => saving.at(`${placeOf(at)}.${field}`)} /></fieldset></Card>}
          <Form title="Publish" right={saveMenu} saving={saving} wrong={!changed && !correcting} fields={['note', 'starts_at', ...(itemOf(wrong) ? [wrong!] : [])]} onSave={async () => {
            if (!f.note.trim()) return saving.miss('note');
            const body = { number: of.newest, note: f.note.trim(), starts_at: f.starts_at ? new Date(f.starts_at).toISOString() : undefined, items: f.items.map(tidy) };
            if (await saving.save(body, (header) => core.POST('/menus/{menu}/versions', { params: { path: { menu }, header }, body }))) done();
          }}>
            <Fields><TextField label="Begins" type="datetime-local" value={f.starts_at.length > 16 ? '' : f.starts_at} onChange={(e) => set('starts_at', e.target.value)} hint="Empty: as soon as it is approved" problem={saving.at('starts_at')} /></Fields>
            <TextArea label="What changes and why" required maxLength={300} value={f.note} onChange={(e) => set('note', e.target.value)} problem={saving.at('note')} />
            {itemOf(wrong) && <Note tone="bad">{nameOf(itemAt(f.items, itemOf(wrong)!) ?? f.items[0]!)}: {saving.problem!.text}</Note>}
            <p className="soft">The menu only shows. Rights and limits are checked again for everything that somebody does.</p>
          </Form>
        </div>
        <div className="stack">
          <Card title="Preview"><Preview of={of} items={f.items.map(tidy)} /></Card>
          {of.not_translated.length > 0 && (
            <Card title="Without a translation">
              <p className="soft">These show {of.languages[0]!.name} instead.</p>
              <ul className="file-list">{of.not_translated.slice(0, 12).map((n) => <li key={n.key}><strong>{n.name}</strong><br /><small>{n.languages.join(', ')}</small></li>)}</ul>
              {of.not_translated.length > 12 && <p className="soft">And {of.not_translated.length - 12} more.</p>}
            </Card>
          )}
        </div>
      </div>
      <Card title="Older versions">
        <Went saving={back} />
        <Table label="Versions" rows={[...of.versions, { number: 0, note: 'The menu as it came', starts_at: '', made_at: '', now: of.menu.number === 0 }]} rowKey={(v) => String(v.number)} columns={[
          { name: 'Version', cell: (v) => <>{v.number || 'First'} {v.now && <Chip tone="good">Now</Chip>}</> },
          { name: 'Since', cell: (v) => (v.starts_at ? fullTime(v.starts_at) : 'The beginning') },
          { name: 'What changed', cell: (v) => v.note },
          ...(may ? [{ name: '', cell: (v: { number: number; now: boolean }) => (v.now ? null : <Button aria-label={`Use ${v.number ? `version ${v.number}` : 'the first version'} again`} disabled={back.busy} onClick={() => use(v.number)}>Use again</Button>) }] : []),
        ]} />
      </Card>
    </div>
  );
}
