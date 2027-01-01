'use client';

import { useState, type CSSProperties } from 'react';
import { Button, Card, Chip, contrast, Details, Fields, Figures, isColor, Logo, Note, PageHead, readable, TextField } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { core } from '@binas/staff-web/core';
import { useForm, useLoad, useSaving } from '@binas/staff-web/data';
import { Form, Loaded } from '@binas/staff-web/parts';

/** Logo and colors (feature 5.21). */
export function Theme() {
  const theme = useLoad('theme', (signal) => core.GET('/theme', { signal }));
  return (
    <>
      <PageHead title="Theme" crumb="System" />
      <Loaded from={theme}>{(t) => <Edit key={t.version} theme={t} again={theme.again} />}</Loaded>
    </>
  );
}

const address = (file: Blob) => new Promise<string>((done, fail) => {
  const reader = new FileReader();
  reader.onload = () => done(String(reader.result));
  reader.onerror = () => fail(new Error('the picture cannot be read'));
  reader.readAsDataURL(file);
});

function Edit({ theme: t, again }: { theme: Schemas['Theme']; again: () => void }) {
  const { f, set } = useForm({ color: t.color, logo: t.logo }, 'organisation.theme.save');
  const [problem, setProblem] = useState<string>();
  const saving = useSaving();
  const { color, logo } = f;
  const good = readable(color);
  const shown = good ? color : t.color;

  async function choose(file?: File) {
    setProblem(undefined);
    if (!file) return;
    // No SVG: such a file can hold a program.
    if (!['image/png', 'image/jpeg', 'image/webp'].includes(file.type)) return setProblem('Choose a PNG, JPG or WebP picture.');
    if (file.size > 200_000) return setProblem('The picture is larger than 200 KB.');
    try { set('logo', await address(file)); } catch { setProblem('This picture cannot be read.'); }
  }

  return (
    <div className="fields" style={{ alignItems: 'start' }}>
      <Form right="organisation.theme.save" title="Look" wrong={!good} saving={saving} fields={['color', 'logo']} onSave={async () => {
        const body = { version: t.version, color, logo };
        if (await saving.save(body, (header) => core.PUT('/theme', { params: { header }, body }))) again();
      }}>
        <Details items={[['Institution name', t.name]]} />
        <Fields>
          <TextField label="Main color" required value={color} maxLength={7} onChange={(e) => set('color', e.target.value.trim())}
            problem={!isColor(color) ? 'Write it like #1D4ED8.' : good ? saving.at('color') : `White words cannot be read well on this color (${contrast(color, '#ffffff').toFixed(1)}, needed 4.5). Choose a darker one.`} />
          <TextField label="Logo" type="file" accept="image/png,image/jpeg,image/webp" hint="Up to 200 KB, square looks best" problem={problem ?? saving.at('logo')} onChange={(e) => void choose(e.target.files?.[0])} />
        </Fields>
        {logo && <div className="row"><Button onClick={() => set('logo', undefined)}>Without a logo</Button></div>}
        <Note>The name comes from the office at the top. Everybody sees the new look after a second person approved it.</Note>
      </Form>
      <Card title="Preview">
        <div className="stack" style={{ '--main': shown } as CSSProperties} data-testid="preview">
          <div className="brand" style={{ padding: 14, borderRadius: 10, background: 'var(--main)', color: '#fff' }}>
            {logo ? <img src={logo} alt="Your logo" /> : <Logo />}
            <div><strong>{t.name}</strong><span>Office portal</span></div>
          </div>
          <Figures items={[{ name: 'Clients', value: '1,250', note: 'Sample' }]} />
          <div className="row"><Button look="main">Main action</Button><Button>Second action</Button><Chip tone="good">Active</Chip></div>
        </div>
      </Card>
    </div>
  );
}
