import qrcode from 'qrcode-generator';

/** What stands in our QR codes: whose institution, who gets it, and how much if the receiver said so. Never a name: the server says the name. */
export type Code = { institution: string; to: string; amount?: string };
const HEAD = 'binas-pay:1';

export const written = ({ institution, to, amount }: Code) => [HEAD, institution, to, amount ?? ''].map(encodeURIComponent).join('|');
/** Nothing when this is no code of ours. */
export function readCode(text: string): Code | null {
  try {
    const [head, institution, to, amount, ...more] = text.trim().split('|').map(decodeURIComponent);
    if (head !== HEAD || !institution || !to || to.length > 200 || more.length || (amount && !/^\d{1,15}(\.\d{1,4})?$/.test(amount))) return null;
    return { institution, to, amount: amount || undefined };
  } catch { return null; }
}

/** The dark squares as one path in a field of `size`. */
export function squares(text: string) {
  const code = qrcode(0, 'M');
  code.addData(text);
  code.make();
  const size = code.getModuleCount();
  let path = '';
  for (let y = 0; y < size; y++) for (let x = 0; x < size; x++) if (code.isDark(y, x)) path += `M${x} ${y}h1v1h-1z`;
  return { size, path };
}
