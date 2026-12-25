import Link from 'next/link';
import type { ComponentProps, ReactNode } from 'react';
import { CircleAlert, CircleCheck, Info, TriangleAlert, type LucideIcon } from 'lucide-react';

type Look = 'main' | 'plain' | 'danger';
const looks: Record<Look, string> = { main: 'button main-action', plain: 'button', danger: 'button danger' };

export function Button({ look = 'plain', icon: Icon, children, ...rest }: { look?: Look; icon?: LucideIcon } & ComponentProps<'button'>) {
  return (
    <button type="button" className={looks[look]} {...rest}>
      {Icon && <Icon size={18} aria-hidden />}
      {children}
    </button>
  );
}

export function ButtonLink({ look = 'plain', icon: Icon, href, children }: { look?: Look; icon?: LucideIcon; href: string; children: ReactNode }) {
  return (
    <Link className={looks[look]} href={href}>
      {Icon && <Icon size={18} aria-hidden />}
      {children}
    </Link>
  );
}

export function PageHead({ title, crumb, children }: { title: string; crumb?: ReactNode; children?: ReactNode }) {
  return (
    <div className="page-head">
      <div>
        {crumb && <div className="crumb">{crumb}</div>}
        <h1>{title}</h1>
      </div>
      {children && <div className="row">{children}</div>}
    </div>
  );
}

export function Card({ title, right, children }: { title?: string; right?: ReactNode; children: ReactNode }) {
  return (
    <section className="card">
      {title && (
        <div className="card-head">
          <h2>{title}</h2>
          {right}
        </div>
      )}
      {children}
    </section>
  );
}

/** good = finished or in order, wait = somebody must act, bad = failed or late, off = closed. */
export type Tone = 'good' | 'wait' | 'bad' | 'off' | 'info';
export const Chip = ({ tone = 'info', children }: { tone?: Tone; children: ReactNode }) => <span className={`chip ${tone}`}>{children}</span>;

const noteIcons = { info: Info, wait: TriangleAlert, good: CircleCheck, bad: CircleAlert };
export function Note({ tone = 'info', children }: { tone?: keyof typeof noteIcons; children: ReactNode }) {
  const Icon = noteIcons[tone];
  return (
    <div className={`note ${tone}`} role={tone === 'bad' ? 'alert' : undefined}>
      <Icon size={20} aria-hidden />
      <div>{children}</div>
    </div>
  );
}

export type Figure = { name: string; value: string; note?: string; href?: string };
export function Figures({ items }: { items: Figure[] }) {
  return (
    <div className="figures">
      {items.map((f) => {
        const inside = (
          <>
            <span>{f.name}</span>
            <strong className="num">{f.value}</strong>
            {f.note && <span>{f.note}</span>}
          </>
        );
        return f.href ? <Link key={f.name} href={f.href}>{inside}</Link> : <div key={f.name}>{inside}</div>;
      })}
    </div>
  );
}

export type Bar = { name: ReactNode; value: number; text: string };
/** Values side by side as bars, each with its number. A table with every value stands near them. */
export function Bars({ items, most }: { items: Bar[]; most?: number }) {
  const largest = (most ?? Math.max(...items.map((b) => Math.abs(b.value)), 0)) || 1;
  return (
    <ul className="bars">
      {items.map((b, n) => (
        <li key={n}>
          <span>{b.name}</span>
          <span className="bar-line"><span className="bar" style={{ width: `${Math.min(Math.abs(b.value) / largest, 1) * 100}%` }} /></span>
          <span className="num">{b.text}</span>
        </li>
      ))}
    </ul>
  );
}

export type Tile = { icon: LucideIcon; name: string; note?: string; href: string };
export function Tiles({ items }: { items: Tile[] }) {
  return (
    <div className="tiles">
      {items.map(({ icon: Icon, name, note, href }) => (
        <Link key={href} className="tile" href={href}>
          <Icon size={22} aria-hidden />
          <span>
            {name}
            {note && <small>{note}</small>}
          </span>
        </Link>
      ))}
    </div>
  );
}

export function Details({ items }: { items: [name: string, value: ReactNode][] }) {
  return (
    <dl className="details">
      {items.map(([name, value]) => (
        <div key={name}>
          <dt>{name}</dt>
          <dd>{value}</dd>
        </div>
      ))}
    </dl>
  );
}

export function Logo({ size = 30 }: { size?: number }) {
  return (
    <svg aria-hidden="true" width={size} height={size} viewBox="0 0 30 30">
      <rect width="30" height="30" rx="8" fill="#fff" />
      <path d="M6 11c3-3 6-3 9 0s6 3 9 0M6 16c3-3 6-3 9 0s6 3 9 0M6 21c3-3 6-3 9 0s6 3 9 0" fill="none" stroke="#1d4ed8" strokeWidth="2.2" strokeLinecap="round" />
    </svg>
  );
}
