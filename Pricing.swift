import Foundation

// USD per million tokens. A missing write rate means ordinary input pricing.
private struct Pricing: Decodable {
    let input, output, read: Double
    let writeShort, writeLong: Double?
    let threshold: Int?
    let longInputFactor, longOutputFactor: Double?
    let doubleFrom, writePremiumFrom: TimeInterval?
}

private let pricingTable: [String: Pricing] = {
    guard let url = Bundle.main.url(forResource: "pricing", withExtension: "json"),
          let data = try? Data(contentsOf: url),
          let prices = try? JSONDecoder().decode([String: Pricing].self, from: data)
    else { return [:] }
    return prices
}()

// Remove known deployment and effort suffixes only. A future version must
// never inherit the price of a similarly named model.
private func lookupPrice(_ model: String) -> Pricing? {
    var key = model.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
    if let last = key.split(separator: "/").last { key = String(last) }
    if key.hasSuffix("[1m]") { key.removeLast(4) }
    if key.hasPrefix("claude-") { key = key.replacingOccurrences(of: ".", with: "-") }
    if let price = pricingTable[key] { return price }
    let suffixes = ["-preview-customtools", "-preview", "-latest", "-thinking", "-none",
                    "-low", "-medium", "-high", "-xhigh", "-max"]
    if let suffix = suffixes.first(where: { key.hasSuffix($0) }) {
        key.removeLast(suffix.count)
    }
    if let range = key.range(of: #"-([0-9]{4}-?[0-9]{2}-?[0-9]{2}|[0-9]{3})$"#, options: .regularExpression) {
        key.removeSubrange(range)
    }
    if key.hasSuffix("-preview") { key.removeLast(8) }
    return pricingTable[key]
}

struct UsageRecord {
    let date: Date
    let model: String
    let input, output, write5m, write1h, read: Int

    var cost: Double? {
        guard let p = lookupPrice(model) else { return nil }
        let prompt = input + write5m + write1h + read
        let long = prompt > (p.threshold ?? Int.max)
        let time = date.timeIntervalSince1970
        let write = time >= (p.writePremiumFrom ?? .infinity) ? p.input * 1.25 : p.writeShort ?? p.input
        let inputCost = Double(input) * p.input + Double(read) * p.read
            + Double(write5m) * write + Double(write1h) * (p.writeLong ?? write)
        let sum = inputCost * (long ? p.longInputFactor ?? 1 : 1)
            + Double(output) * p.output * (long ? p.longOutputFactor ?? 1 : 1)
        return sum * (time >= (p.doubleFrom ?? .infinity) ? 2 : 1) / 1e6
    }
}
