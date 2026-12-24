'use client';

import { Palette, Server, SlidersHorizontal, Webhook } from 'lucide-react';
import { PageHead, Tiles } from '@binas/ui-web';
import { useRights } from '../../../shared/me';

export function AllSystem() {
  const { sees } = useRights();
  return (
    <>
      <PageHead title="All system" crumb="System" />
      <Tiles items={[
        { icon: SlidersHorizontal, name: 'Configuration', note: 'Switches and the business date', href: '/administration/all-system/configuration', sees: 'organisation.setting.view' },
        { icon: Server, name: 'External services', note: 'SMS, email and file storage', href: '/administration/all-system/external-services', sees: 'messages.connection.view' },
        { icon: Webhook, name: 'Hooks', note: 'Tell other systems about events', href: '/administration/all-system/hooks', sees: 'messages.hook.view' },
        { icon: Palette, name: 'Theme', note: 'Logo and colors', href: '/administration/theme' },
      ].filter((t) => !t.sees || sees(t.sees))} />
    </>
  );
}
