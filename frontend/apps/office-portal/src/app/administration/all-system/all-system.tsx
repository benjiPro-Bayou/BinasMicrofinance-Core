'use client';

import { Palette, SlidersHorizontal } from 'lucide-react';
import { PageHead, Tiles } from '@binas/ui-web';

export function AllSystem() {
  return (
    <>
      <PageHead title="All system" crumb="System" />
      <Tiles items={[
        { icon: SlidersHorizontal, name: 'Configuration', note: 'Switches and the business date', href: '/administration/all-system/configuration' },
        { icon: Palette, name: 'Theme', note: 'Logo and colors', href: '/administration/theme' },
      ]} />
    </>
  );
}
