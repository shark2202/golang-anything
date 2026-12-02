package com.example;

import java.util.Iterator;
import java.util.List;
import java.util.concurrent.CompletableFuture;
import java.util.function.Consumer;
import java.util.function.Function;

public final class Features {
    private Features() {}

    public static long applyTwice(long x, Function<Long, Long> f) {
        return f.apply(f.apply(x));
    }

    public static int each(List<Long> xs, Consumer<Long> f) {
        for (long x : xs) f.accept(x);
        return xs.size();
    }

    public static CompletableFuture<Long> later(long x) {
        return CompletableFuture.completedFuture(-1000 < x && x < 1000 ? x * 2 : 0L);
    }

    public static Iterator<Long> count(long n) {
        return new Iterator<Long>() {
            private long i = 0;

            public boolean hasNext() {
                return i < n;
            }

            public Long next() {
                long value = i * i;
                i++;
                return value;
            }
        };
    }

    public static long doubleIt(long x) {
        return x * 2;
    }

    public static long boom(long x) {
        throw new IllegalArgumentException("callback failed");
    }
}
