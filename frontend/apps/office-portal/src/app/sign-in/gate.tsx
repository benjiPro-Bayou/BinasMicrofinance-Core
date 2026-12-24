import type { ReactNode } from 'react';
import { Logo } from '@binas/ui-web';

/** The page before the sign in: the brand on one side, one form on the other. */
export function Gate({ title, text, children }: { title: string; text?: ReactNode; children: ReactNode }) {
  return (
    <div className="gate">
      <header>
        <div className="gate-brand"><Logo /><strong>Binas Core</strong></div>
        <div className="wide-only">
          <p className="gate-line">Every client, account and payment in one place.</p>
          <p>Staff sign in here. What opens depends on the rights given by the administrator.</p>
        </div>
      </header>
      <main>
        <div className="gate-form stack">
          <div>
            <h1>{title}</h1>
            {text && <p className="soft">{text}</p>}
          </div>
          {children}
        </div>
      </main>
    </div>
  );
}
