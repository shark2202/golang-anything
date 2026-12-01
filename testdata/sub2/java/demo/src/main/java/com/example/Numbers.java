package com.example;

import java.util.List;

/** S2 fixture：只包含可跨 C ABI 的静态方法。 */
public final class Numbers {
    private Numbers() {}

    public static int add(int a, int b) {
        return a + b;
    }

    public static long mulLong(long a, long b) {
        return a * b;
    }

    public static String concat(String a, String b) {
        return a + b;
    }

    public static int utf16Length(String text) {
        return text.length();
    }

    public static int sumList(List<Integer> xs) {
        int total = 0;
        for (int x : xs) total += x;
        return total;
    }

    public static int divide(int a, int b) {
        return a / b;
    }

    public static boolean isEven(int x) {
        return x % 2 == 0;
    }
}
