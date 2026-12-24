'use client';

import { AlarmClock, Banknote, Boxes, CalendarClock, ChartNoAxesColumn, CircleDollarSign, Gem, Handshake, Landmark, Layers, Percent, PiggyBank, Receipt, Repeat, Scale, Search, ShieldAlert, Umbrella, type LucideIcon } from 'lucide-react';
import { PageHead, Tiles } from '@binas/ui-web';
import { useRights } from '@binas/staff-web/me';
import { kinds, kindsOf, placeOfKind, rightOf } from '@binas/staff-web/settings/kinds';

const icons: Record<string, LucideIcon> = {
  loan: Banknote, savings: PiggyBank, fixed_deposit: CalendarClock, recurring_deposit: Repeat, share: ChartNoAxesColumn, charge: Receipt, tax_component: Percent, tax_group: Layers, floating_rate: Scale, transfer_fee: CircleDollarSign,
  delinquency_range: AlarmClock, delinquency_bucket: Boxes, provisioning: Umbrella, collateral_type: Gem, breach_rule: ShieldAlert, product_mix: Layers, loan_originator: Handshake, credit_bureau: Search,
};

export function AllProducts() {
  const { sees } = useRights();
  return (
    <>
      <PageHead title="All products" crumb="Products" />
      <Tiles items={kindsOf('product', 'price', 'risk').filter((k) => sees(rightOf(k, 'view'))).map((k) => ({ icon: icons[k] ?? Landmark, name: kinds[k]![1], note: kinds[k]![2], href: placeOfKind(k) }))} />
    </>
  );
}
