package com.example;

import java.util.ArrayList;
import java.util.List;

enum Currency {
    USD("usd"),
    EUR("eur");

    private final String wire;

    Currency(String wire) {
        this.wire = wire;
    }

    public String wireValue() {
        return wire;
    }
}

public final class Wallet {
    private String owner;
    private int balance;
    private Currency currency = Currency.USD;
    private final List<String> tags = new ArrayList<>();

    public Wallet(String owner, int balance) {
        this.owner = owner;
        this.balance = balance;
    }

    public String owner() {
        return owner;
    }

    public int balance() {
        return balance;
    }

    public int deposit(int amount) {
        if (amount <= 0) {
            throw new IllegalArgumentException("amount must be positive");
        }
        balance += amount;
        return balance;
    }

    public int withdraw(int amount) {
        if (amount <= 0) {
            throw new IllegalArgumentException("amount must be positive");
        }
        if (amount > balance) {
            throw new IllegalArgumentException("insufficient funds");
        }
        balance -= amount;
        return balance;
    }

    public void addTag(String tag) {
        tags.add(tag);
    }

    public List<String> tags() {
        return new ArrayList<>(tags);
    }

    public Currency currency() {
        return currency;
    }

    public void setCurrency(Currency currency) {
        this.currency = currency;
    }

    public int transferTo(Wallet other, int amount) {
        withdraw(amount);
        other.deposit(amount);
        return balance;
    }
}
