/** A browser gives r and s beside each other. Everybody else wants them in ASN.1. */
export function asn1(raw: Uint8Array): Uint8Array {
  const number = (part: Uint8Array) => {
    let at = 0;
    while (at < part.length - 1 && part[at] === 0) at++;
    const short = part.subarray(at);
    const body = short[0]! & 0x80 ? [0, ...short] : [...short];
    return [0x02, body.length, ...body];
  };
  const both = [...number(raw.subarray(0, 32)), ...number(raw.subarray(32, 64))];
  return Uint8Array.from([0x30, both.length, ...both]);
}
