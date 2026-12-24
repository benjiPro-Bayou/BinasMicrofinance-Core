'use client';

import { Building2, CalendarDays, Coins, CreditCard, Globe, KeyRound, Landmark, Users } from 'lucide-react';
import { PageHead, Tiles } from '@binas/ui-web';

export function AllOrganization() {
  const at = '/administration';
  return (
    <>
      <PageHead title="All organization" crumb="Organization" />
      <Tiles items={[
        { icon: Building2, name: 'Offices', note: 'Districts, branches and levels', href: `${at}/offices` },
        { icon: Users, name: 'Employees', note: 'Staff and loan officers', href: `${at}/employees` },
        { icon: Globe, name: 'Countries', note: 'Languages, tax, ID types', href: `${at}/countries` },
        { icon: Coins, name: 'Currencies', note: 'Base, group and foreign', href: `${at}/currencies` },
        { icon: CalendarDays, name: 'Working days and holidays', note: 'When payments fall due', href: `${at}/all-organization/calendar` },
        { icon: Landmark, name: 'Funds', note: 'Money sources', href: `${at}/all-organization/funds` },
        { icon: CreditCard, name: 'Payment types', note: 'Cash, bank, mobile money', href: `${at}/all-organization/payment-types` },
        { icon: KeyRound, name: 'Password rules', note: 'Length, age and codes', href: `${at}/all-organization/password-rules` },
      ]} />
    </>
  );
}
