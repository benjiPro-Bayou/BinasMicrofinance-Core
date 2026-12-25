'use client';

import type { ReactNode } from 'react';
import { ButtonLink, Note } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { Loaded } from '@binas/staff-web/parts';
import { useMyDrawer } from './data';

type Mine = Schemas['MyDrawer'];

/** For pages that need an open drawer. Without one they say where to open it. */
export function WithDrawer({ from, children }: { from: ReturnType<typeof useMyDrawer>; children: (turn: Schemas['CashTurn'], mine: Mine) => ReactNode }) {
  return (
    <Loaded from={from}>{(mine) => mine.turn ? children(mine.turn, mine) : (
      <>
        <Note>Your drawer is closed. Open it first.</Note>
        <div className="row"><ButtonLink look="main" href="/teller">My drawer</ButtonLink></div>
      </>
    )}</Loaded>
  );
}
