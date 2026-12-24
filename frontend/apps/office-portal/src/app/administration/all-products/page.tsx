import type { Metadata } from 'next';
import { AllProducts } from './all-products';

export const metadata: Metadata = { title: 'All products' };
export default function Page() {
  return <AllProducts />;
}
