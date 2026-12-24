import type { Metadata } from 'next';
import { SettingLists } from '../../../shared/settings/setting';

export const metadata: Metadata = { title: 'Savings products' };
export default function Page() {
  return <SettingLists title="Savings products" crumb="Products" of={['savings']} />;
}
