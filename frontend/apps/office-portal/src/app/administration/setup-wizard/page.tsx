import type { Metadata } from 'next';
import { SetupWizard } from './setup-wizard';

export const metadata: Metadata = { title: 'Setup wizard' };
export default function Page() {
  return <SetupWizard />;
}
