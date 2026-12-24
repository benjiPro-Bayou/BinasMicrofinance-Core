import type { Metadata } from 'next';
import { SettingLists } from '../../../shared/settings/setting';

export const metadata: Metadata = { title: 'Data tables' };
export default function Page() {
  return <SettingLists title="Data tables" crumb="System" of={['data_table']} />;
}
