import type { Metadata } from 'next';
import { SettingLists } from '../../../shared/settings/setting';

export const metadata: Metadata = { title: 'Deposits' };
export default function Page() {
  return <SettingLists title="Deposits" crumb="Products" of={['fixed_deposit', 'recurring_deposit']} />;
}
