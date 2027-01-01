'use client';

import { Dashboard } from '@binas/staff-web/reports';

export const Home = () => <Dashboard title="Accounting" fits={(r) => r.area === 'accounting'} />;
