import assert from "node:assert/strict";
import { test } from "node:test";
import { newRequestNumber } from "./request-number";

const timeOf = (n: string) => parseInt(n.replace(/-/g, "").slice(0, 12), 16);

test("a request number is a UUID of version 7 with the time of now", () => {
  const n = newRequestNumber();
  assert.match(n, /^[0-9a-f]{8}-[0-9a-f]{4}-7[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/);
  assert.ok(Math.abs(timeOf(n) - Date.now()) < 1000);
  assert.notEqual(n, newRequestNumber());
});

test("a wrong clock is corrected", () => {
  const day = 86_400_000;
  assert.ok(Math.abs(timeOf(newRequestNumber(-3 * day)) - (Date.now() - 3 * day)) < 1000);
});
