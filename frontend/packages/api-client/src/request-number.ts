/**
 * Makes the number that protects against doing something twice: a UUID of
 * version 7, which starts with the time.
 *
 * Make it once, when the person opens the form, and use the same number for
 * every further try. A new number means a new payment.
 *
 * `clockDifference` is server time minus the time of this device, in
 * milliseconds. The server refuses a number whose time is far away.
 */
export function newRequestNumber(clockDifference = 0): string {
  const bytes = crypto.getRandomValues(new Uint8Array(16));
  let time = Math.floor(Date.now() + clockDifference);
  for (let i = 5; i >= 0; i--) {
    bytes[i] = time % 256;
    time = Math.floor(time / 256);
  }
  bytes[6] = (bytes[6]! & 0x0f) | 0x70;
  bytes[8] = (bytes[8]! & 0x3f) | 0x80;
  const hex = Array.from(bytes, (b) => b.toString(16).padStart(2, "0")).join("");
  return `${hex.slice(0, 8)}-${hex.slice(8, 12)}-${hex.slice(12, 16)}-${hex.slice(16, 20)}-${hex.slice(20)}`;
}
