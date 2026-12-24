'use client';

import Link from 'next/link';
import { BadgePercent, BookOpen, Building, Building2, FileSpreadsheet, HandCoins, ListTree, Lock, PiggyBank, Repeat, Scale, UserCog, UserPlus, Users, UsersRound, ChartPie, type LucideIcon } from 'lucide-react';
import { Note, PageHead, Tiles } from '@binas/ui-web';
import { Loaded } from '@binas/staff-web/parts';
import { Files, home, useKinds } from './files';

const icons: Record<string, LucideIcon> = {
  offices: Building2, employees: UserCog, persons: Users, companies: Building, groups: UsersRound, members: UserPlus, chart_of_accounts: ListTree, opening_balances: Scale, journal_entries: BookOpen,
  charge: BadgePercent, loan: HandCoins, savings: PiggyBank, fixed_deposit: Lock, recurring_deposit: Repeat, share: ChartPie,
};

const notes: Record<string, string> = {
  offices: 'Districts and branches', employees: 'Staff and loan officers', chart_of_accounts: 'Ledger accounts and headers',
  persons: 'Clients of an old system', companies: 'With their real owners', groups: 'Groups and centers', members: 'Who belongs to which group',
  opening_balances: 'Sums of each office', journal_entries: 'Of the last 31 days',
};

export function BulkImport() {
  const kinds = useKinds();
  return (
    <>
      <PageHead title="Bulk import" crumb={<Link href="/administration/all-organization">All organization</Link>} />
      <Loaded from={kinds}>{({ items }) => (
        <>
          <Tiles items={items.filter((k) => k.may).map((k) => ({ icon: icons[k.kind] ?? FileSpreadsheet, name: k.name, note: notes[k.kind] ?? 'Come in as drafts', href: `${home}/${k.kind}` }))} />
          {!items.some((k) => k.may) && <Note>You can look at the files, but your role adds none of these records.</Note>}
          <h2>Uploaded files</h2>
          <Files names={Object.fromEntries(items.map((k) => [k.kind, k.name]))} />
          <Note>To move an old system: offices, employees, chart of accounts, products, persons, companies, groups, members, then opening balances. Savings, loans and shares follow with their own pages.</Note>
        </>
      )}</Loaded>
    </>
  );
}
