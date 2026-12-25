'use client';

import { useEffect, useId, useRef, type ReactNode } from 'react';
import { Button } from './parts';

/** Asks before something that cannot be taken back. The first focus is on the way out. */
export function Confirm({ open, title, children, action, danger, busy, onConfirm, onClose }: {
  open: boolean;
  title: string;
  children: ReactNode;
  action: string;
  danger?: boolean;
  busy?: boolean;
  onConfirm: () => void;
  onClose: () => void;
}) {
  const box = useRef<HTMLDialogElement>(null);
  const id = useId();
  useEffect(() => {
    if (open) box.current?.showModal();
    else box.current?.close();
  }, [open]);
  return (
    <dialog ref={box} className="dialog" aria-labelledby={id} onClose={onClose}>
      <div className="stack">
        <h2 id={id}>{title}</h2>
        <div>{children}</div>
        <div className="row">
          <Button onClick={onClose} autoFocus>Go back</Button>
          <Button look={danger ? 'danger' : 'main'} disabled={busy} onClick={onConfirm}>{action}</Button>
        </div>
      </div>
    </dialog>
  );
}

/** Shows something large over the page, such as a photo. */
export function Dialog({ title, children, onClose }: { title: string; children: ReactNode; onClose: () => void }) {
  const box = useRef<HTMLDialogElement>(null);
  const id = useId();
  useEffect(() => { box.current?.showModal(); }, []);
  return (
    <dialog ref={box} className="dialog wide" aria-labelledby={id} onClose={onClose}>
      <div className="stack">
        <div className="card-head">
          <h2 id={id}>{title}</h2>
          <Button onClick={() => box.current?.close()} autoFocus>Close</Button>
        </div>
        {children}
      </div>
    </dialog>
  );
}
