'use client';

import Link from 'next/link';
import { usePathname } from 'next/navigation';
import { useEffect, useState } from 'react';
import { Button, Card, Chip, Confirm, Details, Note, PageHead, TextArea } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { amount } from '../amounts';
import { core, newNotice } from '../core';
import { Changes } from '../changes';
import { FileList } from '../clients/files';
import { TestCode } from '../codes';
import { correct } from '../correcting';
import { useLoad, useSaving } from '../data';
import { fullTime, Loaded, Went } from '../parts';
import { useRights } from '../me';
import { useGo } from '../portal';
import { problemOf } from '../problems';
import { recordName } from '../records';
import { ownRequests, placeOf, stateOf, votesOf } from '../requests';
import { LoanInShort } from '../loans/short';
import { TermsInShort } from '../loans/terms';

type Full = Schemas['ApprovalFull'];
type Answer = Schemas['ApprovalAnswerInput']['answer'];
const events: Record<Schemas['ApprovalEvent']['what'], string> = {
  sent: 'Sent for approval', approved: 'Approved', rejected: 'Rejected', sent_back: 'Sent back', corrected: 'Corrected, see the new request', taken_back: 'Taken back',
  reminded: 'The checkers got a reminder', raised: 'Nobody answered in time, so a higher office was told', ended: 'Ended without an answer', against: 'Voted no', abstained: 'Has no opinion',
};

export function Request({ id }: { id: string }) {
  const request = useLoad(id, (signal) => core.GET('/requests/{id}', { params: { path: { id } }, signal }));
  const again = request.again;
  useEffect(() => { addEventListener(newNotice, again); return () => removeEventListener(newNotice, again); }, [again]);
  const workspace = usePathname().split('/')[1]!;
  // A page of a client can name a request that this person may not open.
  if (request.problem?.code === 'not_found') return (
    <>
      <PageHead title="Request" crumb={<Link href={`/${workspace}/to-check`}>To check</Link>} />
      <Note>You cannot open this request. Only who asked for it, and those who may say yes to it, can see it.</Note>
    </>
  );
  return <Loaded from={request}>{(r) => <Known key={id} full={r} again={again} />}</Loaded>;
}

function Known({ full, again }: { full: Full; again: () => void }) {
  const workspace = usePathname().split('/')[1]!;
  const { request: r } = full;
  const [state, tone] = stateOf(r);
  const [answered, setAnswered] = useState<Schemas['ApprovalAnswered']>();
  const link = (id: string, text: string) => <Link href={`/${workspace}/to-check/${id}`}>{text}</Link>;
  const logo = typeof full.content?.logo === 'string' ? full.content.logo : undefined;
  // Who decides about a loan wants to see its checks and payments too.
  const { sees } = useRights();
  const aboutLoan = sees('loans.application.view') && r.record === 'loans.application' && r.record_id !== undefined && full.lines[0]?.values.some((v) => v.old !== undefined);
  const loan = aboutLoan && workspace === 'back-office';
  return (
    <>
      <PageHead title={`Request ${r.number}`} crumb={<Link href={`/${workspace}/to-check`}>{ownRequests(workspace) ? 'My requests' : 'To check'}</Link>}><Chip tone={tone}>{state}</Chip></PageHead>
      {answered?.state === 'waiting' && <Note tone="good">{r.votes ? 'Your vote is kept. The committee goes on.' : 'You agreed. One more person must agree before it happens.'}</Note>}
      {answered?.code_sent !== undefined && (answered.code_sent
        ? <Note tone="good">A code with 8 digits is on the way to the registered phone.</Note>
        : <Note tone="wait">It is done, but no SMS company took the code. Open the user and send it again later.</Note>)}
      <TestCode code={answered?.test_code} />
      {r.afterwards && r.state === 'waiting' && <Note tone="wait">This was done at once, because it could not wait. Look at it and say whether it was right.</Note>}
      <Card title="Request">
        <Details items={[
          ['Action', r.action_text], ['Record', `${recordName(r.record, r.action)}${r.name ? ` ${r.name}` : ''}`], ['Office', r.office?.name ?? 'Whole institution'],
          ...(r.amount ? [['Amount', <span key="amount" className="num">{amount(r.amount)}</span>] as [string, React.ReactNode]] : []),
          ['Maker', r.maker], ['Made', fullTime(r.asked_at)], ['From', full.origin ?? 'Not known'], ['Note', full.note || 'None'],
          ['Who must agree', new Set(full.who).size < full.who.length ? `${full.who[0]}, ${full.who.length} different persons` : full.who.join(' and ')], ...(r.votes ? [['Votes', votesOf(r)] as [string, string]] : []), ...(full.ends_at && r.state === 'waiting' ? [['Ends without an answer', fullTime(full.ends_at)] as [string, string]] : []),
          ...(loan ? [['Look at', <Link key="loan" href={`/back-office/loan-applications/${r.record_id}`}>The checks and payments</Link>] as [string, React.ReactNode]] : []),
          ...(full.corrects ? [['Replaces', link(full.corrects, 'The request that was sent back')] as [string, React.ReactNode]] : []),
          ...(full.corrected_by ? [['Replaced by', link(full.corrected_by, 'The corrected request')] as [string, React.ReactNode]] : []),
        ]} />
      </Card>
      {r.action === 'loans.change.make' && r.state === 'waiting' && r.record_id && full.content && sees('loans.account.view') && <TermsInShort id={r.record_id} asked={full.content} />}
      {aboutLoan && !loan && <LoanInShort id={r.record_id!} />}
      {!!full.files?.length && <Card title="Photos and papers"><FileList from={{ request: r.id }} files={full.files} /></Card>}
      {full.lines.map((l, n) => (
        <Card key={n} title={full.lines.length > 1 ? `${recordName(l.record, r.action)}${l.name ? ` ${l.name}` : ''}` : r.afterwards ? 'What changed' : 'What changes'}>
          <Changes label={n ? `What changes, ${n + 1}` : 'What changes'} values={l.values} empty="No values." />
        </Card>
      ))}
      {logo && r.record === 'organisation.theme' && <Card title="New logo"><img src={logo} alt="The new logo" style={{ maxWidth: 200, maxHeight: 200 }} /></Card>}
      {full.may_answer ? <Check full={full} done={(a) => { setAnswered(a); again(); dispatchEvent(new Event(newNotice)); }} />
        : r.state === 'waiting' && full.why_not && !full.may_take_back && <Note>{problemOf({ code: full.why_not }).text}</Note>}
      {(full.may_correct || full.may_take_back) && <Own full={full} again={again} />}
      <Card title="History">
        <ul className="changes">{full.history.map((h, n) => (
          <li key={n}><strong>{r.votes && h.what === 'approved' ? 'Voted yes' : events[h.what]}</strong>{h.by && `, ${h.by}`}{h.for && ` for ${h.for}`}, {fullTime(h.at)}{h.reason && h.what !== 'sent' && <><br /><span>{h.reason}</span></>}</li>
        ))}</ul>
      </Card>
    </>
  );
}

function Check({ full: { request: r }, done }: { full: Full; done: (answer: Schemas['ApprovalAnswered']) => void }) {
  const [reason, setReason] = useState('');
  const saving = useSaving();
  const say = async (answer: Answer) => {
    const body = { answer, reason: reason.trim() || undefined };
    let got: Schemas['ApprovalAnswered'] | undefined;
    const ok = await saving.save({ id: r.id, ...body }, async (header) => {
      const a = await core.POST('/requests/{id}/answer', { params: { path: { id: r.id }, header }, body });
      got = a.data;
      return a;
    });
    if (ok && got) done(got);
  };
  const { problem } = saving;
  return (
    <Card title={r.votes ? 'Your vote' : 'Your answer'}>
      <TextArea label={r.votes ? 'Reason, for no, no opinion and send back' : 'Reason, for reject and send back'} maxLength={300} value={reason} onChange={(e) => setReason(e.target.value)} problem={saving.at('reason')} />
      {problem && problem.field !== 'reason' && <Note tone="bad">{r.afterwards ? '' : 'This cannot be done now: '}{problem.text}</Note>}
      {r.votes ? (
        <div className="row">
          <Button look="main" disabled={saving.busy} onClick={() => void say('approve')}>Yes</Button>
          <Button look="danger" disabled={saving.busy} onClick={() => void say('against')}>No</Button>
          <Button disabled={saving.busy} onClick={() => void say('abstain')}>No opinion</Button>
          <Button disabled={saving.busy} onClick={() => void say('send_back')}>Send back</Button>
        </div>
      ) : <div className="row">
        <Button look="main" disabled={saving.busy} onClick={() => void say('approve')}>{r.afterwards ? 'It was right' : 'Approve'}</Button>
        {!r.afterwards && <Button disabled={saving.busy} onClick={() => void say('send_back')}>Send back</Button>}
        <Button look="danger" disabled={saving.busy} onClick={() => void say('reject')}>{r.afterwards ? 'It was not right' : 'Reject'}</Button>
      </div>}
      {r.votes ? <p className="soft">Everybody votes once. {r.checkers} times yes approves the loan, {r.checkers} times no rejects the request.</p>
        : !r.afterwards && <p className="soft">Everything is checked again when you approve.</p>}
    </Card>
  );
}

function Own({ full, again }: { full: Full; again: () => void }) {
  const { request: r } = full;
  const go = useGo();
  const [ask, setAsk] = useState(false);
  const saving = useSaving();
  const back = full.history.findLast((h) => h.what === 'sent_back');
  return (
    <Card title={r.state === 'sent_back' ? 'Sent back to you' : 'Your request'}>
      {back && r.state === 'sent_back' ? <p>{back.by} wrote: {back.reason}</p> : <p>It waits for a second person. You cannot check your own request.</p>}
      <Went saving={saving} />
      <div className="row">
        {full.may_correct && <Button look="main" onClick={() => {
          const place = placeOf(r.action, r.record_id, full.lines[0]?.values.every((v) => v.old === undefined), full.content?.kind ?? full.content?.source_id ?? full.content?.payment ?? (full.content?.visitor && 'visitor') ?? (full.content?.arrival && `came/${full.content.arrival}`), full.address, full.content?.client_id);
          correct({ id: r.id, number: r.number, action: r.action, reason: back?.reason ?? '', content: full.content ?? {}, address: full.address ?? '', place, files: full.files ?? [] });
          go(place);
        }}>Correct it</Button>}
        {full.may_take_back && <Button look="danger" onClick={() => setAsk(true)}>Take back</Button>}
      </div>
      <Confirm open={ask} title={`Take request ${r.number} back?`} action="Take it back" danger busy={saving.busy} onClose={() => setAsk(false)} onConfirm={() => {
        void saving.save({ back: r.id }, (header) => core.POST('/requests/{id}/take-back', { params: { path: { id: r.id }, header } })).then(() => { setAsk(false); again(); dispatchEvent(new Event(newNotice)); });
      }}>
        <p>Nothing is changed, and nobody can approve it any more.</p>
      </Confirm>
    </Card>
  );
}
