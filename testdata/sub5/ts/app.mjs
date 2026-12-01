import { add, concat, utf16Length, sumList, divide, failIfNegative } from './textkit/wasm.ts';

console.log(String(add(2, 3)));
console.log(concat('héllo, ', '世界😀'));
console.log(String(utf16Length('a😀b')));
console.log(String(sumList([1, -2, 3])));
console.log(String(divide(1, 0)));
console.log(String(divide(0, 0)));
try {
  console.log(String(failIfNegative(-1)));
} catch (e) {
  console.log(e.constructor.name + ': ' + e.message);
}
