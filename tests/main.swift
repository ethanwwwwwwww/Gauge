import Foundation

struct Case: Decodable {
    let model: String
    let input, output, write5m, write1h, read: Int?
    let time, usd: Double?
}

let data = try Data(contentsOf: URL(fileURLWithPath: "windows/internal/usage/testdata/costs.json"))
let cases = try JSONDecoder().decode([Case].self, from: data)
for c in cases {
    let record = UsageRecord(date: Date(timeIntervalSince1970: c.time ?? 0), model: c.model,
                             input: c.input ?? 0, output: c.output ?? 0,
                             write5m: c.write5m ?? 0, write1h: c.write1h ?? 0, read: c.read ?? 0)
    if let expected = c.usd {
        guard let cost = record.cost, abs(cost - expected) < 1e-10 else { fatalError(c.model) }
    } else {
        precondition(record.cost == nil, c.model)
    }
}
print("Swift pricing tests passed (\(cases.count) cases)")
