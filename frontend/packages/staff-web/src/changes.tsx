import { fullDay } from '@binas/format';
import { Details, Table } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { countryName } from './clients/countries';

const fieldName = (field: string) => { const text = field.replace(/_ids?\b/g, '').replaceAll('_', ' ').replaceAll('.', ', '); return text.charAt(0).toUpperCase() + text.slice(1); };
function shown(field: string, value?: string) {
  if (!value) return 'Nothing';
  if (/^\d{4}-\d\d-\d\d$/.test(value)) return fullDay(value);
  if (/^[A-Z]{2}$/.test(value) && /(country|citizenship)$/.test(field)) return countryName(value);
  // The short words of the core, such as "active". Names that people gave stay as they are.
  return /^(kind|status|risk|risk set by hand)$/.test(field) ? value.charAt(0).toUpperCase() + value.slice(1).replaceAll('_', ' ') : value;
}

/** Values of a record before and after, or only those of a new one. Its own key and version tell a reader nothing. */
export function Changes({ label = 'What changed', values, empty }: { label?: string; values: Schemas['AuditValue'][]; empty: string }) {
  const rows = values.filter((v) => v.field !== 'id' && v.field !== 'version');
  if (rows.length > 0 && !rows.some((v) => v.old)) return <section aria-label={label}><Details items={rows.map((v) => [fieldName(v.field), shown(v.field, v.new)])} /></section>;
  return (
    <Table label={label} rows={rows} rowKey={(v) => v.field} empty={empty} columns={[
      { name: 'Field', cell: (v) => fieldName(v.field) }, { name: 'Before', cell: (v) => shown(v.field, v.old) }, { name: 'After', cell: (v) => shown(v.field, v.new) },
    ]} />
  );
}
