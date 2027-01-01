'use client';

import { Reports } from '@binas/staff-web/pages/reports';

export const ReportsHere = ({ tab }: { tab?: string }) => <Reports at="/back-office/reports" tab={tab} one={(id) => `/back-office/one-report?report=${id}`} />;
