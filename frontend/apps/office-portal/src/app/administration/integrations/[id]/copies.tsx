'use client';

import { useState } from 'react';
import { Fields, Note, TextField } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { core } from '@binas/staff-web/core';
import { problemOf } from '@binas/staff-web/problems';
import { keepBlob } from '@binas/staff-web/reports';

/** Saves one version as a file. Gives the text of what went wrong, if something did. */
export async function keepCopy(id: string, number: number) {
  try {
    const { data, error } = await core.GET('/partners/{id}/settings/{number}/copy', { params: { path: { id, number } } });
    if (!data) return problemOf(error).text;
    keepBlob(new Blob([data.content], { type: 'application/json' }), data.name);
  } catch { return problemOf({}).text; }
}

/** Reads settings that were saved in another system. They only fill the form. */
export function FromFile({ take }: { take: (settings: Schemas['PartnerSettingsPasted']) => void }) {
  const [problem, setProblem] = useState<string>();
  const read = async (file?: File) => {
    setProblem(undefined);
    if (!file) return;
    if (file.size > 200_000) return setProblem('This is no file with settings of a partner.');
    try {
      const { data, error } = await core.POST('/partner-settings/copies', { body: { content: await file.text() } });
      if (data) take(data); else setProblem(problemOf(error).text);
    } catch { setProblem(problemOf({}).text); }
  };
  return (
    <details>
      <summary>Take the settings from a file</summary>
      <Fields><TextField label="File with settings" type="file" accept=".json" problem={problem} onChange={(e) => void read(e.target.files?.[0])} hint="Saved on the Versions page of another system" /></Fields>
      <Note>The file fills the form below. It counts only after you send it and a second person approves it.</Note>
    </details>
  );
}
