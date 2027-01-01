import type { Metadata } from 'next';
import { NewForm } from '../../../../../shared/menus/forms';

export const metadata: Metadata = { title: 'New form' };
export default function Page() { return <NewForm />; }
