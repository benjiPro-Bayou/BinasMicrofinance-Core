import type { Metadata } from 'next';
import { SettingLists } from '../../../shared/settings/setting';

export const metadata: Metadata = { title: 'Share products' };
export default function Page() {
  return <SettingLists title="Share products" crumb="Products" of={['share']} />;
}
