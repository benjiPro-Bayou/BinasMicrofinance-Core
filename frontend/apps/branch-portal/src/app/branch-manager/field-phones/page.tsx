import type { Metadata } from 'next';
import { FieldPhones } from '@binas/staff-web/field/phones';

export const metadata: Metadata = { title: 'Field phones' };
export default function Page() { return <FieldPhones />; }
