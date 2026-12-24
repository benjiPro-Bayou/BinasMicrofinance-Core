import type { Metadata } from 'next';
import { SettingLists } from '../../../shared/settings/setting';

export const metadata: Metadata = { title: 'Loan products' };
export default function Page() {
  return <SettingLists title="Loan products" crumb="Products" of={['loan']} />;
}
