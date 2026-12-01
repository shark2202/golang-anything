export function add(a: number, b: number): number {
  return a + b;
}

export function concat(a: string, b: string): string {
  return a + b;
}

export function utf16Length(text: string): number {
  return text.length;
}

export function sumList(xs: number[]): number {
  let total = 0;
  for (const x of xs) total += x;
  return total;
}

export function divide(a: number, b: number): number {
  return a / b;
}

export function failIfNegative(n: number): number {
  if (n < 0) throw new RangeError("must not be negative");
  return n;
}
