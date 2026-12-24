'use client';

import type { CSSProperties, ReactNode } from 'react';
import { Logo } from '@binas/ui-web';
import { useLook } from '../../shared/look';

/** The page before the sign in: the brand on one side, one form on the other. */
export function Gate({ title, text, children }: { title: string; text?: ReactNode; children: ReactNode }) {
  const { name, logo, color } = useLook();
  return (
    <div className="gate" style={color ? { '--main': color } as CSSProperties : undefined}>
      <header>
        <div className="gate-brand">{logo ? <img src={logo} alt="" /> : <Logo />}<strong>{name}</strong></div>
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
