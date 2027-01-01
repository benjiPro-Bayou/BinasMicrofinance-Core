import { Platform } from 'react-native';
import { Directory, File, Paths } from 'expo-file-system';
import * as Sharing from 'expo-sharing';
import type { StatementFile } from '../data/server';

const PDF = 'application/pdf';
export const saves = Platform.OS !== 'ios';
/** Saves a file where the client wants it. On an iPhone the share window has "Save to Files". False when the client stopped it. */
export async function saveFile(f: StatementFile): Promise<boolean> {
  if (Platform.OS === 'web') {
    const bytes = Uint8Array.from(atob(f.content), (c) => c.charCodeAt(0));
    const at = URL.createObjectURL(new Blob([bytes], { type: PDF }));
    const link = document.createElement('a');
    link.href = at;
    link.download = f.name;
    link.click();
    setTimeout(() => URL.revokeObjectURL(at), 60_000);
    return true;
  }
  const into = await Directory.pickDirectoryAsync().catch(() => null);
  if (!into) return false;
  into.createFile(f.name, PDF).write(f.content, { encoding: 'base64' });
  return true;
}
/** Hands the file to another app. The copy for that is deleted after it. */
export async function shareFile(f: StatementFile) {
  const copy = new File(Paths.cache, f.name);
  copy.write(f.content, { encoding: 'base64' });
  try { await Sharing.shareAsync(copy.uri, { mimeType: PDF, UTI: 'com.adobe.pdf' }); } finally { if (Platform.OS === 'ios' && copy.exists) copy.delete(); }
}
/** Copies that were shared on Android are deleted at the next start, because the other app may still read them. */
export function clearShared() {
  if (Platform.OS === 'web') return;
  try { for (const x of Paths.cache.list()) if (x instanceof File && x.name.endsWith('.pdf')) x.delete(); } catch { /* the phone clears this folder itself */ }
}
