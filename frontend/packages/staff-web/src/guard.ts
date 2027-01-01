import type { NextRequest } from 'next/server';
import { guard as guarded } from '@binas/ui-web/guard';

export const guard = (request: NextRequest) => guarded(request);
