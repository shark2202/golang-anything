package com.example;

import java.util.Arrays;

/** 未改动的调用点：用原类名和静态方法签名调用 Numbers。 */
public final class App {
    private App() {}

    public static void main(String[] args) {
        System.out.println(Numbers.add(2, 3));
        System.out.println(Numbers.mulLong(10000000000L, 3));
        System.out.println(Numbers.concat("héllo, ", "世界😀"));
        System.out.println(Numbers.utf16Length("a😀b"));
        System.out.println(Numbers.sumList(Arrays.asList(1, -2, 3)));
        System.out.println(Numbers.isEven(-4));
        System.out.println(Numbers.isEven(-3));
        try {
            System.out.println(Numbers.divide(1, 0));
        } catch (ArithmeticException e) {
            System.out.println(e.getClass().getSimpleName() + ": " + e.getMessage());
        }
    }
}
