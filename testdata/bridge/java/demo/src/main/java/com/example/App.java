package com.example;

import java.util.ArrayList;
import java.util.Arrays;
import java.util.Iterator;
import java.util.List;

public final class App {
    private App() {}

    public static void main(String[] args) throws Exception {
        System.out.println(Features.applyTwice(4, x -> x * 2));
        List<Long> seen = new ArrayList<>();
        System.out.println(Features.each(Arrays.asList(1L, 2L, 3L), seen::add));
        System.out.println(seen);
        System.out.println(Features.later(21).get());
        Iterator<Long> it = Features.count(5);
        List<Long> values = new ArrayList<>();
        while (it.hasNext()) values.add(it.next());
        System.out.println(values);
        try {
            Features.applyTwice(1, x -> {
                throw new IllegalArgumentException("callback failed");
            });
        } catch (Exception e) {
            System.out.println(e.getClass().getSimpleName() + ": " + e.getMessage());
        }
    }
}
