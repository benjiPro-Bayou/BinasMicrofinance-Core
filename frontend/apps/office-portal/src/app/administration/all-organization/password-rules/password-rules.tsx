'use client';

import Link from 'next/link';
import { CheckField, Fields, Note, PageHead } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { useForm } from '../../../../shared/data';
import { Form, Loaded } from '../../../../shared/parts';
import { NumberField, useSecurity } from '../../../../shared/security';

export function PasswordRules() {
  const security = useSecurity();
  return (
    <>
      <PageHead title="Password rules" crumb={<Link href="/administration/all-organization">All organization</Link>} />
      <Loaded from={security.loaded}>{(s) => <Rules key={s.version} settings={s} security={security} />}</Loaded>
      <Note>A password alone never opens the portal. A 6 digit code is always needed too, by SMS or from an authenticator app. The rest of the rules is in <Link href="/administration/security-settings">Security settings</Link>.</Note>
    </>
  );
}

function Rules({ settings, security }: { settings: Schemas['SecuritySettings']; security: ReturnType<typeof useSecurity> }) {
  const { f, set } = useForm(settings.rules.password);
  return (
    <Form right="access.setting.save" saving={security.saving} fields={[]} onSave={() => void security.save(settings.version, { ...settings.rules, password: f })}>
      <Fields>
        <NumberField label="Shortest length" unit="characters" least={10} most={64} value={f.shortest} onChange={(n) => set('shortest', n)} />
        <NumberField label="Cannot repeat the last" unit="passwords" least={0} most={20} value={f.not_last} onChange={(n) => set('not_last', n)} />
        <NumberField label="Ends after" unit="days" least={0} most={730} value={f.ends_after_days} onChange={(n) => set('ends_after_days', n)} hint="0 means never" />
        <NumberField label="A code that the user asked for works" unit="minutes" least={5} most={60} value={f.own_code_minutes} onChange={(n) => set('own_code_minutes', n)} />
        <NumberField label="A code from an administrator works" unit="hours" least={1} most={72} value={f.given_code_hours} onChange={(n) => set('given_code_hours', n)} />
        <CheckField label="Needs a number" checked={f.number} onChange={(e) => set('number', e.target.checked)} />
        <CheckField label="Needs a symbol" checked={f.symbol} onChange={(e) => set('symbol', e.target.checked)} />
      </Fields>
      <p className="soft">New rules hold for the next new password. These stay as they are: common passwords and passwords with the own name are refused, administrators cannot reset with a code alone, and a new phone number cannot reset for 24 hours.</p>
    </Form>
  );
}
