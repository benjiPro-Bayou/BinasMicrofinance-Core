'use client';

import { Palette, Server, SlidersHorizontal, Webhook } from 'lucide-react';
import { PageHead, Tiles } from '@binas/ui-web';

export function AllSystem() {
  return (
    <>
      <PageHead title="All system" crumb="System" />
      <Tiles items={[
        { icon: SlidersHorizontal, name: 'Configuration', note: 'Switches and the business date', href: '/administration/all-system/configuration' },
        { icon: Server, name: 'External services', note: 'SMS, email and file storage', href: '/administration/all-system/external-services' },
        { icon: Webhook, name: 'Hooks', note: 'Tell other systems about events', href: '/administration/all-system/hooks' },
        { icon: Palette, name: 'Theme', note: 'Logo and colors', href: '/administration/theme' },
      ]} />
    </>
  );
}
