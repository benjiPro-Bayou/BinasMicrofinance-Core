import { useCallback, useEffect, useRef, useState } from 'react';
import { newRequestNumber, type Schemas } from '@binas/api-client';
import type { Choice } from '@binas/ui-web';
import { core, newNotice } from './core';
import { correct, corrected, withSent } from './correcting';
import { problemOf, type Problem } from './problems';

type Answer<T> = { data?: T; error?: unknown; response?: Response };

/** Reads something and reads it again when `key` changes or after `again()`. */
export function useLoad<T>(key: string, read: (signal: AbortSignal) => Promise<Answer<T>>) {
  const [state, setState] = useState<{ key?: string; data?: T; problem?: Problem }>({});
  const [round, setRound] = useState(0);
  const reader = useRef(read);
  useEffect(() => { reader.current = read; });
  useEffect(() => {
    const stop = new AbortController();
    const done = (a: Answer<T>) => { if (!stop.signal.aborted) setState({ key, data: a.data, problem: a.error === undefined ? undefined : problemOf(a.error) }); };
    reader.current(stop.signal).then(done, () => done({ error: {} }));
    return () => stop.abort();
  }, [key, round]);
  const again = useCallback(() => setRound((n) => n + 1), []);
  // What belongs to the choice before is not shown for the new one.
  return { data: state.key === key ? state.data : undefined, problem: state.key === key ? state.problem : undefined, again };
}

/** Reads again when something new is told, for example after somebody approved. */
export function useFresh(again: () => void) {
  useEffect(() => { addEventListener(newNotice, again); return () => removeEventListener(newNotice, again); }, [again]);
}

/** Waits until somebody stops typing. */
export function useCalm(text: string) {
  const [calm, setCalm] = useState(text);
  useEffect(() => { const wait = setTimeout(() => setCalm(text), 250); return () => clearTimeout(wait); }, [text]);
  return calm;
}

/** Previous and Next. The core gives only the way forward, so the way back is kept here. */
export function usePages(key: string) {
  const [state, setState] = useState<{ key: string; cursors: string[] }>({ key, cursors: [] });
  const cursors = state.key === key ? state.cursors : [];
  return {
    cursor: cursors.at(-1),
    page: cursors.length,
    next: (cursor?: string) => cursor ? () => setState({ key, cursors: [...cursors, cursor] }) : undefined,
    previous: cursors.length ? () => setState({ key, cursors: cursors.slice(0, -1) }) : undefined,
  };
}

export type Header = { 'Request-Number': string; 'Request-Note'?: string; 'Request-Corrects'?: string };

/**
 * Saves a form. The same content keeps its request number, so a second try after a lost answer changes nothing twice.
 * Most changes wait for a second person: then `save` gives false, because nothing is changed yet, and `sent` holds the request.
 * With an address, only a request to it is corrected here.
 */
export function useSaving(right?: string, address?: string) {
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState<Problem>();
  const [saved, setSaved] = useState(false);
  const [sent, setSent] = useState<Schemas['Waits']>();
  const [note, setNote] = useState('');
  const last = useRef({ content: '', number: '' });
  const action = useRef(right);
  async function save(content: unknown, send: (header: Header) => Promise<Answer<unknown>>): Promise<boolean> {
    const corrects = corrected(action.current, address)?.id;
    const text = JSON.stringify([content, note, corrects]);
    if (last.current.content !== text) last.current = { content: text, number: newRequestNumber() };
    setBusy(true);
    setProblem(undefined);
    setSaved(false);
    setSent(undefined);
    const header: Header = { 'Request-Number': last.current.number };
    if (note.trim()) header['Request-Note'] = encodeURIComponent(note.trim());
    if (corrects) header['Request-Corrects'] = corrects;
    let answer: Answer<unknown>;
    try { answer = await send(header); } catch { answer = { error: {} }; }
    setBusy(false);
    if (answer.error !== undefined) { setProblem(problemOf(answer.error)); return false; }
    last.current = { content: '', number: '' };
    setNote('');
    if (answer.response?.status === 202) {
      setSent(answer.data as Schemas['Waits']);
      if (corrects) correct(undefined);
      dispatchEvent(new Event(newNotice)); // the number at "My requests"
      return false;
    }
    setSaved(true);
    return true;
  }
  return {
    busy, problem, saved, save, sent, note, setNote,
    /** Says which action this is, so that a corrected request replaces the old one. */
    begin: (name: string) => { action.current = name; },
    back: () => setSent(undefined),
    /** Says that a field is empty, before anything is sent. */
    miss: (field: string) => setProblem({ ...problemOf({ code: 'field_missing' }), field }),
    at: (field: string) => (problem?.field === field ? problem.text : undefined),
    /** What is wrong with a list or with one of its lines. */
    within: (list: string) => (problem?.field === list || problem?.field?.startsWith(`${list}.`) ? problem!.text : undefined),
  };
}
export type Saving = ReturnType<typeof useSaving>;

/** What an action gave, when it was done at once. While it waits there is no answer yet. */
export const doneNow = <T extends object>(got: { data?: T | Schemas['Waits']; response: Response }) => (got.response.status === 200 ? got.data as Exclude<T, Schemas['Waits']> : undefined);

/** A form as one object. With its right, it opens with what was sent when somebody corrects such a request, with an address only one to it. */
export function useForm<T extends object>(first: T, right?: string, address?: string) {
  const [f, setForm] = useState(() => withSent(first, right, address));
  const set = <K extends keyof T>(key: K, value: T[K]) => setForm((now) => ({ ...now, [key]: value }));
  return { f, set, setForm };
}

/** Proposals for a search field: offices with the office they belong to. */
export const findOffices = async (text: string, signal: AbortSignal): Promise<Choice[]> => {
  const { data } = await core.GET('/offices', { params: { query: { search: text, status: 'open', limit: 8 } }, signal });
  if (!data) throw new Error('no answer');
  return data.items.map((o) => ({ id: o.id, name: o.name, note: o.belongs_to?.name ?? o.level.name }));
};

export const findStaff = async (text: string, signal: AbortSignal): Promise<Choice[]> => {
  const { data } = await core.GET('/employees', { params: { query: { search: text, status: 'active', limit: 8 } }, signal });
  if (!data) throw new Error('no answer');
  return data.items.map((e) => ({ id: e.id, name: `${e.first_name} ${e.last_name}`, note: e.office.name }));
};

export const findUsers = async (text: string, signal: AbortSignal): Promise<Choice[]> => {
  const { data } = await core.GET('/users', { params: { query: { search: text, state: 'active', limit: 8 } }, signal });
  if (!data) throw new Error('no answer');
  return data.items.map((u) => ({ id: u.id, name: u.name, note: `${u.username}, ${u.office.name}` }));
};

/** The business date, the day in the books. Undefined until it is read. */
export const useToday = () => useLoad('system', (signal) => core.GET('/system', { signal })).data?.business_date;
