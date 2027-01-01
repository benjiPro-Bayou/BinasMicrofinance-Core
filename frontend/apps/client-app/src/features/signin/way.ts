import type { Try } from '../../data/server';
import type { Start } from '../../navigation/routes';

/** The page for each step of a way in. */
export function pageOf(t: Try): Start {
  switch (t.step) {
    case 'code': return 'Code';
    case 'pin': return t.kind === 'new_phone' ? 'ProvePin' : 'ChoosePin';
    case 'password': return 'ChoosePassword';
    case 'proof': return 'Proof';
    default: return 'Waiting';
  }
}
