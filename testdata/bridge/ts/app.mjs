import { applyTwice, each, later, count } from './textkit/features.ts';

const seen = [];
console.log(String(applyTwice(4, (x) => x * 2)));
console.log(String(each([1, 2, 3], (x) => seen.push(x))));
console.log(JSON.stringify(seen));
console.log(String(await later(21)));
console.log(JSON.stringify([...count(5)]));
try {
  applyTwice(1, () => { throw new RangeError('callback failed'); });
} catch (e) {
  console.log(e.constructor.name + ': ' + e.message);
}
