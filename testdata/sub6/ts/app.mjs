import { Currency, Wallet } from './textkit/wallet.ts';

const a = new Wallet('Ada', 10);
const b = new Wallet('Bob');
console.log(a.constructor.name, a.owner(), a.balance());
console.log(a.deposit(5));
a.addTag('alpha');
a.addTag('beta');
console.log(a.tags());
console.log(a.currency(), a.currency() === Currency.USD);
a.setCurrency(Currency.EUR);
console.log(a.currency(), a.currency() === Currency.EUR);
console.log(a.transferTo(b, 2), a.balance(), b.balance());
console.log(a.merge(new Map([['first', [1, 2]], ['second', [3, 4, 5]]])));
for (const action of [() => a.withdraw(1000), () => a.deposit(0)]) {
  try {
    action();
  } catch (error) {
    console.log(error.constructor.name + ': ' + error.message);
  }
}
console.log(b instanceof Wallet, a === b, a === a);
