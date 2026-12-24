/** The agreement of one system as a page shows it. */
type Part = {
  $ref?: string; type?: string; format?: string; description?: string; enum?: string[]; items?: Part; properties?: Record<string, Part>; required?: string[] | boolean; allOf?: Part[];
  maxLength?: number; minimum?: number; maximum?: number; name?: string; in?: string; schema?: Part; content?: Record<string, { schema: Part }>;
};
type Operation = { operationId: string; summary: string; description?: string; parameters?: Part[]; requestBody?: Part; responses: Record<string, Part> };
export type Agreement = { servers: { url: string }[]; paths: Record<string, Record<string, Operation>>; components: Record<string, Record<string, Part>> };

export type Field = { name: string; kind: string; needed: boolean; note: string };
export type Service = { id: string; name: string; note?: string; method: string; path: string; waits: boolean; changes: boolean; address: Field[]; sends: Field[]; gives: Field[] };

const deepest = 3;

export function servicesOf(a: Agreement): Service[] {
  const at = (p: Part | undefined): Part => {
    let part = p ?? {};
    for (let n = 0; part.$ref && n < 5; n++) {
      const [, , group, name] = part.$ref.split('/');
      part = a.components[group!]?.[name!] ?? {};
    }
    return part;
  };
  const kindOf = (p: Part): string => p.enum ? p.enum.join(', ') : p.type === 'array' ? `List of ${kindOf(at(p.items)).toLowerCase()}`
    : p.format === 'uuid' ? 'Key (UUID)' : p.format === 'date' ? 'Day, YYYY-MM-DD' : p.format === 'date-time' ? 'Moment in UTC' : p.type === 'integer' ? 'Number' : p.type === 'boolean' ? 'Yes or no' : p.type === 'object' ? 'Object' : 'Text';
  const fields = (p: Part | undefined, before = '', depth = 0): Field[] => {
    const part = at(p);
    if (part.type === 'array') return fields(part.items, `${before.replace(/\.$/, '')}[].`, depth);
    return Object.entries(part.properties ?? {}).flatMap(([name, raw]) => {
      const f = at(raw);
      const line: Field = { name: before + name, kind: kindOf(f), needed: Array.isArray(part.required) && part.required.includes(name), note: raw.description ?? f.description ?? '' };
      const inside = f.type === 'array' ? at(f.items) : f;
      return inside.properties && depth < deepest ? [line, ...fields(inside, `${line.name}${f.type === 'array' ? '[]' : ''}.`, depth + 1)] : [line];
    });
  };
  const content = (p: Part | undefined) => at(p).content?.['application/json']?.schema;
  return Object.entries(a.paths).flatMap(([path, methods]) => Object.entries(methods).map(([method, o]) => ({
    id: o.operationId, name: o.summary, note: o.description, method: method.toUpperCase(), path, waits: '202' in o.responses,
    changes: (o.parameters ?? []).some((p) => at(p).name === 'Request-Number' && at(p).required === true),
    address: (o.parameters ?? []).map(at).map((p) => ({ name: p.name ?? '', kind: `${p.in === 'header' ? 'Header' : p.in === 'path' ? 'In the address' : 'After the ?'}: ${kindOf(at(p.schema))}`, needed: p.required === true, note: p.description ?? '' })),
    sends: fields(content(o.requestBody)), gives: fields(content(o.responses['200'])),
  }))).sort((x, y) => x.path.localeCompare(y.path) || x.method.localeCompare(y.method));
}
