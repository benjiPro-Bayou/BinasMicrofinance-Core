/** The two decimals of WCAG 2: 4.5 is the least for normal text. */
export const LEAST_CONTRAST = 4.5;

const part = (hex: string, at: number) => {
  const c = Number.parseInt(hex.slice(at, at + 2), 16) / 255;
  return c <= 0.04045 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4;
};
const light = (hex: string) => 0.2126 * part(hex, 1) + 0.7152 * part(hex, 3) + 0.0722 * part(hex, 5);

export const isColor = (text: string) => /^#[0-9a-f]{6}$/i.test(text);

/** How well one color can be read on another, from 1 to 21. */
export function contrast(a: string, b: string): number {
  const [low, high] = [light(a), light(b)].sort((x, y) => x - y) as [number, number];
  return (high + 0.05) / (low + 0.05);
}

/** Whether white words can be read on this color, as in the menu and on buttons. */
export const readable = (color: string) => isColor(color) && contrast(color, '#ffffff') >= LEAST_CONTRAST;
