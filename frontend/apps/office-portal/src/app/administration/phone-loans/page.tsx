import type { Metadata } from 'next';
import { PhoneLoans } from './phone-loans';

export const metadata: Metadata = { title: 'Loans on the phone' };
export default function Page() { return <PhoneLoans />; }
