package com.example;

import java.util.List;

public final class App {
    public static void main(String[] args) {
        Wallet a = new Wallet("Ada", 10);
        Wallet b = new Wallet("Bob", 0);
        System.out.println("Wallet " + a.owner() + " " + a.balance());
        System.out.println(a.deposit(5));
        a.addTag("alpha");
        a.addTag("beta");
        System.out.println(a.tags());
        System.out.println(a.currency() + " " + (a.currency() == Currency.USD));
        a.setCurrency(Currency.EUR);
        System.out.println(a.currency() + " " + (a.currency() == Currency.EUR));
        System.out.println(a.transferTo(b, 2) + " " + a.balance() + " " + b.balance());
        try {
            a.withdraw(1000);
        } catch (IllegalArgumentException e) {
            System.out.println(e.getClass().getSimpleName() + ": " + e.getMessage());
        }
        try {
            a.deposit(0);
        } catch (IllegalArgumentException e) {
            System.out.println(e.getClass().getSimpleName() + ": " + e.getMessage());
        }
        List<String> tags = a.tags();
        System.out.println(tags.getClass().getSimpleName() + " " + tags);
        System.out.println((b instanceof Wallet) + " " + (a == b) + " " + (a == a));
    }
}
