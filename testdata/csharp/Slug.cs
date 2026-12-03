using System;
using System.Collections.Generic;

namespace Acme.Textkit
{
    public record Point(int X, int Y);

    public static class Slug
    {
        private static int calls;

        public static int Add(int a, int b) => a + b;

        public static string Greet(string name, string ending = "!") => "Hello, " + name + ending;

        public static int Sum(List<int> xs)
        {
            var total = 0;
            foreach (var x in xs) total += x;
            return total;
        }

        public static int Abs(int x)
        {
            if (x < 0) throw new ArgumentException("x must not be negative");
            return Math.Abs(x);
        }

        public static int Or(int? value, int fallback) => value ?? fallback;

        public static int Get(Dictionary<string, int> map, string key)
        {
            int value;
            return map.TryGetValue(key, out value) ? value : -1;
        }

        public static Point Move(Point point, int dx, int dy) =>
            point with { X = point.X + dx, Y = point.Y + dy };

        public static Point Make(int x) => new Point(x, x * 2);

        public static int SumX(List<Point> points)
        {
            var total = 0;
            foreach (var point in points) total += point.X;
            return total;
        }

        public static void Shout(string text)
        {
            Console.WriteLine(text);
        }

        public static void BumpCount(Dictionary<string, int> map)
        {
            int value;
            map.TryGetValue("x", out value);
            map["x"] = value + 1;
        }

        // Reads the clock: the port cannot carry that state.
        public static int Clock() => DateTime.Now.Year;

        // Bumps static state: kept in C#.
        public static int Bump() { return ++calls; }

    }

    public static class Failures
    {
        public class Boom : Exception
        {
            public Boom(string message) : base(message) { }
        }

        public static int Nested() => throw new Boom("nested");
    }

    public class Widget
    {
        // Not static: kept in C#.
        public int Instance() => 1;
    }
}
