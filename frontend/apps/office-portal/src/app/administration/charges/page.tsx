import type { Metadata } from 'next';
import { SettingLists } from '../../../shared/settings/setting';

export const metadata: Metadata = { title: 'Charges' };
export default function Page() {
  return <SettingLists title="Charges" crumb="Products" of={['charge']} />;
}
