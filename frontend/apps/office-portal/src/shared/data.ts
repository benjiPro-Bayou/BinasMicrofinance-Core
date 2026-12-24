import { useCallback, useEffect, useRef, useState } from 'react';
import { newRequestNumber } from '@binas/api-client';
import type { Choice } from '@binas/ui-web';
import { core } from '../core';
import { problemOf, type Problem } from './problems';

type Answer<T> = { data?: T; error?: unknown };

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

/** Saves a form. The same content keeps its request number, so a second try after a lost answer changes nothing twice. */
export function useSaving() {
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState<Problem>();
  const [saved, setSaved] = useState(false);
  const last = useRef({ content: '', number: '' });
  async function save(content: unknown, send: (header: { 'Request-Number': string }) => Promise<Answer<unknown>>): Promise<boolean> {
    const text = JSON.stringify(content);
    if (last.current.content !== text) last.current = { content: text, number: newRequestNumber() };
    setBusy(true);
    setProblem(undefined);
    setSaved(false);
    let answer: Answer<unknown>;
    try { answer = await send({ 'Request-Number': last.current.number }); } catch { answer = { error: {} }; }
    setBusy(false);
    if (answer.error !== undefined) { setProblem(problemOf(answer.error)); return false; }
    last.current = { content: '', number: '' };
    setSaved(true);
    return true;
  }
  return { busy, problem, saved, save, at: (field: string) => (problem?.field === field ? problem.text : undefined) };
}
export type Saving = ReturnType<typeof useSaving>;

/** A form as one object. */
export function useForm<T extends object>(first: T) {
  const [f, setForm] = useState(first);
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
