import type { Metadata } from 'next';
import { FormsList } from '../../../../shared/menus/forms';

export const metadata: Metadata = { title: 'Forms of billers' };
export default function Page() { return <FormsList />; }
