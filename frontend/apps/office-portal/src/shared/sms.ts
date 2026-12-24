/**
 * Counts the letters and parts of an SMS the way the message program does
 * (backend/message/internal/texts), because each part costs money.
 */
const short = '@£$¥èéùìòÇ\nØø\rÅåΔ_ΦΓΛΩΠΨΣΘΞÆæßÉ !"#¤%&\'()*+,-./0123456789:;<=>?¡ABCDEFGHIJKLMNOPQRSTUVWXYZÄÖÑÜ§¿abcdefghijklmnopqrstuvwxyzäöñüà';
const double = '^{}\\[~]|€';

export function smsSize(text: string): { letters: number; parts: number } {
  let letters = 0;
  let [one, many] = [160, 153];
  for (const letter of text) {
    if (short.includes(letter)) letters += 1;
    else if (double.includes(letter)) letters += 2;
    else {
      // One letter outside the SMS alphabet, such as an Amharic one, changes the whole message.
      letters = text.length;
      [one, many] = [70, 67];
      break;
    }
  }
  return { letters, parts: letters <= one ? 1 : Math.ceil(letters / many) };
}

/** Puts the samples into the fields of a text. */
export const filled = (text: string, fields: { name: string; sample: string }[]) =>
  text.replace(/\[([a-z_]+)\]/g, (whole, name: string) => fields.find((f) => f.name === name)?.sample ?? whole);
