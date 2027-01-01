'use client';

import Link from 'next/link';
import { useState } from 'react';
import { ButtonLink, Card, Chip, Fields, FindField, Note, PageHead, SelectField, Table, Tabs, type Choice } from '@binas/ui-web';
import { core } from '@binas/staff-web/core';
import { findOffices, useFresh, useLoad } from '@binas/staff-web/data';
import { fullTime, Loaded } from '@binas/staff-web/parts';
import { Preview } from './preview';
import { formsHome, menusHome, system, type Name } from './words';

/** One menu for each portal and channel. */
export function Menus() {
  const list = useLoad('menus', (signal) => core.GET('/menus', { signal }));
  useFresh(list.again);
  return (
    <>
      <PageHead title="Menus" crumb={<Link href={system}>All system</Link>}><ButtonLink href={formsHome}>Forms of billers</ButtonLink></PageHead>
      <Tabs label="Menus" items={[
        { name: 'Menus', content: (
          <>
            <p className="soft">One menu for each portal and channel. A change appears in open apps within minutes, without a new version of the app.</p>
            <Table label="Menus" rows={list.data?.items} rowKey={(m) => m.menu} problem={list.problem?.text} columns={[
              { name: 'Menu', cell: (m) => <Link href={`${menusHome}/${m.menu}`}>{m.name}</Link> },
              { name: 'For', cell: (m) => (m.for === 'staff' ? 'Staff' : 'Clients') },
              { name: 'Items', right: true, cell: (m) => m.pages },
              { name: 'Not used', right: true, cell: (m) => m.not_used },
              { name: 'Version', cell: (m) => (m.number ? `${m.number}, since ${fullTime(m.since!)}` : 'As it came') },
              { name: 'Next', cell: (m) => <>{m.next && <Chip tone="info">Version {m.next.number} on {fullTime(m.next.starts_at)}</Chip>}{m.waits && <Chip tone="wait">Request {m.waits.number} waits</Chip>}{!m.next && !m.waits && 'None'}</> },
            ]} />
          </>
        ) },
        { name: 'Check as a role', content: <AsRole menus={(list.data?.items ?? []).filter((m) => m.for === 'staff')} /> },
      ]} />
    </>
  );
}

/** What somebody with one role at one office finds in a menu now. */
function AsRole({ menus }: { menus: { menu: Name; name: string }[] }) {
  const [menu, setMenu] = useState<Name>('teller');
  const [role, setRole] = useState('');
  const [office, setOffice] = useState<Choice>();
  const full = useLoad(`menu ${menu}`, (signal) => core.GET('/menus/{menu}', { params: { path: { menu } }, signal }));
  return (
    <Card title="Check as a role">
      <Note>This shows what the rules of the menu let through. Pages for which a role has no right are left out of the portal as well.</Note>
      <Fields>
        <SelectField label="Menu" value={menu} onChange={(e) => setMenu(e.target.value as Name)} options={menus.map((m) => ({ value: m.menu, name: m.name }))} />
        <SelectField label="Role" value={role} onChange={(e) => setRole(e.target.value)} options={[{ value: '', name: 'Any role' }, ...(full.data?.roles ?? []).map((r) => ({ value: r.id, name: r.name }))]} />
        <FindField label="Office" value={office} onChange={setOffice} find={findOffices} />
      </Fields>
      <Loaded from={full}>{(of) => <Preview of={of} items={of.items} as={{ role_id: role || undefined, office_id: office?.id }} />}</Loaded>
    </Card>
  );
}
