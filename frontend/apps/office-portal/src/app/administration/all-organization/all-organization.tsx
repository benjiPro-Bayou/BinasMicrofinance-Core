'use client';

import { Building2, CalendarDays, Coins, CreditCard, FileUp, Globe, KeyRound, Landmark, Users } from 'lucide-react';
import { PageHead, Tiles } from '@binas/ui-web';
import { useRights } from '@binas/staff-web/me';

export function AllOrganization() {
  const { sees } = useRights();
  const at = '/administration';
  return (
    <>
      <PageHead title="All organization" crumb="Organization" />
      <Tiles items={[
        { icon: Building2, name: 'Offices', note: 'Districts, branches and levels', href: `${at}/offices`, sees: 'organisation.office.view' },
        { icon: Users, name: 'Employees', note: 'Staff and loan officers', href: `${at}/employees`, sees: 'organisation.employee.view' },
        { icon: Globe, name: 'Countries', note: 'Languages, tax, ID types', href: `${at}/countries`, sees: 'organisation.country.view' },
        { icon: Coins, name: 'Currencies', note: 'Base, group and foreign', href: `${at}/currencies`, sees: 'organisation.currency.view' },
        { icon: CalendarDays, name: 'Working days and holidays', note: 'When payments fall due', href: `${at}/all-organization/calendar`, sees: 'organisation.holiday.view' },
        { icon: Landmark, name: 'Funds', note: 'Money sources', href: `${at}/all-organization/funds`, sees: 'organisation.fund.view' },
        { icon: CreditCard, name: 'Payment types', note: 'Cash, bank, mobile money', href: `${at}/all-organization/payment-types`, sees: 'organisation.payment_type.view' },
        { icon: KeyRound, name: 'Password rules', note: 'Length, age and codes', href: `${at}/all-organization/password-rules`, sees: 'access.setting.view' },
        { icon: FileUp, name: 'Bulk import', note: 'Old data from Excel and CSV', href: `${at}/all-organization/bulk-import`, sees: 'imports.file.view' },
      ].filter((t) => sees(t.sees))} />
    </>
  );
}
