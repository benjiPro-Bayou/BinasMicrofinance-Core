'use client';

import { useState } from 'react';
import { Note, Pills, SelectField } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { core } from '@binas/staff-web/core';
import { useCalm, useLoad } from '@binas/staff-web/data';
import { iconOf } from '@binas/staff-web/menus/icons';
import { portals, type Full, type Item, type Shown } from './words';

type As = Partial<Omit<Schemas['MenuPreviewInput'], 'items' | 'language'>>;

/** The menu as the core would give it. The core also says here what is wrong with it. */
export function Preview({ of, items, as = {} }: { of: Full; items: Item[]; as?: As }) {
  const { menu } = of.menu;
  const [language, setLanguage] = useState(of.languages[0]?.language ?? 'en');
  const [size, setSize] = useState<'phone' | 'computer'>(portals.includes(menu) || menu === 'online-banking' ? 'computer' : 'phone');
  const calm = useCalm(JSON.stringify({ items, language, ...as }));
  const shown = useLoad(`preview ${menu} ${calm}`, (signal) => core.POST('/menus/{menu}/preview', { params: { path: { menu } }, body: JSON.parse(calm) as Schemas['MenuPreviewInput'], signal }));
  const [last, setLast] = useState<Schemas['MenuPreview']>();
  if (shown.data && shown.data !== last) setLast(shown.data);
  return (
    <div className="stack">
      <div className="row">
        {menu !== 'ussd' && <Pills label="Size" value={size} onChange={setSize} options={[{ value: 'phone', name: 'Phone' }, { value: 'computer', name: 'Computer' }]} />}
        <SelectField label="Language of the preview" hideLabel value={language} onChange={(e) => setLanguage(e.target.value)} options={of.languages.map((l) => ({ value: l.language, name: l.name }))} />
      </div>
      {shown.problem && <Note tone="bad">{shown.problem.text}</Note>}
      {last && !shown.problem && (menu === 'ussd' ? <Pages of={last.pages} /> : (
        <div className={`menu-preview ${size}`} role="group" aria-label={`Preview for a ${size}`} lang={language}>
          {last.items.length === 0 ? <p className="soft">Nothing is shown.</p> : size === 'computer' ? <Side items={last.items} /> : <Screen items={last.items} />}
        </div>
      ))}
    </div>
  );
}

const Off = ({ of }: { of: Shown }) => (of.off ? <small>{of.off}</small> : null);

/** The groups of a portal with their pages. */
const Side = ({ items }: { items: Shown[] }) => (
  <ul>{items.map((g) => {
    const Icon = iconOf(g.icon);
    return <li key={g.key} className={g.off ? 'off' : undefined}><span><Icon size={18} aria-hidden />{g.name}<Off of={g} /></span>{g.items && <ul>{g.items.map((x) => <li key={x.key} className={x.off ? 'off' : undefined}>{x.name}<Off of={x} /></li>)}</ul>}</li>;
  })}</ul>
);

/** The tiles of an app. */
function Screen({ items }: { items: Shown[] }) {
  const groups = items.filter((x) => x.items);
  const tiles = (list: Shown[]) => <div className="menu-tiles">{list.map((x) => { const Icon = iconOf(x.icon); return <span key={x.key} className={x.off ? 'off' : undefined}><Icon size={22} aria-hidden />{x.name}<Off of={x} /></span>; })}</div>;
  return <>{groups.length < items.length && tiles(items.filter((x) => !x.items))}{groups.map((g) => <div key={g.key}><p>{g.name}</p>{tiles(g.items!)}</div>)}</>;
}

const Pages = ({ of }: { of: Schemas['MenuPreview']['pages'] }) => (
  <div className="stack">{of.map((p, n) => (
    <figure key={n} className="menu-preview ussd"><pre>{p.text}</pre><figcaption>{p.length} of {p.most} signs</figcaption></figure>
  ))}</div>
);
