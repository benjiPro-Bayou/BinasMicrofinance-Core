'use client';

import { Dashboard } from '@binas/staff-web/reports';

export const Home = () => <Dashboard title="Back office" fits={(r) => r.area !== 'accounting'} />;
