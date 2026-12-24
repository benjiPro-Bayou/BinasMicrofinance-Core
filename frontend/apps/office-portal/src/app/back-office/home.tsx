'use client';

import { Dashboard } from '../../shared/reports';

export const Home = () => <Dashboard title="Back office" fits={(r) => r.area !== 'accounting'} />;
