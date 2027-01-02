import { globSync, readFileSync } from 'node:fs';
import { fileURLToPath } from 'node:url';
import ts from 'typescript';

const frontend = fileURLToPath(new URL('../../../', import.meta.url));

/** Every text that the screens give to t(), in the order of the files, and then those that only stand on the PDF statement. */
export function usedTexts(): string[] {
  const found = new Set<string>();
  const take = (x: ts.Expression): void => {
    if (ts.isStringLiteralLike(x)) found.add(x.text);
    else if (ts.isConditionalExpression(x)) { take(x.whenTrue); take(x.whenFalse); }
    else if (ts.isParenthesizedExpression(x)) take(x.expression);
    else throw new Error(`t() needs a text that is written out: ${x.getSourceFile().fileName}: ${x.getText()}`);
  };
  for (const file of globSync('{apps/client-app/src,apps/field-app/src,apps/online-portal/src,packages/client-parts/src,packages/ui-mobile/src}/**/*.{ts,tsx}', { cwd: frontend }).sort()) {
    const source = ts.createSourceFile(file, readFileSync(frontend + file, 'utf8'), ts.ScriptTarget.Latest, true);
    const walk = (n: ts.Node): void => {
      if (ts.isCallExpression(n) && n.expression.getText() === 't' && n.arguments[0]) take(n.arguments[0]);
      ts.forEachChild(n, walk);
    };
    walk(source);
  }
  for (const x of JSON.parse(readFileSync(frontend + '../contracts/texts/statement.json', 'utf8')) as string[]) found.add(x);
  return [...found];
}
