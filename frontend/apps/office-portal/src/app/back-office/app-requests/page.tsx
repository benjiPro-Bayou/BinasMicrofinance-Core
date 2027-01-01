import type { Metadata } from 'next';
import { AppRequests } from '../../../shared/app-requests/list';

export const metadata: Metadata = { title: 'Requests from the app' };
export default function Page() {
  return <AppRequests />;
}
