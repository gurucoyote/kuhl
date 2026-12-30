export const value = 5;

export function fail(o) {
  const n = o?.n ?? 1;
  throw new Error("line five " + n);
}
