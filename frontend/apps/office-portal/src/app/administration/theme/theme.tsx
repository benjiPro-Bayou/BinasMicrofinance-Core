'use client';

import { useState, type CSSProperties } from 'react';
import { Button, Card, Chip, contrast, Fields, Figures, isColor, Logo, Note, PageHead, readable, TextField } from '@binas/ui-web';

/** Logo and colors (feature 5.21). Tries them out; saving needs users and a second person. */
export function Theme() {
  const [name, setName] = useState('Binas Core');
  const [color, setColor] = useState('#1D4ED8');
  const [logo, setLogo] = useState<string>();
  const [problem, setProblem] = useState<string>();
  const good = readable(color);
  const shown = good ? color : '#1D4ED8';

  function choose(file?: File) {
    setProblem(undefined);
    if (!file) return;
    // No SVG: such a file can hold a program.
    if (!['image/png', 'image/jpeg', 'image/webp'].includes(file.type)) return setProblem('Choose a PNG, JPG or WebP picture.');
    if (file.size > 200_000) return setProblem('The picture is larger than 200 KB.');
    if (logo) URL.revokeObjectURL(logo);
    setLogo(URL.createObjectURL(file));
  }

  return (
    <>
      <PageHead title="Theme" crumb="System" />
      <Note>You can try colors and a logo here. Saving comes with Maker and checker (piece 1H), because a second person must approve it.</Note>
      <div className="fields" style={{ alignItems: 'start' }}>
        <Card title="Look">
          <Fields>
            <TextField label="Institution name" required value={name} maxLength={40} onChange={(e) => setName(e.target.value)} />
            <TextField label="Main color" required value={color} maxLength={7} onChange={(e) => setColor(e.target.value.trim())}
              problem={!isColor(color) ? 'Write it like #1D4ED8.' : good ? undefined : `White words cannot be read well on this color (${contrast(color, '#ffffff').toFixed(1)}, needed 4.5). Choose a darker one.`} />
            <TextField label="Logo" type="file" accept="image/png,image/jpeg,image/webp" hint="Up to 200 KB, square looks best" problem={problem} onChange={(e) => choose(e.target.files?.[0])} />
          </Fields>
          <div className="row"><Button look="main" disabled>Send for approval</Button></div>
        </Card>
        <Card title="Preview">
          <div className="stack" style={{ '--main': shown } as CSSProperties} data-testid="preview">
            <div className="brand" style={{ padding: 14, borderRadius: 10, background: 'var(--main)', color: '#fff' }}>
              {logo ? <img src={logo} alt="Your logo" /> : <Logo />}
              <div><strong>{name || 'Institution name'}</strong><span>Office portal</span></div>
            </div>
            <Figures items={[{ name: 'Clients', value: '1,250', note: 'Sample' }]} />
            <div className="row"><Button look="main">Main action</Button><Button>Second action</Button><Chip tone="good">Active</Chip></div>
          </div>
        </Card>
      </div>
    </>
  );
}
