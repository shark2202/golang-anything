import Foundation

func add(_ a: Int, _ b: Int) -> Int { a + b }

func greet(_ name: String) -> String { "Hello, " + name }

func scale(_ x: Double) -> Double { x * 2.5 }

func clamp(_ x: Float) -> Float { max(0, min(1, x)) }

func sum(_ xs: [Int]) -> Int { xs.reduce(0, +) }

func lookup(_ map: [String: Int], _ key: String) -> Int { map[key] ?? -1 }

func pick(_ flag: Bool) -> String { flag ? "yes" : "no" }

func maybe(_ x: Int?) -> Int { x ?? 0 }

func fail(_ x: Int) throws -> Int {
    if x < 0 {
        throw NSError(domain: "Slug", code: 1, userInfo: [NSLocalizedDescriptionKey: "negative"])
    }
    return x
}
