import type { Metadata } from 'next';
import { AccessReview } from './access-review';

export const metadata: Metadata = { title: 'Access review' };
export default function Page() {
  return <AccessReview />;
}
