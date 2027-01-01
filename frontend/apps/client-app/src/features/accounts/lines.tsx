import React, { useEffect, useState } from 'react';
import { useIsFocused } from '@react-navigation/native';
import { t } from '@binas/languages';
import { DOTS, Group, Row, color } from '@binas/ui-mobile';
import type { Account, AccountPage, Line } from '../../data/server';
import { mine } from '../../data/session';
import { useGo } from '../../navigation/go';
import { amountText, dayText, signedText } from '../say';
import { lineIcon, lineTitle } from '../words';

export type Moved = { line: Line; of: Account };
/** Movements as rows. `names` also says on which account, `below` shows the balance after each. */
export function LineRows({ rows, seen, names, below }: { rows: Moved[]; seen: boolean; names?: boolean; below?: boolean }) {
  const go = useGo();
  return (
    <Group>{rows.map(({ line: l, of }) => (
      <Row key={l.id} icon={lineIcon(l)} title={lineTitle(l)} sub={[dayText(l.date), names ? of.product : l.text].filter(Boolean).join(', ')} value={seen ? signedText(l.amount) : DOTS} valueColor={seen && of.kind !== 'loan' && !l.amount.startsWith('-') ? color.good : undefined}
        under={below && l.balance !== undefined ? (seen ? amountText(l.balance) : DOTS) : undefined} chip={l.undone ? ['info', t('Taken back later')] : undefined} onPress={() => go.to('Line', { line: l, of })} />
    ))}</Group>
  );
}

/** The newest movements of all savings and deposits, the newest first. */
export function useLatest(all: Account[], most: number): Moved[] {
  const [rows, setRows] = useState<Moved[]>([]);
  const here = useIsFocused();
  const ids = all.filter((a) => a.kind !== 'loan' && a.kind !== 'share').map((a) => a.id).join(' ');
  useEffect(() => {
    if (!here) return;
    let on = true;
    // The accounts themselves say what is wrong, so an account that does not come is only missing here.
    Promise.all(ids.split(' ').filter(Boolean).map((id) => mine<AccountPage>('GET', `/accounts/${id}`).then((p) => p.lines.map((line) => ({ line, of: p.account })), () => []))).then((lists) => {
      if (on) setRows(lists.flat().sort((a, b) => (a.line.date < b.line.date ? 1 : a.line.date > b.line.date ? -1 : 0)).slice(0, most));
    });
    return () => { on = false; };
  }, [ids, here, most]);
  return rows;
}
