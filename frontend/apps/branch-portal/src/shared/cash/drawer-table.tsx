import Link from 'next/link';
import { Chip, Table } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { money } from '@binas/staff-web/amounts';
import type { Problem } from '@binas/staff-web/problems';

type Drawer = Schemas['CashDrawer'];

export const DrawerState = ({ of: d }: { of: Drawer }) => d.status === 'disabled' ? <Chip tone="off">Switched off</Chip> : d.turn ? <Chip tone="good">Open</Chip> : <Chip tone="off">Closed</Chip>;
const each = (d: Drawer, show: (c: Schemas['CashAmount']) => string) => d.turn?.cash.map((c) => <div key={c.currency}>{show(c)}</div>);

/** The drawers of an office with the cash of today. */
export const Drawers = ({ from, linked }: { from: { data?: { items?: Drawer[] }; problem?: Problem }; linked?: boolean }) => (
  <Table label="Drawers" rows={from.data?.items} rowKey={(d) => d.id} problem={from.problem?.text} empty="This office has no drawer yet." columns={[
    { name: 'Drawer', cell: (d) => linked ? <Link href={`/supervisor/tellers/${d.id}`}>{d.name}</Link> : d.name },
    { name: 'Cashier today', cell: (d) => d.turn?.cashier.name ?? (d.cashiers.map((c) => c.user.name).join(', ') || 'Nobody') },
    { name: 'In', right: true, cell: (d) => each(d, (c) => money({ currency: c.currency, amount: c.in })) },
    { name: 'Out', right: true, cell: (d) => each(d, (c) => money({ currency: c.currency, amount: c.out })) },
    { name: 'Now', right: true, cell: (d) => each(d, money) },
    { name: 'Status', cell: (d) => <><DrawerState of={d} />{d.turn?.cash.some((c) => c.over) && <> <Chip tone="wait">Too much cash</Chip></>}{d.waits && <> <Chip tone="wait">A change waits</Chip></>}</> },
  ]} />
);
