import { Table } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';

const fieldName = (field: string) => { const text = field.replace(/_ids?\b/g, '').replaceAll('_', ' ').replaceAll('.', ', '); return text.charAt(0).toUpperCase() + text.slice(1); };

/** Values of a record before and after. Its own key and version tell a reader nothing. */
export const Changes = ({ label = 'What changed', values, empty }: { label?: string; values: Schemas['AuditValue'][]; empty: string }) => (
  <Table label={label} rows={values.filter((v) => v.field !== 'id' && v.field !== 'version')} rowKey={(v) => v.field} empty={empty} columns={[
    { name: 'Field', cell: (v) => fieldName(v.field) },
    { name: 'Before', cell: (v) => v.old || 'Nothing' },
    { name: 'After', cell: (v) => v.new || 'Nothing' },
  ]} />
);
