'use client';

import { useEffect } from 'react';
import { Button, Card, Chip, PageHead } from '@binas/ui-web';
import { core, newNotice } from '../../../core';
import { useLoad, usePages } from '../../../shared/data';
import { useMe } from '../../../shared/me';
import { fullTime, Loaded } from '../../../shared/parts';

export function Notifications() {
  const { me, again } = useMe();
  const pages = usePages('notices');
  const list = useLoad(pages.cursor ?? '', (signal) => core.GET('/me/notices', { params: { query: { cursor: pages.cursor } }, signal }));
  const reload = list.again;
  useEffect(() => { addEventListener(newNotice, reload); return () => removeEventListener(newNotice, reload); }, [reload]);
  return (
    <>
      <PageHead title="Notifications">
        <Button disabled={!me?.unread} onClick={() => void core.POST('/me/notices').then(() => { reload(); again(); })}>Mark all as read</Button>
      </PageHead>
      <Loaded from={list}>
        {({ items, next }) => items.length === 0 ? <Card><p>Nothing here yet. News about your account and alerts come here.</p></Card> : (
          <>
            <Card>
              <ul className="notices">
                {items.map((n) => (
                  <li key={n.id}>
                    <div><strong>{n.title}</strong> {!n.read && <Chip>New</Chip>}</div>
                    <p>{n.text}</p>
                    <small className="soft">{fullTime(n.created_at)}</small>
                  </li>
                ))}
              </ul>
            </Card>
            {(pages.previous || next) && <div className="row"><Button disabled={!pages.previous} onClick={pages.previous}>Newer</Button><Button disabled={!next} onClick={pages.next(next)}>Older</Button></div>}
          </>
        )}
      </Loaded>
    </>
  );
}
