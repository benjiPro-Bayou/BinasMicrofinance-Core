'use client';

import { useId, useRef, useState, type KeyboardEvent, type ReactNode } from 'react';

/** Tabs inside a page. Tabs between pages are in the menu. */
export function Tabs({ label, items }: { label: string; items: { name: string; content: ReactNode }[] }) {
  const id = useId();
  const [at, setAt] = useState(0);
  const list = useRef<HTMLDivElement>(null);
  const keys = (e: KeyboardEvent) => {
    const to = { ArrowRight: (at + 1) % items.length, ArrowLeft: (at - 1 + items.length) % items.length, Home: 0, End: items.length - 1 }[e.key];
    if (to === undefined) return;
    e.preventDefault();
    setAt(to);
    (list.current?.children[to] as HTMLElement | undefined)?.focus();
  };
  return (
    <div className="stack">
      <div role="tablist" aria-label={label} className="tabs" ref={list} onKeyDown={keys}>
        {items.map((t, i) => (
          <button type="button" key={t.name} role="tab" id={`${id}-${i}`} className="tab" aria-selected={i === at} aria-controls={`${id}-panel`} tabIndex={i === at ? 0 : -1} onClick={() => setAt(i)}>
            {t.name}
          </button>
        ))}
      </div>
      <div role="tabpanel" id={`${id}-panel`} aria-labelledby={`${id}-${at}`} className="stack">{items[at]?.content}</div>
    </div>
  );
}
