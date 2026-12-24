import { fullDay } from '@binas/format';
import { Table } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';

const fieldName = (field: string) => { const text = field.replace(/_ids?\b/g, '').replaceAll('_', ' ').replaceAll('.', ', '); return text.charAt(0).toUpperCase() + text.slice(1); };
const shown = (value?: string) => (value && /^\d{4}-\d\d-\d\d$/.test(value) ? fullDay(value) : value || 'Nothing');

/** Values of a record before and after. Its own key and version tell a reader nothing. */
export function Changes({ label = 'What changed', values, empty }: { label?: string; values: Schemas['AuditValue'][]; empty: string }) {
  const rows = values.filter((v) => v.field !== 'id' && v.field !== 'version');
  const field = { name: 'Field', cell: (v: Schemas['AuditValue']) => fieldName(v.field) };
  return (
    <Table label={label} rows={rows} rowKey={(v) => v.field} empty={empty} columns={rows.some((v) => v.old) ? [
      field, { name: 'Before', cell: (v) => shown(v.old) }, { name: 'After', cell: (v) => shown(v.new) },
    ] : [field, { name: 'Value', cell: (v) => shown(v.new) }]} />
  );
}
