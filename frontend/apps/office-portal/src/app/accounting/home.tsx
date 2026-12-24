'use client';

import { Dashboard } from '../../shared/reports';

export const Home = () => <Dashboard title="Accounting" fits={(r) => r.area === 'accounting'} />;
