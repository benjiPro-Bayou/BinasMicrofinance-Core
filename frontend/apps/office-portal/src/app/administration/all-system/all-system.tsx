'use client';

import { FormInput, KeyRound, PanelLeft, ListChecks, Palette, ClipboardList, Table2, Server, SlidersHorizontal, Webhook } from 'lucide-react';
import { PageHead, Tiles } from '@binas/ui-web';
import { useRights } from '@binas/staff-web/me';

export function AllSystem() {
  const { sees } = useRights();
  return (
    <>
      <PageHead title="All system" crumb="System" />
      <Tiles items={[
        { icon: SlidersHorizontal, name: 'Configuration', note: 'Switches and the business date', href: '/administration/all-system/configuration', sees: 'organisation.setting.view' },
        { icon: Server, name: 'External services', note: 'SMS, email and file storage', href: '/administration/all-system/external-services', sees: 'messages.connection.view' },
        { icon: Webhook, name: 'Hooks', note: 'Tell other systems about events', href: '/administration/all-system/hooks', sees: 'messages.hook.view' },
        { icon: KeyRound, name: 'Other systems', note: 'Their keys and what they can do', href: '/administration/all-system/other-systems', sees: 'access.system.view' },
        { icon: PanelLeft, name: 'Menus', note: 'What each portal and channel shows, and to whom', href: '/administration/all-system/menus', sees: 'menus.menu.view' },
        { icon: FormInput, name: 'Forms of billers', note: 'What a payer fills in', href: '/administration/all-system/forms', sees: 'menus.form.view' },
        { icon: Table2, name: 'Data tables', note: 'Your own extra fields', href: '/administration/data-tables', sees: 'products.form.view' },
        { icon: ListChecks, name: 'Codes', note: 'Values to choose from', href: '/administration/all-system/lists/code_list', sees: 'products.form.view' },
        { icon: ClipboardList, name: 'Surveys', note: 'Questions with a score', href: '/administration/all-system/lists/survey', sees: 'products.form.view' },
        { icon: Palette, name: 'Theme', note: 'Logo and colors', href: '/administration/theme' },
      ].filter((t) => !t.sees || sees(t.sees))} />
    </>
  );
}
