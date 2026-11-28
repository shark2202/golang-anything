package com.example;

import java.util.ArrayList;
import java.util.List;
import java.util.Locale;

/** fixture 中要移植到 Go 的文本工具。 */
public final class TextKit {
    private TextKit() {}

    /** 转小写，把非字母数字的连续片段换成短横线，再去掉首尾短横线。 */
    public static String slugify(String text, int maxLength) {
        StringBuilder b = new StringBuilder();
        boolean lastDash = false;
        String lower = text.toLowerCase(Locale.ROOT);
        for (int i = 0; i < lower.length(); i++) {
            char c = lower.charAt(i);
            if (Character.isLetterOrDigit(c)) {
                b.append(c);
                lastDash = false;
            } else if (!lastDash) {
                b.append('-');
                lastDash = true;
            }
        }
        String slug = b.toString();
        while (slug.startsWith("-")) slug = slug.substring(1);
        while (slug.endsWith("-")) slug = slug.substring(0, slug.length() - 1);
        if (slug.length() > maxLength) {
            slug = slug.substring(0, maxLength);
            while (slug.endsWith("-")) slug = slug.substring(0, slug.length() - 1);
        }
        return slug;
    }

    /** 按空白切分后，统计非空片段的数量。 */
    public static int wordCount(String text) {
        if (text == null) return 0;
        String trimmed = text.trim();
        if (trimmed.isEmpty()) return 0;
        return trimmed.split("\\s+").length;
    }

    /** 超过 limit 个 UTF-16 单元时截断并追加省略号；limit 为负时抛出异常。 */
    public static String truncate(String text, int limit) {
        if (limit < 0) throw new IllegalArgumentException("limit must not be negative");
        if (text.length() <= limit) return text;
        return text.substring(0, limit) + "...";
    }

    /** 把列表中的整数相加。 */
    public static int sum(List<Integer> xs) {
        int total = 0;
        for (int x : xs) total += x;
        return total;
    }

    /** 按空白切分并转小写。 */
    public static List<String> words(String text) {
        List<String> out = new ArrayList<>();
        for (String w : text.trim().split("\\s+")) {
            if (!w.isEmpty()) out.add(w.toLowerCase(Locale.ROOT));
        }
        return out;
    }

    /** 实例方法应保留在 Java 中。 */
    public String instanceOnly(String text) {
        return text;
    }

    /** 重载应保留在 Java 中。 */
    public static int overloaded(int x) { return x; }

    public static String overloaded(String x) { return x; }
}
