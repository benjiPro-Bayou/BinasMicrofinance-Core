import type { Metadata } from 'next';
import { FieldWork } from '@binas/staff-web/field/work';

export const metadata: Metadata = { title: 'Field work' };
export default function Page() { return <FieldWork />; }
