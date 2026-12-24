import type { Metadata } from 'next';
import { PasswordRules } from './password-rules';

export const metadata: Metadata = { title: 'Password rules' };
export default function Page() {
  return <PasswordRules />;
}
