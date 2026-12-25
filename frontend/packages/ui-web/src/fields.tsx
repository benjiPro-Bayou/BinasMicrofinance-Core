'use client';

import { useEffect, useId, useRef, useState, type ComponentProps, type ReactNode } from 'react';
import { Search } from 'lucide-react';
import { useDismiss, usePick } from './hooks';

type Named = { label: string; hint?: ReactNode; problem?: string; wide?: boolean };

/** Name, control, hint and problem of one field, joined for screen readers. */
function Frame({ id, label, hint, problem, wide, must, hideLabel, children }: Named & { id: string; must?: boolean; hideLabel?: boolean; children: ReactNode }) {
  return (
    <div className={`field${wide ? ' wide' : ''}`}>
      <label htmlFor={id} className={hideLabel ? 'vh' : undefined}>{label}{must && <span className="must" aria-hidden> *</span>}</label>
      {children}
      {hint && <span id={`${id}-hint`}>{hint}</span>}
      {problem && <span id={`${id}-problem`} className="field-problem" role="alert">{problem}</span>}
    </div>
  );
}
const says = (id: string, { hint, problem }: Named) => ({
  id,
  className: 'input',
  'aria-invalid': problem ? true : undefined,
  'aria-describedby': [hint && `${id}-hint`, problem && `${id}-problem`].filter(Boolean).join(' ') || undefined,
});

export const Fields = ({ children }: { children: ReactNode }) => <div className="fields">{children}</div>;

export function TextField({ label, hint, problem, wide, hideLabel, ...rest }: Named & { hideLabel?: boolean } & Omit<ComponentProps<'input'>, 'id' | 'className'>) {
  const id = useId();
  const named = { label, hint, problem, wide };
  return <Frame id={id} must={rest.required} hideLabel={hideLabel} {...named}><input type="text" {...rest} {...says(id, named)} /></Frame>;
}

export function TextArea({ label, hint, problem, wide = true, ...rest }: Named & Omit<ComponentProps<'textarea'>, 'id' | 'className'>) {
  const id = useId();
  const named = { label, hint, problem, wide };
  return <Frame id={id} must={rest.required} {...named}><textarea rows={3} {...rest} {...says(id, named)} /></Frame>;
}

export type Option = { value: string; name: string };
export function SelectField({ label, hint, problem, wide, options, hideLabel, ...rest }: Named & { options: Option[]; hideLabel?: boolean } & Omit<ComponentProps<'select'>, 'id' | 'className'>) {
  const id = useId();
  const named = { label, hint, problem, wide };
  const select = <select {...rest} aria-label={hideLabel ? label : undefined} {...says(id, named)}>{options.map((o) => <option key={o.value} value={o.value}>{o.name}</option>)}</select>;
  return hideLabel ? select : <Frame id={id} must={rest.required} {...named}>{select}</Frame>;
}

export const CheckField = ({ label, ...rest }: { label: string } & Omit<ComponentProps<'input'>, 'type'>) => (
  <label className="check"><input type="checkbox" {...rest} />{label}</label>
);

export type Choice = { id: string; name: string; note?: string };

/** Chooses one of very many, such as an office or a member of staff. It asks the server for a few proposals and never loads the whole list. */
export function FindField({ label, hint, problem, wide, placeholder = 'Type a name or a code', required, value, onChange, find, hideLabel }: Named & {
  placeholder?: string;
  required?: boolean;
  hideLabel?: boolean;
  value?: Choice;
  onChange: (choice?: Choice) => void;
  find: (text: string, signal: AbortSignal) => Promise<Choice[]>;
}) {
  const id = useId();
  const named = { label, hint, problem, wide };
  const [text, setText] = useState<string>();
  const [list, setList] = useState<Choice[] | 'failed'>();
  const finder = useRef(find);
  useEffect(() => { finder.current = find; });
  const close = () => { setText(undefined); setList(undefined); pick.reset(); };
  const choices = Array.isArray(list) ? list : [];
  const choose = (i: number) => { const c = choices[i]; if (c) { onChange(c); close(); } };
  const pick = usePick(choices.length, choose);
  const box = useDismiss<HTMLDivElement>(close);

  useEffect(() => {
    if (text === undefined) return;
    const stop = new AbortController();
    const wait = setTimeout(() => {
      finder.current(text.trim(), stop.signal).then(setList, () => { if (!stop.signal.aborted) setList('failed'); });
    }, 200);
    return () => { clearTimeout(wait); stop.abort(); };
  }, [text]);

  const input = (
    <div className="pick" ref={box}>
      <span className="with-icon">
        <Search size={17} aria-hidden />
        <input type="search" autoComplete="off" role="combobox" aria-expanded={list !== undefined} aria-controls={`${id}-list`} aria-label={hideLabel ? label : undefined}
          aria-activedescendant={pick.at >= 0 ? `${id}-${pick.at}` : undefined} required={required} placeholder={placeholder}
          value={text ?? value?.name ?? ''} onFocus={() => setText(text ?? '')} onKeyDown={pick.onKeyDown} {...says(id, named)}
          onChange={(e) => { setText(e.target.value); pick.reset(); if (e.target.value === '' && value) onChange(undefined); }} />
      </span>
      {list !== undefined && (
        <div className="menu" id={`${id}-list`} role="listbox" aria-label={label}>
          {choices.map((c, i) => (
            <button type="button" key={c.id} id={`${id}-${i}`} role="option" aria-selected={i === pick.at} tabIndex={-1} className="menu-link" onClick={() => choose(i)}>
              {c.name}
              {c.note && <small>{c.note}</small>}
            </button>
          ))}
          {list === 'failed' && <p className="table-message" role="alert">The list could not be loaded. Type again to try once more.</p>}
          {Array.isArray(list) && list.length === 0 && <p className="table-message">Nothing found.</p>}
        </div>
      )}
    </div>
  );
  return hideLabel ? input : <Frame id={id} must={required} {...named}>{input}</Frame>;
}

/** The line above a list: a search box first, then other choices. */
export const Tools = ({ children }: { children: ReactNode }) => <div className="tools">{children}</div>;

export function SearchBox({ label, value, onChange }: { label: string; value: string; onChange: (text: string) => void }) {
  return (
    <label>
      <span className="vh">{label}</span>
      <input type="search" className="input" placeholder={label} value={value} onChange={(e) => onChange(e.target.value)} />
    </label>
  );
}

export function Pills<T extends string>({ label, options, value, onChange }: { label: string; options: { value: T; name: string }[]; value: T; onChange: (value: T) => void }) {
  return (
    <div className="pills" role="group" aria-label={label}>
      {options.map((o) => <button type="button" key={o.value} className="pill" aria-pressed={o.value === value} onClick={() => onChange(o.value)}>{o.name}</button>)}
    </div>
  );
}
