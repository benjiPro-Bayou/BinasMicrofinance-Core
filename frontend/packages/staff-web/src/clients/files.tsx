'use client';

import { useEffect, useId, useState } from 'react';
import { Button, Dialog } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { core } from '../core';
import { problemOf, type Problem } from '../problems';
import { uploading } from '../uploading';

export type FileFacts = Pick<Schemas['File'], 'id' | 'name' | 'type' | 'size'>;
/** Who has the file: a client, a request, an application for a loan, a paid out loan, a complaint, the death of a client, a phone of a client, something about limits, an account at the counter, or only the person who uploaded it. */
export type From = { client: string } | { request: string } | { application: string } | { complaint: string } | { special: string } | { exception: string } | { national: string } | { counter: string } | { loan: string } | { case: string } | { late: string } | { death: string } | { phone: string } | 'own';

const read = (from: From, file: string, signal?: AbortSignal) => {
  const more = { parseAs: 'blob', signal } as const;
  if (from === 'own') return core.GET('/files/{id}', { params: { path: { id: file } }, ...more });
  if ('client' in from) return core.GET('/clients/{id}/files/{file}', { params: { path: { id: from.client, file } }, ...more });
  if ('application' in from) return core.GET('/loan-applications/{id}/files/{file}', { params: { path: { id: from.application, file } }, ...more });
  if ('loan' in from) return core.GET('/loans/{id}/files/{file}', { params: { path: { id: from.loan, file } }, ...more });
  if ('late' in from) return core.GET('/late-loans/{id}/files/{file}', { params: { path: { id: from.late, file } }, ...more });
  if ('death' in from) return core.GET('/deaths/{id}/files/{file}', { params: { path: { id: from.death, file } }, ...more });
  if ('phone' in from) return core.GET('/phone-registrations/{id}/files/{file}', { params: { path: { id: from.phone, file } }, ...more });
  if ('complaint' in from) return core.GET('/complaints/{id}/files/{file}', { params: { path: { id: from.complaint, file } }, ...more });
  if ('special' in from) return core.GET('/special-limits/{id}/files/{file}', { params: { path: { id: from.special, file } }, ...more });
  if ('exception' in from) return core.GET('/limit-exceptions/{id}/files/{file}', { params: { path: { id: from.exception, file } }, ...more });
  if ('counter' in from) return core.GET('/counter/accounts/{id}/files/{file}', { params: { path: { id: from.counter, file } }, ...more });
  if ('case' in from) return core.GET('/monitoring/cases/{id}/files/{file}', { params: { path: { id: from.case, file } }, ...more });
  if ('national' in from) return core.GET('/national-limits/{id}/files/{file}', { params: { path: { id: from.national, file } }, ...more });
  return core.GET('/requests/{id}/files/{file}', { params: { path: { id: from.request, file } }, ...more });
};

/** The content of a file under an address that only this page knows. The core never says what kind of file it gives, so its own address shows nothing. */
async function open(from: From, { id, type }: FileFacts, signal?: AbortSignal): Promise<{ address?: string; problem?: Problem }> {
  try {
    const { data, error } = await read(from, id, signal);
    return data ? { address: URL.createObjectURL(new Blob([data as unknown as Blob], { type })) } : { problem: problemOf(error) };
  } catch { return { problem: problemOf({}) }; }
}

export function Picture({ from, file, alt, large }: { from: From; file: FileFacts; alt: string; large?: boolean }) {
  const [state, setState] = useState<Awaited<ReturnType<typeof open>>>();
  const key = JSON.stringify([from, file.id]);
  useEffect(() => {
    const stop = new AbortController();
    let address: string | undefined;
    void open(from, file, stop.signal).then((got) => {
      if (stop.signal.aborted) { if (got.address) URL.revokeObjectURL(got.address); return; }
      address = got.address;
      setState(got);
    });
    return () => { stop.abort(); if (address) URL.revokeObjectURL(address); };
    // The key stands for the file and its place.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [key]);
  if (state?.problem) return <p className="soft" role="alert">{state.problem.text}</p>;
  return state?.address ? <img className={large ? 'picture large' : 'picture'} src={state.address} alt={alt} /> : <span className={large ? 'picture large loading' : 'picture loading'} />;
}

const size = (bytes: number) => (bytes < 1_000_000 ? `${Math.max(1, Math.round(bytes / 1000))} KB` : `${(bytes / 1_000_000).toFixed(1)} MB`);

/** Files to look at. A picture opens over the page, a PDF goes to the downloads. */
export function FileList({ from, files, onRemove }: { from: From | ((file: FileFacts) => From); files: FileFacts[]; onRemove?: (id: string) => void }) {
  const place = (f: FileFacts) => (typeof from === 'function' ? from(f) : from);
  const [shown, setShown] = useState<FileFacts>();
  const [problem, setProblem] = useState<Problem>();
  const show = async (f: FileFacts) => {
    setProblem(undefined);
    if (f.type !== 'application/pdf') return setShown(f);
    const got = await open(place(f), f);
    if (!got.address) return setProblem(got.problem);
    const link = document.createElement('a');
    link.href = got.address;
    link.download = f.name;
    link.click();
    setTimeout(() => URL.revokeObjectURL(got.address!), 60_000);
  };
  return (
    <>
      <ul className="file-list">{files.map((f) => (
        <li key={f.id}>
          <button type="button" className="text-button" onClick={() => void show(f)}>{f.name}</button>
          <span className="soft">{f.type === 'application/pdf' ? 'PDF' : 'Picture'}, {size(f.size)}</span>
          {onRemove && <Button aria-label={`Remove ${f.name}`} onClick={() => onRemove(f.id)}>Remove</Button>}
        </li>
      ))}</ul>
      {problem && <p className="field-problem" role="alert">{problem.text}</p>}
      {shown && <Dialog title={shown.name} onClose={() => setShown(undefined)}><Picture from={place(shown)} file={shown} alt={shown.name} large /></Dialog>}
    </>
  );
}

const most = 10; // files of one paper
const longest = 2400;
/** Makes a large photo smaller before it goes out. A phone takes 5 MB where 500 KB show every letter of a paper. */
async function smaller(file: File): Promise<{ name: string; content: Blob }> {
  const same = { name: file.name, content: file };
  const known = ['image/jpeg', 'image/png'].includes(file.type);
  if (!file.type.startsWith('image/') || (known && file.size < 700_000)) return same;
  try {
    const picture = await createImageBitmap(file);
    const by = Math.min(1, longest / Math.max(picture.width, picture.height));
    const canvas = document.createElement('canvas');
    canvas.width = Math.round(picture.width * by);
    canvas.height = Math.round(picture.height * by);
    const paper = canvas.getContext('2d')!;
    paper.fillStyle = '#fff';
    paper.fillRect(0, 0, canvas.width, canvas.height);
    paper.drawImage(picture, 0, 0, canvas.width, canvas.height);
    const content = await new Promise<Blob | null>((done) => { canvas.toBlob(done, 'image/jpeg', 0.85); });
    if (content && (!known || content.size < file.size)) return { name: `${file.name.replace(/\.[a-z0-9]+$/i, '')}.jpg`, content };
  } catch { /* The core says what is wrong with it. */ }
  return same;
}

async function upload(file: File): Promise<{ data?: FileFacts; problem?: Problem }> {
  try {
    const { name, content } = await smaller(file);
    const { data, error } = await core.POST('/files', {
      params: { query: { name } }, headers: { 'Content-Type': 'application/octet-stream' }, body: content as unknown as string, bodySerializer: () => content,
    });
    return data ? { data } : { problem: problemOf(error) };
  } catch { return { problem: problemOf({}) }; }
}

/** Uploads photos and papers at once. They belong to nobody until the form is sent. */
export function FilesField({ label, hint, problem, required, picture, place = () => 'own', value, onChange }: {
  label: string; hint?: string; problem?: string; required?: boolean;
  /** One picture, such as a photo or a signature. */
  picture?: boolean;
  /** Where a file is read. Those of a client who is there already lie with the client. */
  place?: (file: FileFacts) => From;
  value: FileFacts[];
  /** Gets a change and not a list, because the form can be another one when a file arrives. */
  onChange: (change: (now: FileFacts[]) => FileFacts[]) => void;
}) {
  const id = useId();
  const [busy, setBusy] = useState('');
  const [wrong, setWrong] = useState<string>();
  const add = async (chosen: File[]) => {
    setWrong(undefined);
    const some = chosen.slice(0, picture ? 1 : most - value.length);
    for (const [n, file] of some.entries()) {
      setBusy(some.length > 1 ? `Uploading ${n + 1} of ${some.length}` : 'Uploading');
      const { data, problem: refused } = await uploading(() => upload(file));
      if (!data) { setWrong(`${file.name}: ${refused!.text}`); break; }
      onChange((now) => (picture ? [data] : [...now, data]));
    }
    setBusy('');
  };
  const text = wrong ?? problem;
  return (
    <div className={picture ? 'field' : 'field wide'}>
      <label htmlFor={id}>{label}{required && <span className="must" aria-hidden> *</span>}</label>
      {picture ? value[0] && <Picture from={place(value[0])} file={value[0]} alt={label} />
        : value.length > 0 && <FileList from={place} files={value} onRemove={(gone) => onChange((now) => now.filter((f) => f.id !== gone))} />}
      <input id={id} type="file" className="input files" accept={picture ? 'image/*' : 'image/*,application/pdf'} multiple={!picture} disabled={busy !== '' || (!picture && value.length >= most)}
        aria-invalid={text ? true : undefined} aria-describedby={text ? `${id}-hint ${id}-problem` : `${id}-hint`}
        onChange={(e) => { const chosen = [...(e.target.files ?? [])]; e.target.value = ''; if (chosen.length) void add(chosen); }} />
      <span id={`${id}-hint`} aria-live="polite">{busy || (hint ?? (picture ? 'One picture. A phone opens its camera.' : 'Pictures or PDF, up to 10 MB each'))}</span>
      {text && <span id={`${id}-problem`} className="field-problem" role="alert">{text}</span>}
    </div>
  );
}
