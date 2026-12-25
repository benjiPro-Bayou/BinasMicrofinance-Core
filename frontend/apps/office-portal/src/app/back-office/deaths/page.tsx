import type { Metadata } from 'next';
import { Deaths } from '../../../shared/deaths/list';

export const metadata: Metadata = { title: 'Deaths' };
export default function Page() {
  return <Deaths />;
}
