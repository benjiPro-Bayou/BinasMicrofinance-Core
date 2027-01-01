import React, { type ReactNode } from 'react';
import { t } from '@binas/languages';
import { Button, Note, P } from '@binas/ui-mobile';
import type { Read } from '../data/mine';

/** What was read, or why it is not there. Call it as a function, so that its parts stand in the page one by one. */
export function loaded<T>(from: Read<T>, show: (data: T) => ReactNode): ReactNode {
  return (
    <>
      {from.error ? <Note key="error" kind="bad" action={t('Try again')} onAction={() => void from.again()}>{from.error}</Note> : null}
      {from.data ? show(from.data) : from.error ? null : <P key="wait" center>{t('One moment')}</P>}
    </>
  );
}
export const failed = (error: string) => (error ? <Note kind="bad">{error}</Note> : null);
/** A button that says what goes on. */
export const Go = ({ label, busy, off, onPress }: { label: string; busy: boolean; off?: boolean; onPress: () => void }) => <Button label={busy ? t('One moment') : label} disabled={busy || off} onPress={onPress} />;
