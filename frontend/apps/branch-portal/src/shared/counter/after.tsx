'use client';

import Link from 'next/link';
import type { ReactNode } from 'react';
import { Button, ButtonLink, Card, Chip, Details, Note } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { amount } from '@binas/staff-web/amounts';
import { core } from '@binas/staff-web/core';
import { useFresh, useLoad } from '@binas/staff-web/data';
import { fullTime, Loaded } from '@binas/staff-web/parts';
import { stateOf } from '@binas/staff-web/requests';
import { paymentOf, receiptPage } from './data';

/** What a teller does with the cash: it comes in, it goes out, or none moves. */
export type Way = 'in' | 'out' | 'none';
const before: Record<Way, string> = {
  in: 'Keep the cash and the slip in front of you. The account changes only after the approval.', out: 'Do not pay the cash yet.', none: 'Nothing changes until the approval.',
};
const now: Record<Way, string> = { in: 'It is booked. Print the receipt now.', out: 'Pay the cash now and print the receipt.', none: 'It is booked. Print the receipt now.' };

/** A payment that waits for a second person, while the client stands at the counter. It changes by itself once somebody answers. */
export function Waiting({ sent, way, back, next, find = paymentOf, page = receiptPage }: {
  sent: Schemas['Waits']; way: Way; back: () => void; next: () => void;
  /** Finds what came of the request, and the page with its receipt. */
  find?: typeof paymentOf; page?: (id: string) => string;
}) {
  const request = useLoad(sent.request_id, async (signal) => {
    const asked = await core.GET('/requests/{id}', { params: { path: { id: sent.request_id } }, signal });
    if (asked.data?.request.state !== 'approved') return { ...asked, data: asked.data && { full: asked.data, payment: undefined } };
    const { data, error } = await find(sent.request_id, signal);
    return { error, data: data && { full: asked.data, payment: data.items[0] } };
  });
  useFresh(request.again);
  return <Loaded from={request}>{({ full, payment }) => <State full={full} payment={payment && page(payment.id)} way={way} back={back} next={next} />}</Loaded>;
}

function State({ full: { request: r, who, history }, payment, way, back, next }: { full: Schemas['ApprovalFull']; payment?: string; way: Way; back: () => void; next: () => void }) {
  const [state, tone] = stateOf(r);
  const reason = history.findLast((h) => h.what === 'sent_back' || h.what === 'rejected')?.reason;
  const mine = `/teller/to-check/${r.id}`;
  let say: ReactNode;
  if (r.state === 'waiting') say = <Note tone="wait">{before[way]}</Note>;
  else if (payment) say = <Note tone="good">{now[way]}</Note>;
  else say = <Note tone="bad">{reason ? `Reason: ${reason}` : 'Nothing was booked.'}{way === 'in' && ' Give the cash back to the client if it does not go on.'}</Note>;
  return (
    <Card title={`Request ${r.number}`} right={<Chip tone={tone}>{state}</Chip>}>
      <div aria-live="polite">{say}</div>
      <Details items={[['What', r.action_text], ...(r.amount ? [['Amount', <span key="a" className="num">{amount(r.amount)}</span>] as [string, ReactNode]] : []), ['Sent', fullTime(r.asked_at)], ['Who must agree', who.join(' and ')]]} />
      <div className="row">
        {payment ? <ButtonLink look="main" href={payment}>{way === 'out' ? 'Paid, now the receipt' : 'Receipt'}</ButtonLink>
          : r.state === 'sent_back' ? <ButtonLink look="main" href={mine}>Correct it</ButtonLink>
            : r.state === 'waiting' && <ButtonLink href={mine}>Look at it or take it back</ButtonLink>}
        <Button onClick={next}>Serve the next client</Button>
        {r.state === 'rejected' && <Button onClick={back}>Back to the form</Button>}
      </div>
      {r.state === 'waiting' && <p className="soft">This changes by itself. You also find it at <Link href="/teller/to-check">My requests</Link>.</p>}
    </Card>
  );
}
