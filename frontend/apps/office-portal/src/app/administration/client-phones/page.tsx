import type { Metadata } from 'next';
import { ClientPhones } from '../../../shared/phones/list';

export const metadata: Metadata = { title: 'Client phones' };
export default function Page() { return <ClientPhones />; }
