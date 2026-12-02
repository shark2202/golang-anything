export function applyTwice(x: number, f: (n: number) => number): number {
  return f(f(x));
}

export function each(xs: number[], f: (n: number) => void): number {
  for (const x of xs) f(x);
  return xs.length;
}

export async function later(x: number): Promise<number> {
  return -1000 < x && x < 1000 ? x * 2 : 0;
}

export function* count(n: number): Generator<number> {
  for (let i = 0; i < n; i++) yield i * i;
}

export function double(x: number): number {
  return x * 2;
}

export function boom(x: number): number {
  throw new RangeError('callback failed');
}
