import AppKit
import Foundation
import Network
import ServiceManagement
import SwiftUI
import UserNotifications

// MARK: - Provider

enum Provider: String, CaseIterable, Identifiable {
    case claude, antigravity, codex, geminiWeb
    var id: String { rawValue }

    var symbol: String {
        switch self {
        case .claude: return "✳"
        case .antigravity: return "✦"
        case .codex: return "◎"
        case .geminiWeb: return "✧"
        }
    }

    var name: String {
        switch self {
        case .claude: return "Claude Code"
        case .antigravity: return "Antigravity"
        case .codex: return "Codex"
        case .geminiWeb: return "Gemini 网页版"
        }
    }

    var shortName: String {
        switch self {
        case .claude: return "Claude"
        case .antigravity: return "Antigravity"
        case .codex: return "Codex"
        case .geminiWeb: return "Gemini"
        }
    }

    var accentColor: Color {
        switch self {
        case .claude: return Color(red: 0.86, green: 0.47, blue: 0.32)
        case .antigravity: return Color(red: 0.33, green: 0.52, blue: 0.96)
        case .codex: return Color(red: 0.14, green: 0.68, blue: 0.52)
        case .geminiWeb: return Color(red: 0.61, green: 0.42, blue: 1.0)
        }
    }

    var defaultsKey: String { "providerEnabled.\(rawValue)" }

    var defaultEnabled: Bool { self != .geminiWeb }
}

// MARK: - Shared Fetch Error

enum FetchError: Error {
    case noCredentials(String)
    case notInstalled(String)
    case unauthorized(String)
    case http(Int)
    case rateLimited(until: Date)
    case network(String)
    case commandFailed(String)
    case parse

    var message: String {
        switch self {
        case .noCredentials(let app): return "未找到 \(app) 登录凭证"
        case .notInstalled(let tool): return "未找到 \(tool) 可执行文件"
        case .unauthorized(let app): return "凭证已过期 — 打开一次 \(app) 即可刷新"
        case .http(let code): return "接口错误 (HTTP \(code))"
        case .rateLimited(let until):
            let m = max(0, Int(until.timeIntervalSinceNow) / 60)
            return "接口限流，约 \(m + 1) 分钟后重试"
        case .network(let msg): return "网络错误：\(msg)"
        case .commandFailed(let msg): return "命令失败：\(msg)"
        case .parse: return "响应解析失败"
        }
    }
}

// MARK: - Claude API model (api.anthropic.com/api/oauth/usage)

struct UsageResponse: Decodable {
    struct Window: Decodable {
        let utilization: Double?
        let resetsAt: String?
    }
    struct ScopeModel: Decodable { let displayName: String? }
    struct Scope: Decodable { let model: ScopeModel? }
    struct Limit: Decodable {
        let kind: String?
        let group: String?
        let percent: Double?
        let severity: String?
        let resetsAt: String?
        let scope: Scope?
    }
    struct Money: Decodable {
        let amountMinor: Int?
        let exponent: Int?
    }
    struct Spend: Decodable {
        let used: Money?
        let limit: Money?
        let enabled: Bool?
    }
    let fiveHour: Window?
    let sevenDay: Window?
    let limits: [Limit]?
    let spend: Spend?
}

// MARK: - Antigravity CLI model (`agy usage --json`)

struct AntigravityUsageResponse: Decodable {
    struct Bucket: Decodable {
        let id: String?
        let name: String?
        let description: String?
        let window: String?  // "5h" or "weekly"
        let remainingFraction: Double?
        let resetTime: String?

        var usedPercent: Double {
            let rem = max(0.0, min(1.0, remainingFraction ?? 1.0))
            return (1.0 - rem) * 100.0
        }

        var windowLabel: String {
            switch window {
            case "5h": return "5 小时"
            case "weekly": return "每周"
            default: return name ?? window ?? "限额"
            }
        }
    }
    struct Group: Decodable {
        let name: String
        let description: String?
        let buckets: [Bucket]
    }
    struct CommandData: Decodable {
        let description: String?
        let groups: [Group]?
    }
    struct Command: Decodable {
        let name: String?
        let data: CommandData?
    }
    let status: String?
    let command: Command?

    var groups: [Group] { command?.data?.groups ?? [] }

    var maxFiveHourBucket: Bucket? {
        groups.flatMap(\.buckets)
            .filter { $0.window == "5h" }
            .max(by: { $0.usedPercent < $1.usedPercent })
    }

    var maxWeeklyPercent: Double? {
        groups.flatMap(\.buckets)
            .filter { $0.window == "weekly" }
            .map(\.usedPercent)
            .max()
    }
}

// MARK: - Codex API model (chatgpt.com/backend-api/wham/usage)

struct CodexUsageResponse: Decodable {
    struct Window: Decodable {
        let usedPercent: Double?
        let limitWindowSeconds: Int?
        let resetAfterSeconds: Int?
        let resetAt: Double?

        var resetDate: Date? {
            if let ts = resetAt { return Date(timeIntervalSince1970: ts) }
            if let after = resetAfterSeconds { return Date().addingTimeInterval(Double(after)) }
            return nil
        }

        var isWeeklyOrLonger: Bool {
            (limitWindowSeconds ?? 0) >= 86400 * 5
        }

        var windowLabel: String {
            guard let secs = limitWindowSeconds else { return "限额窗口" }
            if secs == 604800 { return "每周额度" }
            if secs >= 86400, secs % 86400 == 0 { return "\(secs / 86400) 天窗口" }
            if secs >= 3600, secs % 3600 == 0 { return "\(secs / 3600) 小时窗口" }
            if secs >= 3600 { return String(format: "%.1f 小时窗口", Double(secs) / 3600.0) }
            return "\(max(1, secs / 60)) 分钟窗口"
        }
    }
    struct RateLimit: Decodable {
        let allowed: Bool?
        let limitReached: Bool?
        let primaryWindow: Window?
        let secondaryWindow: Window?
    }
    struct AdditionalRateLimit: Decodable {
        let limitName: String?
        let rateLimit: RateLimit?
    }
    struct Credits: Decodable {
        let hasCredits: Bool?
        let unlimited: Bool?
        let overageLimitReached: Bool?
        let balance: String?

        enum CodingKeys: String, CodingKey {
            case hasCredits, unlimited, overageLimitReached, balance
        }

        init(from decoder: Decoder) throws {
            let c = try decoder.container(keyedBy: CodingKeys.self)
            hasCredits = try? c.decode(Bool.self, forKey: .hasCredits)
            unlimited = try? c.decode(Bool.self, forKey: .unlimited)
            overageLimitReached = try? c.decode(Bool.self, forKey: .overageLimitReached)
            if let s = try? c.decode(String.self, forKey: .balance) {
                balance = s
            } else if let d = try? c.decode(Double.self, forKey: .balance) {
                balance = String(format: "%.2f", d)
            } else {
                balance = nil
            }
        }
    }

    let planType: String?
    let rateLimit: RateLimit?
    let codeReviewRateLimit: RateLimit?
    let additionalRateLimits: [AdditionalRateLimit]?
    let credits: Credits?

    var formattedPlan: String? {
        guard let raw = planType, !raw.isEmpty else { return nil }
        let cleaned = raw
            .replacingOccurrences(of: "self_serve_", with: "")
            .replacingOccurrences(of: "_", with: " ")
            .split(separator: " ")
            .map { word -> String in
                let w = String(word)
                if w.lowercased() == "prolite" { return "Pro Lite" }
                return w.prefix(1).uppercased() + w.dropFirst()
            }
            .joined(separator: " ")
        return cleaned
    }

    var statusWindow: Window? {
        let windows = [rateLimit?.primaryWindow, rateLimit?.secondaryWindow].compactMap { $0 }
        return windows.first(where: { !$0.isWeeklyOrLonger }) ?? rateLimit?.primaryWindow
    }

    var weeklyWarningPercent: Double? {
        guard let main = statusWindow, !main.isWeeklyOrLonger else { return nil }
        let windows = [rateLimit?.primaryWindow, rateLimit?.secondaryWindow].compactMap { $0 }
        return windows.filter(\.isWeeklyOrLonger).compactMap(\.usedPercent).max()
    }
}

// MARK: - Credentials & External Tools

struct ClaudeCredential {
    let token: String
    let expiresAt: Date?
}

func readClaudeCredential() -> ClaudeCredential? {
    let p = Process()
    p.executableURL = URL(fileURLWithPath: "/usr/bin/security")
    p.arguments = ["find-generic-password", "-s", "Claude Code-credentials", "-w"]
    let out = Pipe()
    p.standardOutput = out
    p.standardError = FileHandle.nullDevice
    do { try p.run() } catch { return nil }
    let data = out.fileHandleForReading.readDataToEndOfFile()
    p.waitUntilExit()
    guard p.terminationStatus == 0,
          let json = try? JSONSerialization.jsonObject(with: data) as? [String: Any],
          let oauth = json["claudeAiOauth"] as? [String: Any],
          let token = oauth["accessToken"] as? String
    else { return nil }
    let expiresAt = (oauth["expiresAt"] as? Double).map { Date(timeIntervalSince1970: $0 / 1000) }
    return ClaudeCredential(token: token, expiresAt: expiresAt)
}

struct CodexCredential {
    let accessToken: String
    let accountId: String?
}

func readCodexCredential() -> CodexCredential? {
    let url = FileManager.default.homeDirectoryForCurrentUser
        .appendingPathComponent(".codex/auth.json")
    guard let data = try? Data(contentsOf: url),
          let json = try? JSONSerialization.jsonObject(with: data) as? [String: Any]
    else { return nil }
    let tokens = json["tokens"] as? [String: Any]
    guard let accessToken = (tokens?["access_token"] as? String) ?? (json["access_token"] as? String),
          !accessToken.isEmpty
    else { return nil }
    let accountId = (tokens?["account_id"] as? String) ?? (json["account_id"] as? String)
    return CodexCredential(accessToken: accessToken, accountId: accountId)
}

func findAgyBinary() -> String? {
    let home = FileManager.default.homeDirectoryForCurrentUser.path
    var candidates = [
        "\(home)/.local/bin/agy",
        "/opt/homebrew/bin/agy",
        "/usr/local/bin/agy",
        "/usr/bin/agy",
    ]
    if let pathEnv = ProcessInfo.processInfo.environment["PATH"] {
        for dir in pathEnv.split(separator: ":") {
            candidates.append("\(dir)/agy")
        }
    }
    return candidates.first { FileManager.default.isExecutableFile(atPath: $0) }
}

func runAgyUsage() -> Result<AntigravityUsageResponse, FetchError> {
    guard let bin = findAgyBinary() else {
        return .failure(.notInstalled("agy"))
    }
    let p = Process()
    p.executableURL = URL(fileURLWithPath: bin)
    p.arguments = ["usage", "--json"]
    var env = ProcessInfo.processInfo.environment
    let home = FileManager.default.homeDirectoryForCurrentUser.path
    env["HOME"] = home
    let extraPath = "\(home)/.local/bin:/opt/homebrew/bin:/usr/local/bin"
    env["PATH"] = env["PATH"].map { "\(extraPath):\($0)" } ?? "\(extraPath):/usr/bin:/bin"
    p.environment = env

    let out = Pipe()
    let err = Pipe()
    p.standardOutput = out
    p.standardError = err

    do { try p.run() } catch {
        return .failure(.commandFailed(error.localizedDescription))
    }

    var timedOut = false
    let timeoutWork = DispatchWorkItem {
        if p.isRunning {
            timedOut = true
            p.terminate()
        }
    }
    DispatchQueue.global(qos: .utility).asyncAfter(deadline: .now() + 20, execute: timeoutWork)

    let outData = out.fileHandleForReading.readDataToEndOfFile()
    let errData = err.fileHandleForReading.readDataToEndOfFile()
    p.waitUntilExit()
    timeoutWork.cancel()

    if timedOut {
        return .failure(.network("agy usage 超时"))
    }
    guard p.terminationStatus == 0 else {
        let msg = String(data: errData, encoding: .utf8)?
            .split(separator: "\n").last.map(String.init)?
            .trimmingCharacters(in: .whitespacesAndNewlines) ?? "退出码 \(p.terminationStatus)"
        return .failure(.commandFailed(msg))
    }

    let jsonData: Data
    if let idx = outData.firstIndex(of: 0x7B) {
        jsonData = outData[idx...]
    } else {
        jsonData = outData
    }
    let dec = JSONDecoder()
    dec.keyDecodingStrategy = .convertFromSnakeCase
    guard let parsed = try? dec.decode(AntigravityUsageResponse.self, from: jsonData),
          parsed.status == "SUCCESS" || !parsed.groups.isEmpty
    else {
        return .failure(.parse)
    }
    return .success(parsed)
}

// MARK: - Helpers

func parseDate(_ s: String?) -> Date? {
    guard let s = s, !s.isEmpty else { return nil }
    let stripped = s.replacingOccurrences(of: #"\.\d+"#, with: "", options: .regularExpression)
    let f = ISO8601DateFormatter()
    f.formatOptions = [.withInternetDateTime]
    return f.date(from: stripped)
}

func resetShortText(date: Date?) -> String {
    guard let date = date else { return "" }
    let remain = date.timeIntervalSinceNow
    if remain <= 0 { return "即将重置" }
    let d = Int(remain) / 86400
    let h = (Int(remain) % 86400) / 3600
    let m = (Int(remain) % 3600) / 60
    if d > 0 { return "剩 \(d)天\(h)小时" }
    if h > 0 { return "剩 \(h)小时\(m)分" }
    return "剩 \(m)分钟"
}

func resetDescription(date: Date?) -> String {
    guard let date = date else { return "" }
    let remain = date.timeIntervalSinceNow
    let df = DateFormatter()
    df.locale = Locale(identifier: "zh_CN")
    df.dateFormat = remain > 22 * 3600 ? "E HH:mm" : "HH:mm"
    let abs = df.string(from: date)
    if remain <= 0 { return "即将重置" }
    return "\(abs) 重置 · \(resetShortText(date: date))"
}

func colorFor(percent: Double) -> NSColor {
    if percent >= 90 { return .systemRed }
    if percent >= 70 { return .systemOrange }
    return .labelColor
}

func barColor(percent: Double, accent: Color) -> Color {
    if percent >= 90 { return .red }
    if percent >= 70 { return .orange }
    return accent
}

func formatTokens(_ n: Int) -> String {
    let d = Double(n)
    if d >= 1e9 { return String(format: "%.2fB", d / 1e9) }
    if d >= 1e6 { return String(format: "%.1fM", d / 1e6) }
    if d >= 1e3 { return String(format: "%.0fK", d / 1e3) }
    return "\(n)"
}

func formatCost(_ c: Double, hasUnpriced: Bool = false) -> String {
    let str = c >= 100 ? String(format: "$%.1f", c) : String(format: "$%.2f", c)
    return str + (hasUnpriced ? "+" : "")
}

func formatTime(_ date: Date) -> String {
    let df = DateFormatter()
    df.dateFormat = "HH:mm"
    return df.string(from: date)
}

// MARK: - Pricing & Local Stats

struct TokenTotals {
    var input = 0, output = 0, cacheWrite = 0, cacheRead = 0
    var count = 0
    var cost = 0.0
    var hasUnpriced = false

    var total: Int { input + output + cacheWrite + cacheRead }

    mutating func add(_ r: UsageRecord) {
        input += r.input
        output += r.output
        cacheWrite += r.write5m + r.write1h
        cacheRead += r.read
        count += 1
        if let c = r.cost { cost += c } else { hasUnpriced = true }
    }
}

struct ModelStat: Identifiable {
    var id: String { model }
    let model: String
    let totals: TokenTotals
}

struct LocalSummary {
    var today = TokenTotals()
    var week = TokenTotals()
    var weekByModel: [ModelStat] = []
    var rateLimitedToday = 0
}

func summarizeRecords(_ records: [String: UsageRecord]) -> LocalSummary {
    var summary = LocalSummary()
    var byModel: [String: TokenTotals] = [:]
    let startOfToday = Calendar.current.startOfDay(for: Date())
    for r in records.values {
        summary.week.add(r)
        byModel[r.model, default: TokenTotals()].add(r)
        if r.date >= startOfToday { summary.today.add(r) }
    }
    summary.weekByModel = byModel
        .map { ModelStat(model: $0.key, totals: $0.value) }
        .sorted {
            if $0.totals.cost != $1.totals.cost { return $0.totals.cost > $1.totals.cost }
            return $0.totals.total > $1.totals.total
        }
    return summary
}

final class LocalStats {
    let queue = DispatchQueue(label: "local-stats")
    private let root = FileManager.default.homeDirectoryForCurrentUser
        .appendingPathComponent(".claude/projects")
    private var offsets: [String: UInt64] = [:]
    private var records: [String: UsageRecord] = [:]
    private let usageMarker = Data("\"usage\"".utf8)
    private let iso: ISO8601DateFormatter = {
        let f = ISO8601DateFormatter()
        f.formatOptions = [.withInternetDateTime, .withFractionalSeconds]
        return f
    }()

    func scan() -> LocalSummary {
        let cutoff = Date().addingTimeInterval(-7 * 86400)
        let keys: [URLResourceKey] = [.contentModificationDateKey, .fileSizeKey]
        if let en = FileManager.default.enumerator(at: root, includingPropertiesForKeys: keys) {
            for case let url as URL in en where url.pathExtension == "jsonl" {
                let vals = try? url.resourceValues(forKeys: Set(keys))
                guard let mtime = vals?.contentModificationDate, mtime > cutoff else { continue }
                readNewLines(url, size: UInt64(vals?.fileSize ?? 0), cutoff: cutoff)
            }
        }
        records = records.filter { $0.value.date > cutoff }
        return summarizeRecords(records)
    }

    private func readNewLines(_ url: URL, size: UInt64, cutoff: Date) {
        var offset = offsets[url.path] ?? 0
        if size < offset { offset = 0 }
        guard size > offset, let fh = try? FileHandle(forReadingFrom: url) else { return }
        defer { try? fh.close() }
        guard (try? fh.seek(toOffset: offset)) != nil,
              let data = try? fh.readToEnd(),
              let lastNewline = data.lastIndex(of: 0x0A)
        else { return }
        offsets[url.path] = offset + UInt64(lastNewline - data.startIndex + 1)
        for line in data[data.startIndex...lastNewline].split(separator: 0x0A)
        where line.range(of: usageMarker) != nil {
            parse(line, cutoff: cutoff)
        }
    }

    private func parse(_ line: Data, cutoff: Date) {
        guard let obj = try? JSONSerialization.jsonObject(with: line) as? [String: Any],
              obj["type"] as? String == "assistant",
              let msg = obj["message"] as? [String: Any],
              let id = msg["id"] as? String,
              let model = msg["model"] as? String, model != "<synthetic>",
              let u = msg["usage"] as? [String: Any],
              let ts = obj["timestamp"] as? String,
              let date = iso.date(from: ts), date > cutoff
        else { return }
        func n(_ d: [String: Any]?, _ k: String) -> Int { (d?[k] as? NSNumber)?.intValue ?? 0 }
        let cc = u["cache_creation"] as? [String: Any]
        records[id] = UsageRecord(
            date: date,
            model: model.replacingOccurrences(of: "[1m]", with: ""),
            input: n(u, "input_tokens"),
            output: n(u, "output_tokens"),
            write5m: cc == nil ? n(u, "cache_creation_input_tokens") : n(cc, "ephemeral_5m_input_tokens"),
            write1h: n(cc, "ephemeral_1h_input_tokens"),
            read: n(u, "cache_read_input_tokens"))
    }
}

final class AntigravityLocalStats {
    private let roots: [URL] = {
        let home = FileManager.default.homeDirectoryForCurrentUser
        return [
            home.appendingPathComponent(".gemini/antigravity-cli/brain"),
            home.appendingPathComponent(".gemini/antigravity/brain"),
        ]
    }()
    private var offsets: [String: UInt64] = [:]
    private var records: [String: UsageRecord] = [:]
    private let marker = Data("\"input_tokens\"".utf8)

    func scan() -> LocalSummary {
        let cutoff = Date().addingTimeInterval(-7 * 86400)
        let keys: [URLResourceKey] = [.contentModificationDateKey, .fileSizeKey]
        let fm = FileManager.default
        for root in roots {
            guard let convDirs = try? fm.contentsOfDirectory(at: root, includingPropertiesForKeys: nil) else { continue }
            for convDir in convDirs {
                let url = convDir.appendingPathComponent(".system_generated/logs/transcript.jsonl")
                guard let vals = try? url.resourceValues(forKeys: Set(keys)),
                      let mtime = vals.contentModificationDate, mtime > cutoff
                else { continue }
                readNewLines(url, convId: convDir.lastPathComponent, size: UInt64(vals.fileSize ?? 0), cutoff: cutoff)
            }
        }
        records = records.filter { $0.value.date > cutoff }
        return summarizeRecords(records)
    }

    private func readNewLines(_ url: URL, convId: String, size: UInt64, cutoff: Date) {
        var offset = offsets[url.path] ?? 0
        if size < offset { offset = 0 }
        guard size > offset, let fh = try? FileHandle(forReadingFrom: url) else { return }
        defer { try? fh.close() }
        guard (try? fh.seek(toOffset: offset)) != nil,
              let data = try? fh.readToEnd(),
              let lastNewline = data.lastIndex(of: 0x0A)
        else { return }
        offsets[url.path] = offset + UInt64(lastNewline - data.startIndex + 1)
        for line in data[data.startIndex...lastNewline].split(separator: 0x0A)
        where line.range(of: marker) != nil {
            parse(line, convId: convId, cutoff: cutoff)
        }
    }

    private func normalizeModel(_ raw: String) -> String {
        for suffix in ["-none", "-low", "-medium", "-high", "-xhigh", "-max"] {
            if raw.hasSuffix(suffix) {
                return String(raw.dropLast(suffix.count))
            }
        }
        return raw
    }

    private func parse(_ line: Data, convId: String, cutoff: Date) {
        guard let obj = try? JSONSerialization.jsonObject(with: line) as? [String: Any],
              let rawModel = obj["model"] as? String, !rawModel.isEmpty,
              let ts = obj["created_at"] as? String,
              let date = parseDate(ts), date > cutoff
        else { return }
        func n(_ k: String) -> Int { (obj[k] as? NSNumber)?.intValue ?? 0 }
        let input = n("input_tokens")
        let output = n("output_tokens")
        let read = n("cache_read_tokens")
        let write = n("cache_write_tokens")
        guard input + output + read + write > 0 else { return }
        let step = (obj["step_index"] as? NSNumber)?.intValue ?? -1
        let key = "\(convId):\(step):\(ts)"
        records[key] = UsageRecord(
            date: date,
            model: normalizeModel(rawModel),
            input: input,
            output: output,
            write5m: write,
            write1h: 0,
            read: read)
    }
}

final class CodexLocalStats {
    private let roots: [URL] = {
        let home = FileManager.default.homeDirectoryForCurrentUser
        return [
            home.appendingPathComponent(".codex/sessions"),
            home.appendingPathComponent(".codex/archived_sessions"),
        ]
    }()
    private var offsets: [String: UInt64] = [:]
    private var lastModelByFile: [String: String] = [:]
    private var records: [String: UsageRecord] = [:]
    private let turnMarker = Data("\"turn_context\"".utf8)
    private let usageMarker = Data("\"token_usage_record\"".utf8)

    func scan() -> LocalSummary {
        let cutoff = Date().addingTimeInterval(-7 * 86400)
        let keys: [URLResourceKey] = [.contentModificationDateKey, .fileSizeKey]
        for root in roots {
            guard let en = FileManager.default.enumerator(at: root, includingPropertiesForKeys: keys) else { continue }
            for case let url as URL in en where url.pathExtension == "jsonl" {
                let vals = try? url.resourceValues(forKeys: Set(keys))
                guard let mtime = vals?.contentModificationDate, mtime > cutoff else { continue }
                readNewLines(url, size: UInt64(vals?.fileSize ?? 0), cutoff: cutoff)
            }
        }
        records = records.filter { $0.value.date > cutoff }
        return summarizeRecords(records)
    }

    private func readNewLines(_ url: URL, size: UInt64, cutoff: Date) {
        var offset = offsets[url.path] ?? 0
        if size < offset {
            offset = 0
            lastModelByFile[url.path] = nil
        }
        guard size > offset, let fh = try? FileHandle(forReadingFrom: url) else { return }
        defer { try? fh.close() }
        guard (try? fh.seek(toOffset: offset)) != nil,
              let data = try? fh.readToEnd(),
              let lastNewline = data.lastIndex(of: 0x0A)
        else { return }
        offsets[url.path] = offset + UInt64(lastNewline - data.startIndex + 1)
        for line in data[data.startIndex...lastNewline].split(separator: 0x0A) {
            if line.range(of: turnMarker) != nil {
                parseTurnContext(line, path: url.path)
            } else if line.range(of: usageMarker) != nil {
                parseUsageRecord(line, path: url.path, cutoff: cutoff)
            }
        }
    }

    private func parseTurnContext(_ line: Data, path: String) {
        guard let obj = try? JSONSerialization.jsonObject(with: line) as? [String: Any],
              obj["type"] as? String == "turn_context",
              let payload = obj["payload"] as? [String: Any],
              let model = payload["model"] as? String, !model.isEmpty
        else { return }
        lastModelByFile[path] = model
    }

    private func parseUsageRecord(_ line: Data, path: String, cutoff: Date) {
        guard let obj = try? JSONSerialization.jsonObject(with: line) as? [String: Any],
              obj["type"] as? String == "token_usage_record",
              let payload = obj["payload"] as? [String: Any],
              let u = payload["usage"] as? [String: Any],
              let ts = obj["timestamp"] as? String,
              let date = parseDate(ts), date > cutoff
        else { return }
        func n(_ k: String) -> Int { (u[k] as? NSNumber)?.intValue ?? 0 }
        let rawInput = n("input_tokens")
        let cachedRead = n("cached_input_tokens")
        let cacheWrite = n("cache_write_input_tokens")
        let uncachedInput = max(0, rawInput - cachedRead - cacheWrite)
        let output = n("output_tokens")
        guard uncachedInput + cachedRead + cacheWrite + output > 0 else { return }
        let id = (payload["response_id"] as? String)
            ?? "\(payload["turn_id"] as? String ?? path):\(obj["ordinal"] as? Int ?? 0)"
        let model = (payload["model"] as? String) ?? lastModelByFile[path] ?? "codex"
        records[id] = UsageRecord(
            date: date,
            model: model,
            input: uncachedInput,
            output: output,
            write5m: cacheWrite,
            write1h: 0,
            read: cachedRead)
    }
}

// MARK: - Gemini Web Local Stats & Local Sync Server (127.0.0.1:47321)

struct GeminiWebEvent: Codable {
    let id: String
    let timestamp: String
    let model: String?
    let inputTokens: Int?
    let outputTokens: Int?
    let rateLimited: Bool?
    let source: String?

    enum CodingKeys: String, CodingKey {
        case id, timestamp, model, source
        case inputTokens = "input_tokens"
        case outputTokens = "output_tokens"
        case rateLimited = "rate_limited"
    }
}

final class GeminiWebLocalStats {
    private let fileURL: URL = FileManager.default.homeDirectoryForCurrentUser
        .appendingPathComponent(".gauge/gemini-web.jsonl")
    private let lock = NSLock()
    private var records: [String: UsageRecord] = [:]
    private var rateLimited: [String: Date] = [:]
    private var loaded = false

    private func loadIfNeededLocked() {
        guard !loaded else { return }
        loaded = true
        guard let data = try? Data(contentsOf: fileURL) else { return }
        let dec = JSONDecoder()
        for line in data.split(separator: 0x0A) where !line.isEmpty {
            if let ev = try? dec.decode(GeminiWebEvent.self, from: Data(line)) {
                _ = applyLocked(ev)
            }
        }
    }

    private func applyLocked(_ ev: GeminiWebEvent) -> Bool {
        guard !ev.id.isEmpty, records[ev.id] == nil else { return false }
        let date = parseDate(ev.timestamp) ?? Date()
        let model = (ev.model?.trimmingCharacters(in: .whitespacesAndNewlines)).flatMap { $0.isEmpty ? nil : $0 } ?? "gemini-web"
        records[ev.id] = UsageRecord(
            date: date,
            model: model,
            input: max(0, ev.inputTokens ?? 0),
            output: max(0, ev.outputTokens ?? 0),
            write5m: 0,
            write1h: 0,
            read: 0
        )
        if ev.rateLimited == true {
            rateLimited[ev.id] = date
        }
        return true
    }

    func ingest(_ events: [GeminiWebEvent]) -> Int {
        lock.lock()
        defer { lock.unlock() }
        loadIfNeededLocked()
        var newlyAdded: [GeminiWebEvent] = []
        for ev in events {
            if applyLocked(ev) {
                newlyAdded.append(ev)
            }
        }
        guard !newlyAdded.isEmpty else { return 0 }
        let dir = fileURL.deletingLastPathComponent()
        try? FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
        let enc = JSONEncoder()
        var out = Data()
        for ev in newlyAdded {
            if let b = try? enc.encode(ev) {
                out.append(b)
                out.append(0x0A)
            }
        }
        if FileManager.default.fileExists(atPath: fileURL.path),
           let fh = try? FileHandle(forWritingTo: fileURL) {
            defer { try? fh.close() }
            _ = try? fh.seekToEnd()
            try? fh.write(contentsOf: out)
        } else {
            try? out.write(to: fileURL)
            try? FileManager.default.setAttributes([.posixPermissions: 0o600], ofItemAtPath: fileURL.path)
        }
        return newlyAdded.count
    }

    func summary() -> LocalSummary {
        lock.lock()
        defer { lock.unlock() }
        loadIfNeededLocked()
        let cutoff = Date().addingTimeInterval(-7 * 86400)
        records = records.filter { $0.value.date > cutoff }
        rateLimited = rateLimited.filter { $0.value > cutoff }
        var sum = summarizeRecords(records)
        let startOfToday = Calendar.current.startOfDay(for: Date())
        sum.rateLimitedToday = rateLimited.values.filter { $0 >= startOfToday }.count
        return sum
    }
}

final class GeminiWebSyncServer {
    private var listener: NWListener?
    private let queue = DispatchQueue(label: "gemini-web-sync-server")
    private let stats: GeminiWebLocalStats
    var onEventsIngested: ((LocalSummary) -> Void)?

    init(stats: GeminiWebLocalStats) {
        self.stats = stats
    }

    func start(port: UInt16 = 47321) {
        guard listener == nil else { return }
        let params = NWParameters.tcp
        params.allowLocalEndpointReuse = true
        params.requiredLocalEndpoint = NWEndpoint.hostPort(host: "127.0.0.1", port: NWEndpoint.Port(rawValue: port)!)
        guard let ln = try? NWListener(using: params) else { return }
        ln.newConnectionHandler = { [weak self] conn in
            self?.handle(conn)
        }
        ln.start(queue: queue)
        listener = ln
    }

    func stop() {
        listener?.cancel()
        listener = nil
    }

    private func handle(_ conn: NWConnection) {
        conn.start(queue: queue)
        var buffer = Data()
        func receiveNext() {
            conn.receive(minimumIncompleteLength: 1, maximumLength: 65536) { [weak self] data, _, isComplete, error in
                guard let self = self else { conn.cancel(); return }
                if let d = data, !d.isEmpty { buffer.append(d) }
                if let (status, body, allowedOrigin) = self.tryProcessHTTP(buffer) {
                    self.sendResponse(conn, status: status, body: body, allowedOrigin: allowedOrigin)
                    return
                }
                if isComplete || error != nil || buffer.count > 4 * 1024 * 1024 {
                    conn.cancel()
                    return
                }
                receiveNext()
            }
        }
        receiveNext()
    }

    private func isAllowedHost(_ host: String?) -> Bool {
        guard let host = host, !host.isEmpty else { return true }
        let h = host.lowercased().split(separator: ":").first.map(String.init) ?? ""
        return h == "127.0.0.1" || h == "localhost"
    }

    private func isAllowedOrigin(_ origin: String?) -> Bool {
        guard let origin = origin, !origin.isEmpty else { return true }
        return origin.hasPrefix("chrome-extension://")
            || origin.hasPrefix("moz-extension://")
            || origin.hasPrefix("edge-extension://")
            || origin.hasPrefix("http://127.0.0.1:")
            || origin.hasPrefix("http://localhost:")
    }

    private func tryProcessHTTP(_ data: Data) -> (String, Data, String?)? {
        let sep = Data("\r\n\r\n".utf8)
        guard let headerRange = data.range(of: sep) else { return nil }
        let headerData = data[..<headerRange.lowerBound]
        guard let headerStr = String(data: headerData, encoding: .utf8) else {
            return ("400 Bad Request", Data("{\"error\":\"bad headers\"}".utf8), nil)
        }
        let lines = headerStr.components(separatedBy: "\r\n")
        let reqParts = (lines.first ?? "").split(separator: " ")
        guard reqParts.count >= 2 else {
            return ("400 Bad Request", Data("{\"error\":\"bad request\"}".utf8), nil)
        }
        let method = String(reqParts[0])
        let path = String(reqParts[1])
        var contentLength = 0
        var origin: String?
        var host: String?
        for line in lines.dropFirst() {
            if let colon = line.firstIndex(of: ":") {
                let k = line[..<colon].trimmingCharacters(in: .whitespaces).lowercased()
                let v = line[line.index(after: colon)...].trimmingCharacters(in: .whitespaces)
                if k == "content-length" { contentLength = Int(v) ?? 0 }
                if k == "origin" { origin = v }
                if k == "host" { host = v }
            }
        }
        if !isAllowedHost(host) || !isAllowedOrigin(origin) {
            return ("403 Forbidden", Data("{\"error\":\"forbidden\"}".utf8), nil)
        }
        let bodyStart = headerRange.upperBound
        let body = data[bodyStart...]
        if body.count < contentLength { return nil }

        if method == "OPTIONS" {
            return ("204 No Content", Data(), origin)
        }
        if method == "GET" && path == "/api/health" {
            return ("200 OK", Data("{\"ok\":true,\"app\":\"Gauge\",\"platform\":\"macos\",\"version\":\"1.1.0\"}".utf8), origin)
        }
        if method == "POST" && path == "/api/gemini-web/sync" {
            struct Wrapper: Decodable { let events: [GeminiWebEvent] }
            let bodyData = Data(body.prefix(contentLength))
            let dec = JSONDecoder()
            var events: [GeminiWebEvent] = []
            if let w = try? dec.decode(Wrapper.self, from: bodyData) {
                events = w.events
            } else if let arr = try? dec.decode([GeminiWebEvent].self, from: bodyData) {
                events = arr
            }
            let added = stats.ingest(events)
            let sum = stats.summary()
            DispatchQueue.main.async { [weak self] in
                self?.onEventsIngested?(sum)
            }
            let resp = "{\"ok\":true,\"added\":\(added),\"today_count\":\(sum.today.count),\"week_count\":\(sum.week.count)}"
            return ("200 OK", Data(resp.utf8), origin)
        }
        if method == "GET" && path == "/api/gemini-web/summary" {
            let sum = stats.summary()
            let resp = "{\"today_count\":\(sum.today.count),\"today_tokens\":\(sum.today.total),\"week_count\":\(sum.week.count),\"week_tokens\":\(sum.week.total)}"
            return ("200 OK", Data(resp.utf8), origin)
        }
        return ("404 Not Found", Data("{\"error\":\"not found\"}".utf8), origin)
    }

    private func sendResponse(_ conn: NWConnection, status: String, body: Data, allowedOrigin: String?) {
        var hdr = "HTTP/1.1 \(status)\r\n"
        if let origin = allowedOrigin, !origin.isEmpty {
            hdr += "Access-Control-Allow-Origin: \(origin)\r\n"
            hdr += "Vary: Origin\r\n"
        }
        hdr += "Access-Control-Allow-Methods: GET, POST, OPTIONS\r\n"
        hdr += "Access-Control-Allow-Headers: Content-Type\r\n"
        if !body.isEmpty {
            hdr += "Content-Type: application/json; charset=utf-8\r\n"
        }
        hdr += "Content-Length: \(body.count)\r\n"
        hdr += "Connection: close\r\n\r\n"
        var payload = Data(hdr.utf8)
        payload.append(body)
        conn.send(content: payload, completion: .contentProcessed { _ in
            conn.cancel()
        })
    }
}

// MARK: - Store

enum DisplayMode: String, CaseIterable, Identifiable {
    case used, remaining, countdown, bar
    var id: String { rawValue }

    var shortTitle: String {
        switch self {
        case .used: return "已用 %"
        case .remaining: return "剩余 %"
        case .countdown: return "倒计时"
        case .bar: return "进度条"
        }
    }

    var preview: String {
        switch self {
        case .used: return "✳ 42%"
        case .remaining: return "✳ 余58%"
        case .countdown: return "✳ 42% · 2:13"
        case .bar: return "✳ ▰▰▱▱▱"
        }
    }
}

struct AlertWindow {
    let key: String
    let titlePrefix: String
    let percent: Double
    let resetDate: Date?
}

final class UsageStore: ObservableObject {
    // Claude
    @Published var claudeUsage: UsageResponse?
    @Published var claudeError: FetchError?
    @Published var claudeUpdated: Date?
    @Published var claudeFetching = false
    private var claudeBackoffUntil: Date?
    private var claudeCredential: ClaudeCredential?

    // Antigravity
    @Published var agUsage: AntigravityUsageResponse?
    @Published var agError: FetchError?
    @Published var agUpdated: Date?
    @Published var agFetching = false
    private let agQueue = DispatchQueue(label: "antigravity-fetch")

    // Codex
    @Published var codexUsage: CodexUsageResponse?
    @Published var codexError: FetchError?
    @Published var codexUpdated: Date?
    @Published var codexFetching = false
    private var codexBackoffUntil: Date?
    private var codexCredential: CodexCredential?

    // Local stats
    private let localStats = LocalStats()
    private let agLocalStats = AntigravityLocalStats()
    private let codexLocalStats = CodexLocalStats()
    private let geminiWebStats = GeminiWebLocalStats()
    private lazy var geminiWebServer: GeminiWebSyncServer = {
        let srv = GeminiWebSyncServer(stats: geminiWebStats)
        srv.onEventsIngested = { [weak self] sum in
            self?.geminiWebSummary = sum
            self?.geminiWebUpdated = Date()
            self?.onStatusChange?()
        }
        return srv
    }()
    @Published var claudeLocalSummary: LocalSummary?
    @Published var agLocalSummary: LocalSummary?
    @Published var codexLocalSummary: LocalSummary?
    @Published var geminiWebSummary: LocalSummary?
    @Published var geminiWebUpdated: Date?
    private var lastLocalScan: Date?
    private var scanning = false

    func startLocalSyncServer() {
        geminiWebServer.start(port: 47321)
    }

    // Preferences
    @Published var displayMode: DisplayMode = DisplayMode(rawValue: UserDefaults.standard.string(forKey: "displayMode") ?? "") ?? .used {
        didSet {
            UserDefaults.standard.set(displayMode.rawValue, forKey: "displayMode")
            onStatusChange?()
        }
    }

    @Published var alertsEnabled: Bool = UserDefaults.standard.object(forKey: "alertsEnabled") as? Bool ?? true {
        didSet {
            UserDefaults.standard.set(alertsEnabled, forKey: "alertsEnabled")
            if alertsEnabled {
                requestNotificationAuth()
                checkAlerts()
            }
        }
    }

    @Published var enabledSet: Set<Provider> = Set(Provider.allCases.filter {
        UserDefaults.standard.object(forKey: $0.defaultsKey) as? Bool ?? $0.defaultEnabled
    })

    @Published var loginItemEnabled: Bool = SMAppService.mainApp.status == .enabled
    @Published var tick: Date = Date()

    var onStatusChange: (() -> Void)?

    static let pollInterval: TimeInterval = 300
    static let popoverOpenInterval: TimeInterval = 120
    static let alertThresholds: [Double] = [80, 95]

    var isAnyFetching: Bool { claudeFetching || agFetching || codexFetching }

    var enabledProviders: [Provider] {
        let list = Provider.allCases.filter { enabledSet.contains($0) }
        return list.isEmpty ? [.claude] : list
    }

    var totalWeekCost: Double {
        var sum = 0.0
        if enabledSet.contains(.claude) { sum += claudeLocalSummary?.week.cost ?? 0 }
        if enabledSet.contains(.antigravity) { sum += agLocalSummary?.week.cost ?? 0 }
        if enabledSet.contains(.codex) { sum += codexLocalSummary?.week.cost ?? 0 }
        if enabledSet.contains(.geminiWeb) { sum += geminiWebSummary?.week.cost ?? 0 }
        return sum
    }

    var weekHasUnpriced: Bool {
        (enabledSet.contains(.claude) && claudeLocalSummary?.week.hasUnpriced == true)
        || (enabledSet.contains(.antigravity) && agLocalSummary?.week.hasUnpriced == true)
        || (enabledSet.contains(.codex) && codexLocalSummary?.week.hasUnpriced == true)
        || (enabledSet.contains(.geminiWeb) && geminiWebSummary?.week.hasUnpriced == true)
    }

    var totalTodayCost: Double {
        var sum = 0.0
        if enabledSet.contains(.claude) { sum += claudeLocalSummary?.today.cost ?? 0 }
        if enabledSet.contains(.antigravity) { sum += agLocalSummary?.today.cost ?? 0 }
        if enabledSet.contains(.codex) { sum += codexLocalSummary?.today.cost ?? 0 }
        if enabledSet.contains(.geminiWeb) { sum += geminiWebSummary?.today.cost ?? 0 }
        return sum
    }

    func isEnabled(_ provider: Provider) -> Bool {
        enabledSet.contains(provider)
    }

    func setEnabled(_ provider: Provider, _ enabled: Bool) {
        if !enabled, enabledSet.count <= 1 { return }
        if enabled {
            enabledSet.insert(provider)
        } else {
            enabledSet.remove(provider)
        }
        UserDefaults.standard.set(enabled, forKey: provider.defaultsKey)
        if enabled {
            switch provider {
            case .claude: refreshClaude(minInterval: 0)
            case .antigravity: refreshAntigravity(minInterval: 0)
            case .codex: refreshCodex(minInterval: 0)
            case .geminiWeb: break
            }
            scanLocal(minInterval: 0)
        }
        onStatusChange?()
    }

    func toggleLoginItem(_ enabled: Bool) {
        let svc = SMAppService.mainApp
        do {
            if enabled {
                try svc.register()
            } else {
                try svc.unregister()
            }
        } catch {
            NSLog("登录项切换失败: \(error)")
        }
        loginItemEnabled = svc.status == .enabled
    }

    func refreshAll(minInterval: TimeInterval) {
        if isEnabled(.claude) { refreshClaude(minInterval: minInterval) }
        if isEnabled(.antigravity) { refreshAntigravity(minInterval: minInterval) }
        if isEnabled(.codex) { refreshCodex(minInterval: minInterval) }
    }

    func manualRefresh() {
        refreshAll(minInterval: 0)
        scanLocal(minInterval: 0)
    }

    func scanLocal(minInterval: TimeInterval) {
        if scanning { return }
        if let last = lastLocalScan, Date().timeIntervalSince(last) < minInterval { return }
        scanning = true
        let scanClaude = isEnabled(.claude)
        let scanAg = isEnabled(.antigravity)
        let scanCodex = isEnabled(.codex)
        let scanGemini = isEnabled(.geminiWeb)
        localStats.queue.async {
            let cs = scanClaude ? self.localStats.scan() : nil
            let ags = scanAg ? self.agLocalStats.scan() : nil
            let cxs = scanCodex ? self.codexLocalStats.scan() : nil
            let gms = scanGemini ? self.geminiWebStats.summary() : nil
            DispatchQueue.main.async {
                self.scanning = false
                self.lastLocalScan = Date()
                if let cs = cs { self.claudeLocalSummary = cs }
                if let ags = ags { self.agLocalSummary = ags }
                if let cxs = cxs { self.codexLocalSummary = cxs }
                if let gms = gms { self.geminiWebSummary = gms }
                self.onStatusChange?()
            }
        }
    }

    // MARK: Notifications

    func requestNotificationAuth() {
        UNUserNotificationCenter.current().requestAuthorization(options: [.alert, .sound]) { ok, err in
            if !ok { NSLog("通知授权失败: \(String(describing: err))") }
        }
    }

    private func notify(_ title: String, _ body: String) {
        let content = UNMutableNotificationContent()
        content.title = title
        content.body = body
        content.sound = .default
        let req = UNNotificationRequest(identifier: UUID().uuidString, content: content, trigger: nil)
        UNUserNotificationCenter.current().add(req)
    }

    private func collectAlertWindows() -> [AlertWindow] {
        var out: [AlertWindow] = []
        if isEnabled(.claude), let u = claudeUsage {
            if let s = u.fiveHour {
                out.append(AlertWindow(key: "5h", titlePrefix: "Claude 5 小时窗口",
                                       percent: s.utilization ?? 0, resetDate: parseDate(s.resetsAt)))
            }
            let weeklyLimits = (u.limits ?? []).filter { $0.group == "weekly" }
            if weeklyLimits.isEmpty, let w = u.sevenDay {
                out.append(AlertWindow(key: "weekly", titlePrefix: "Claude 每周额度",
                                       percent: w.utilization ?? 0, resetDate: parseDate(w.resetsAt)))
            }
            for l in weeklyLimits {
                let model = l.scope?.model?.displayName
                out.append(AlertWindow(key: "weekly-\(model ?? "all")",
                                       titlePrefix: "Claude 每周额度(\(model ?? "全部模型"))",
                                       percent: l.percent ?? 0, resetDate: parseDate(l.resetsAt)))
            }
        }
        if isEnabled(.antigravity), let ag = agUsage {
            for g in ag.groups {
                for b in g.buckets {
                    let key = "ag-\(b.id ?? "\(g.name)-\(b.window ?? "w")")"
                    out.append(AlertWindow(key: key,
                                           titlePrefix: "Antigravity \(g.name) \(b.windowLabel)",
                                           percent: b.usedPercent,
                                           resetDate: parseDate(b.resetTime)))
                }
            }
        }
        if isEnabled(.codex), let cx = codexUsage {
            if let w = cx.rateLimit?.primaryWindow {
                out.append(AlertWindow(key: "codex-primary",
                                       titlePrefix: "Codex \(w.windowLabel)",
                                       percent: w.usedPercent ?? 0,
                                       resetDate: w.resetDate))
            }
            if let w = cx.rateLimit?.secondaryWindow {
                out.append(AlertWindow(key: "codex-secondary",
                                       titlePrefix: "Codex \(w.windowLabel)",
                                       percent: w.usedPercent ?? 0,
                                       resetDate: w.resetDate))
            }
        }
        return out
    }

    func checkAlerts() {
        guard alertsEnabled else { return }
        let windows = collectAlertWindows()
        guard !windows.isEmpty else { return }
        var state = UserDefaults.standard.dictionary(forKey: "alertState") as? [String: [String: Double]] ?? [:]
        for w in windows {
            let reset = w.resetDate?.timeIntervalSince1970 ?? 0
            var s = state[w.key] ?? ["reset": reset, "level": 0]
            if reset > 0, abs((s["reset"] ?? 0) - reset) > 600 {
                if (s["level"] ?? 0) > 0 {
                    notify("\(w.titlePrefix)已重置", "当前已用 \(Int(w.percent.rounded()))%")
                }
                s = ["reset": reset, "level": 0]
            }
            if let t = Self.alertThresholds.last(where: { w.percent >= $0 }), t > (s["level"] ?? 0) {
                notify("\(w.titlePrefix)已用 \(Int(w.percent.rounded()))%", resetDescription(date: w.resetDate))
                s["level"] = t
            }
            state[w.key] = s
        }
        UserDefaults.standard.set(state, forKey: "alertState")
    }

    // MARK: Network Fetchers

    func refreshClaude(minInterval: TimeInterval) {
        if claudeFetching { return }
        if let until = claudeBackoffUntil, until > Date() { return }
        if let last = claudeUpdated, Date().timeIntervalSince(last) < minInterval { return }
        claudeFetching = true
        var fromCache = true
        if let c = claudeCredential, let exp = c.expiresAt, exp < Date() { claudeCredential = nil }
        if claudeCredential == nil {
            claudeCredential = readClaudeCredential()
            fromCache = false
        }
        guard let token = claudeCredential?.token else {
            claudeFetching = false
            claudeError = .noCredentials("Claude Code")
            onStatusChange?()
            return
        }
        var req = URLRequest(url: URL(string: "https://api.anthropic.com/api/oauth/usage")!)
        req.setValue("Bearer \(token)", forHTTPHeaderField: "Authorization")
        req.setValue("oauth-2025-04-20", forHTTPHeaderField: "anthropic-beta")
        req.timeoutInterval = 15
        URLSession.shared.dataTask(with: req) { data, resp, err in
            DispatchQueue.main.async {
                self.claudeFetching = false
                if let err = err {
                    self.claudeError = .network(err.localizedDescription)
                } else if let http = resp as? HTTPURLResponse, http.statusCode == 429 {
                    let retryAfter = Double(http.value(forHTTPHeaderField: "retry-after") ?? "") ?? 300
                    let until = Date().addingTimeInterval(retryAfter + 5)
                    self.claudeBackoffUntil = until
                    self.claudeError = .rateLimited(until: until)
                } else if let http = resp as? HTTPURLResponse, http.statusCode == 401, fromCache {
                    self.claudeCredential = nil
                    self.refreshClaude(minInterval: 0)
                    return
                } else if let http = resp as? HTTPURLResponse, http.statusCode == 401 {
                    self.claudeError = .unauthorized("Claude Code")
                } else if let http = resp as? HTTPURLResponse, http.statusCode != 200 {
                    self.claudeError = .http(http.statusCode)
                } else {
                    let dec = JSONDecoder()
                    dec.keyDecodingStrategy = .convertFromSnakeCase
                    if let data = data, let u = try? dec.decode(UsageResponse.self, from: data) {
                        self.claudeUsage = u
                        self.claudeError = nil
                        self.claudeUpdated = Date()
                        self.claudeBackoffUntil = nil
                        self.checkAlerts()
                    } else {
                        self.claudeError = .parse
                    }
                }
                self.onStatusChange?()
            }
        }.resume()
    }

    func refreshAntigravity(minInterval: TimeInterval) {
        if agFetching { return }
        if let last = agUpdated, Date().timeIntervalSince(last) < minInterval { return }
        agFetching = true
        agQueue.async {
            let result = runAgyUsage()
            DispatchQueue.main.async {
                self.agFetching = false
                switch result {
                case .success(let u):
                    self.agUsage = u
                    self.agError = nil
                    self.agUpdated = Date()
                    self.checkAlerts()
                case .failure(let err):
                    self.agError = err
                }
                self.onStatusChange?()
            }
        }
    }

    func refreshCodex(minInterval: TimeInterval) {
        if codexFetching { return }
        if let until = codexBackoffUntil, until > Date() { return }
        if let last = codexUpdated, Date().timeIntervalSince(last) < minInterval { return }
        codexFetching = true
        var fromCache = true
        if codexCredential == nil {
            codexCredential = readCodexCredential()
            fromCache = false
        }
        guard let cred = codexCredential else {
            codexFetching = false
            codexError = .noCredentials("Codex")
            onStatusChange?()
            return
        }
        var req = URLRequest(url: URL(string: "https://chatgpt.com/backend-api/wham/usage")!)
        req.setValue("Bearer \(cred.accessToken)", forHTTPHeaderField: "Authorization")
        if let acc = cred.accountId, !acc.isEmpty {
            req.setValue(acc, forHTTPHeaderField: "ChatGPT-Account-Id")
        }
        req.setValue("codex-cli", forHTTPHeaderField: "User-Agent")
        req.timeoutInterval = 15
        URLSession.shared.dataTask(with: req) { data, resp, err in
            DispatchQueue.main.async {
                self.codexFetching = false
                if let err = err {
                    self.codexError = .network(err.localizedDescription)
                } else if let http = resp as? HTTPURLResponse, http.statusCode == 429 {
                    let retryAfter = Double(http.value(forHTTPHeaderField: "retry-after") ?? "") ?? 300
                    let until = Date().addingTimeInterval(retryAfter + 5)
                    self.codexBackoffUntil = until
                    self.codexError = .rateLimited(until: until)
                } else if let http = resp as? HTTPURLResponse, http.statusCode == 401, fromCache {
                    self.codexCredential = nil
                    self.refreshCodex(minInterval: 0)
                    return
                } else if let http = resp as? HTTPURLResponse, http.statusCode == 401 {
                    self.codexError = .unauthorized("Codex")
                } else if let http = resp as? HTTPURLResponse, http.statusCode != 200 {
                    self.codexError = .http(http.statusCode)
                } else {
                    let dec = JSONDecoder()
                    dec.keyDecodingStrategy = .convertFromSnakeCase
                    if let data = data, let u = try? dec.decode(CodexUsageResponse.self, from: data) {
                        self.codexUsage = u
                        self.codexError = nil
                        self.codexUpdated = Date()
                        self.codexBackoffUntil = nil
                        self.checkAlerts()
                    } else {
                        self.codexError = .parse
                    }
                }
                self.onStatusChange?()
            }
        }.resume()
    }

    func maxClaudeWeeklyPercent() -> Double? {
        let weekly = (claudeUsage?.limits ?? [])
            .filter { $0.group == "weekly" }
            .compactMap { $0.percent }
        return weekly.max() ?? claudeUsage?.sevenDay?.utilization
    }
}

// MARK: - SwiftUI Popover UI

enum PopoverTab: Hashable {
    case all
    case provider(Provider)
}

struct CardsHeightKey: PreferenceKey {
    static var defaultValue: CGFloat = 0
    static func reduce(value: inout CGFloat, nextValue: () -> CGFloat) {
        value = nextValue()
    }
}

struct TotalHeightKey: PreferenceKey {
    static var defaultValue: CGFloat = 0
    static func reduce(value: inout CGFloat, nextValue: () -> CGFloat) {
        value = nextValue()
    }
}

struct UsagePopoverView: View {
    @ObservedObject var store: UsageStore
    var maxScrollHeight: CGFloat
    var onTotalHeightChange: ((CGFloat) -> Void)?
    @State private var selectedTab: PopoverTab = .all
    @State private var showSettings = false
    @State private var expandedModels: Set<Provider> = Set(Provider.allCases)
    @State private var cardsHeight: CGFloat = 0

    private var cardsStack: some View {
        VStack(spacing: 8) {
            switch selectedTab {
            case .all:
                ForEach(store.enabledProviders) { provider in
                    providerCard(for: provider, compact: true)
                }
            case .provider(let provider):
                providerCard(for: provider, compact: false)
            }
        }
        .padding(10)
        .fixedSize(horizontal: false, vertical: true)
        .background(
            GeometryReader { geo in
                Color.clear.preference(key: CardsHeightKey.self, value: geo.size.height)
            }
        )
    }

    var body: some View {
        VStack(spacing: 0) {
            headerBar
            Divider().opacity(0.45)

            if showSettings {
                settingsView
                    .fixedSize(horizontal: false, vertical: true)
            } else if cardsHeight > maxScrollHeight {
                ScrollView(.vertical, showsIndicators: true) {
                    cardsStack
                }
                .frame(height: maxScrollHeight)
            } else {
                cardsStack
            }

            Divider().opacity(0.45)
            footerBar
        }
        .frame(width: 356)
        .fixedSize(horizontal: false, vertical: true)
        .background(
            VisualEffectBackground()
        )
        .clipShape(RoundedRectangle(cornerRadius: 14, style: .continuous))
        .overlay(
            RoundedRectangle(cornerRadius: 14, style: .continuous)
                .strokeBorder(Color.primary.opacity(0.12), lineWidth: 0.75)
        )
        .background(
            GeometryReader { geo in
                Color.clear.preference(key: TotalHeightKey.self, value: geo.size.height)
            }
        )
        .onPreferenceChange(CardsHeightKey.self) { h in
            if h > 0, abs(h - cardsHeight) > 0.5 {
                cardsHeight = h
            }
        }
        .onPreferenceChange(TotalHeightKey.self) { h in
            if h > 0 {
                onTotalHeightChange?(h)
            }
        }
    }

    // MARK: Header

    private var headerBar: some View {
        HStack(spacing: 6) {
            if showSettings {
                Button {
                    withAnimation(.easeInOut(duration: 0.16)) { showSettings = false }
                } label: {
                    HStack(spacing: 4) {
                        Image(systemName: "chevron.left")
                            .font(.system(size: 11, weight: .semibold))
                        Text("设置")
                            .font(.system(size: 13, weight: .semibold))
                    }
                    .foregroundColor(.primary)
                }
                .buttonStyle(.plain)
                Spacer()
            } else {
                HStack(spacing: 3) {
                    tabPill(title: "全部", isSelected: selectedTab == .all) {
                        withAnimation(.easeInOut(duration: 0.14)) { selectedTab = .all }
                    }
                    ForEach(store.enabledProviders) { p in
                        tabPill(title: p.shortName, symbol: p.symbol, accent: p.accentColor,
                                isSelected: selectedTab == .provider(p)) {
                            withAnimation(.easeInOut(duration: 0.14)) { selectedTab = .provider(p) }
                        }
                    }
                }
                Spacer(minLength: 4)
                IconButton(systemName: "arrow.clockwise", spinning: store.isAnyFetching, help: "立即刷新 (⌘R)") {
                    store.manualRefresh()
                }
            }

            IconButton(systemName: showSettings ? "xmark" : "gearshape", help: showSettings ? "返回" : "设置") {
                withAnimation(.easeInOut(duration: 0.16)) { showSettings.toggle() }
            }
        }
        .padding(.horizontal, 12)
        .padding(.vertical, 9)
    }

    private func tabPill(title: String, symbol: String? = nil, accent: Color = .primary,
                         isSelected: Bool, action: @escaping () -> Void) -> some View {
        Button(action: action) {
            HStack(spacing: 3) {
                if let sym = symbol {
                    Text(sym)
                        .font(.system(size: 10))
                        .foregroundColor(isSelected ? accent : .secondary)
                }
                Text(title)
                    .font(.system(size: 11.5, weight: isSelected ? .semibold : .medium))
                    .foregroundColor(isSelected ? .primary : .secondary)
                    .lineLimit(1)
            }
            .padding(.horizontal, 7)
            .padding(.vertical, 4)
            .background(
                RoundedRectangle(cornerRadius: 6, style: .continuous)
                    .fill(isSelected ? Color.primary.opacity(0.10) : Color.clear)
            )
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
    }

    // MARK: Provider Cards

    @ViewBuilder
    private func providerCard(for provider: Provider, compact: Bool) -> some View {
        switch provider {
        case .claude:
            CardContainer {
                cardHeader(provider: .claude, badge: nil, updated: store.claudeUpdated, fetching: store.claudeFetching)
                if let err = store.claudeError, store.claudeUsage == nil {
                    errorBanner(err.message)
                } else if let u = store.claudeUsage {
                    VStack(spacing: 8) {
                        if let s = u.fiveHour {
                            QuotaBarRow(label: "5 小时窗口",
                                        percent: s.utilization ?? 0,
                                        resetDate: parseDate(s.resetsAt),
                                        accent: Provider.claude.accentColor)
                        }
                        let weeklyLimits = (u.limits ?? []).filter { $0.group == "weekly" }
                        if weeklyLimits.isEmpty, let w = u.sevenDay {
                            QuotaBarRow(label: "每周额度",
                                        percent: w.utilization ?? 0,
                                        resetDate: parseDate(w.resetsAt),
                                        accent: Provider.claude.accentColor)
                        }
                        ForEach(Array(weeklyLimits.enumerated()), id: \.offset) { _, limit in
                            let label = limit.scope?.model?.displayName.map { "每周 · \($0)" } ?? "每周 · 全部模型"
                            QuotaBarRow(label: label,
                                        percent: limit.percent ?? 0,
                                        resetDate: parseDate(limit.resetsAt),
                                        accent: Provider.claude.accentColor)
                        }
                        if let spend = u.spend, spend.enabled == true,
                           let used = spend.used?.amountMinor, let limit = spend.limit?.amountMinor, limit > 0 {
                            let exp = Double(truncating: pow(10, spend.used?.exponent ?? 2) as NSNumber)
                            let uVal = Double(used) / exp
                            let lVal = Double(limit) / exp
                            QuotaBarRow(label: String(format: "额外用量 ($%.2f / $%.2f)", uVal, lVal),
                                        percent: min(100, uVal / lVal * 100),
                                        resetDate: nil,
                                        accent: Provider.claude.accentColor)
                        }
                        if let err = store.claudeError {
                            errorBanner(err.message)
                        }
                    }
                } else {
                    loadingRow
                }
                if let summary = store.claudeLocalSummary {
                    localStatsFooter(provider: .claude, summary: summary, stripPrefix: "claude-", alwaysExpand: !compact)
                }
            }

        case .antigravity:
            CardContainer {
                cardHeader(provider: .antigravity, badge: nil, updated: store.agUpdated, fetching: store.agFetching)
                if let err = store.agError, store.agUsage == nil {
                    errorBanner(err.message)
                } else if let u = store.agUsage {
                    VStack(spacing: 9) {
                        ForEach(Array(u.groups.enumerated()), id: \.offset) { gIdx, group in
                            VStack(alignment: .leading, spacing: 6) {
                                Text(group.name)
                                    .font(.system(size: 11, weight: .medium))
                                    .foregroundColor(.secondary)
                                let sortedBuckets = group.buckets.sorted {
                                    ($0.window == "5h" ? 0 : 1) < ($1.window == "5h" ? 0 : 1)
                                }
                                ForEach(Array(sortedBuckets.enumerated()), id: \.offset) { _, b in
                                    QuotaBarRow(label: b.windowLabel,
                                                percent: b.usedPercent,
                                                resetDate: parseDate(b.resetTime),
                                                accent: Provider.antigravity.accentColor)
                                }
                            }
                            if gIdx < u.groups.count - 1 {
                                Divider().opacity(0.35)
                            }
                        }
                        if let err = store.agError {
                            errorBanner(err.message)
                        }
                    }
                } else {
                    loadingRow
                }
                if let summary = store.agLocalSummary {
                    localStatsFooter(provider: .antigravity, summary: summary, stripPrefix: nil, alwaysExpand: !compact)
                }
            }

        case .codex:
            CardContainer {
                cardHeader(provider: .codex, badge: store.codexUsage?.formattedPlan,
                           updated: store.codexUpdated, fetching: store.codexFetching)
                if let err = store.codexError, store.codexUsage == nil {
                    errorBanner(err.message)
                } else if let u = store.codexUsage {
                    VStack(spacing: 8) {
                        if let w = u.rateLimit?.primaryWindow {
                            QuotaBarRow(label: w.windowLabel,
                                        percent: w.usedPercent ?? 0,
                                        resetDate: w.resetDate,
                                        accent: Provider.codex.accentColor)
                        }
                        if let w = u.rateLimit?.secondaryWindow {
                            QuotaBarRow(label: w.windowLabel,
                                        percent: w.usedPercent ?? 0,
                                        resetDate: w.resetDate,
                                        accent: Provider.codex.accentColor)
                        }
                        if let extras = u.additionalRateLimits {
                            ForEach(Array(extras.enumerated()), id: \.offset) { _, extra in
                                if let name = extra.limitName,
                                   let w = extra.rateLimit?.primaryWindow ?? extra.rateLimit?.secondaryWindow {
                                    QuotaBarRow(label: "\(name) · \(w.windowLabel)",
                                                percent: w.usedPercent ?? 0,
                                                resetDate: w.resetDate,
                                                accent: Provider.codex.accentColor)
                                }
                            }
                        }
                        if let cr = u.codeReviewRateLimit?.primaryWindow {
                            QuotaBarRow(label: "Code Review · \(cr.windowLabel)",
                                        percent: cr.usedPercent ?? 0,
                                        resetDate: cr.resetDate,
                                        accent: Provider.codex.accentColor)
                        }
                        if let credits = u.credits, (credits.unlimited == true || (credits.hasCredits == true && credits.balance != nil)) {
                            HStack {
                                Text("Credits")
                                    .font(.system(size: 11.5))
                                    .foregroundColor(.secondary)
                                Spacer()
                                Text(credits.unlimited == true ? "无限" : (credits.balance ?? ""))
                                    .font(.system(size: 11.5, weight: .medium).monospacedDigit())
                            }
                        }
                        if let err = store.codexError {
                            errorBanner(err.message)
                        }
                    }
                } else {
                    loadingRow
                }
                if let summary = store.codexLocalSummary {
                    localStatsFooter(provider: .codex, summary: summary, stripPrefix: nil, alwaysExpand: !compact)
                }
            }

        case .geminiWeb:
            CardContainer {
                cardHeader(provider: .geminiWeb, badge: "插件估算",
                           updated: store.geminiWebUpdated, fetching: false)
                if let summary = store.geminiWebSummary, summary.today.count > 0 || summary.week.count > 0 {
                    VStack(alignment: .leading, spacing: 6) {
                        HStack {
                            Text("今日对话")
                                .font(.system(size: 11.5))
                                .foregroundColor(.secondary)
                            Spacer()
                            Text("\(summary.today.count) 次 · \(formatTokens(summary.today.total))")
                                .font(.system(size: 12, weight: .semibold).monospacedDigit())
                        }
                        HStack {
                            Text("近 7 天对话")
                                .font(.system(size: 11.5))
                                .foregroundColor(.secondary)
                            Spacer()
                            Text("\(summary.week.count) 次 · \(formatTokens(summary.week.total))")
                                .font(.system(size: 11.5, weight: .medium).monospacedDigit())
                                .foregroundColor(.secondary)
                        }
                        if summary.rateLimitedToday > 0 {
                            errorBanner("今日检测到 \(summary.rateLimitedToday) 次 Gemini 网页版限流提示")
                        }
                    }
                    localStatsFooter(provider: .geminiWeb, summary: summary, stripPrefix: nil, alwaysExpand: !compact)
                } else {
                    Text("等待浏览器插件同步 (127.0.0.1:47321)。加载 gemini-web-extension 并在 gemini.google.com 对话后自动统计。")
                        .font(.system(size: 11))
                        .foregroundColor(.secondary)
                        .fixedSize(horizontal: false, vertical: true)
                }
            }
        }
    }

    private func cardHeader(provider: Provider, badge: String?, updated: Date?, fetching: Bool) -> some View {
        HStack(spacing: 6) {
            ZStack {
                Circle()
                    .fill(provider.accentColor.opacity(0.16))
                    .frame(width: 20, height: 20)
                Text(provider.symbol)
                    .font(.system(size: 11, weight: .semibold))
                    .foregroundColor(provider.accentColor)
            }
            Text(provider.name)
                .font(.system(size: 13, weight: .semibold))
                .foregroundColor(.primary)
            if let badge = badge {
                Text(badge)
                    .font(.system(size: 10, weight: .medium))
                    .foregroundColor(.secondary)
                    .padding(.horizontal, 6)
                    .padding(.vertical, 2)
                    .background(Capsule().fill(Color.primary.opacity(0.06)))
            }
            Spacer()
            if fetching {
                ProgressView()
                    .controlSize(.mini)
                    .scaleEffect(0.75)
            } else if let updated = updated {
                Text(formatTime(updated))
                    .font(.system(size: 10.5).monospacedDigit())
                    .foregroundColor(.secondary.opacity(0.75))
            }
        }
    }

    private func localStatsFooter(provider: Provider, summary: LocalSummary, stripPrefix: String?, alwaysExpand: Bool) -> some View {
        let isExpanded = alwaysExpand || expandedModels.contains(provider)
        let hasModels = !summary.weekByModel.isEmpty

        return VStack(spacing: 7) {
            Divider().opacity(0.35)
                .padding(.top, 2)

            Button {
                guard !alwaysExpand, hasModels else { return }
                withAnimation(.easeInOut(duration: 0.16)) {
                    if expandedModels.contains(provider) {
                        expandedModels.remove(provider)
                    } else {
                        expandedModels.insert(provider)
                    }
                }
            } label: {
                HStack(spacing: 0) {
                    VStack(alignment: .leading, spacing: 2) {
                        Text("今日 API 折算")
                            .font(.system(size: 10))
                            .foregroundColor(.secondary)
                        HStack(alignment: .firstTextBaseline, spacing: 4) {
                            Text(formatCost(summary.today.cost, hasUnpriced: summary.today.hasUnpriced))
                                .font(.system(size: 12.5, weight: .semibold).monospacedDigit())
                                .foregroundColor(.primary)
                            Text(formatTokens(summary.today.total))
                                .font(.system(size: 10.5).monospacedDigit())
                                .foregroundColor(.secondary)
                        }
                    }
                    .frame(maxWidth: .infinity, alignment: .leading)

                    VStack(alignment: .leading, spacing: 2) {
                        Text("近 7 天")
                            .font(.system(size: 10))
                            .foregroundColor(.secondary)
                        HStack(alignment: .firstTextBaseline, spacing: 4) {
                            Text(formatCost(summary.week.cost, hasUnpriced: summary.week.hasUnpriced))
                                .font(.system(size: 12.5, weight: .semibold).monospacedDigit())
                                .foregroundColor(.primary)
                            Text(formatTokens(summary.week.total))
                                .font(.system(size: 10.5).monospacedDigit())
                                .foregroundColor(.secondary)
                        }
                    }
                    .frame(maxWidth: .infinity, alignment: .leading)

                    if !alwaysExpand && hasModels {
                        Image(systemName: isExpanded ? "chevron.up" : "chevron.down")
                            .font(.system(size: 10, weight: .medium))
                            .foregroundColor(.secondary.opacity(0.75))
                            .frame(width: 18, height: 18)
                    }
                }
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)

            if isExpanded && hasModels {
                let maxVal = max(summary.weekByModel.map(\.totals.cost).max() ?? 0, 0.0001)
                VStack(spacing: 5) {
                    ForEach(summary.weekByModel.prefix(5)) { item in
                        let name = stripPrefix.map { item.model.replacingOccurrences(of: $0, with: "") } ?? item.model
                        let ratio = item.totals.cost > 0
                            ? min(1, item.totals.cost / maxVal)
                            : min(1, Double(item.totals.total) / Double(max(summary.week.total, 1)))
                        HStack(spacing: 6) {
                            Text(name)
                                .font(.system(size: 11))
                                .foregroundColor(.secondary)
                                .lineLimit(1)
                                .truncationMode(.tail)
                            Spacer(minLength: 4)
                            Text(formatTokens(item.totals.total))
                                .font(.system(size: 10.5).monospacedDigit())
                                .foregroundColor(.secondary.opacity(0.8))
                            Text(formatCost(item.totals.cost, hasUnpriced: item.totals.hasUnpriced))
                                .font(.system(size: 11, weight: .medium).monospacedDigit())
                                .foregroundColor(.primary)
                                .frame(minWidth: 48, alignment: .trailing)
                        }
                        GeometryReader { geo in
                            ZStack(alignment: .leading) {
                                Capsule().fill(Color.primary.opacity(0.06))
                                Capsule()
                                    .fill(provider.accentColor.opacity(0.55))
                                    .frame(width: max(3, geo.size.width * ratio))
                            }
                        }
                        .frame(height: 2.5)
                    }
                }
                .padding(.top, 2)
            }
        }
    }

    private var loadingRow: some View {
        HStack(spacing: 6) {
            ProgressView().controlSize(.mini)
            Text("正在获取用量…")
                .font(.system(size: 11.5))
                .foregroundColor(.secondary)
        }
        .padding(.vertical, 4)
    }

    private func errorBanner(_ message: String) -> some View {
        HStack(spacing: 6) {
            Image(systemName: "exclamationmark.triangle.fill")
                .font(.system(size: 11))
                .foregroundColor(.orange)
            Text(message)
                .font(.system(size: 11))
                .foregroundColor(.secondary)
                .fixedSize(horizontal: false, vertical: true)
            Spacer(minLength: 0)
        }
        .padding(.horizontal, 8)
        .padding(.vertical, 6)
        .background(
            RoundedRectangle(cornerRadius: 7, style: .continuous)
                .fill(Color.orange.opacity(0.10))
        )
    }

    // MARK: Settings View

    private var settingsView: some View {
        VStack(alignment: .leading, spacing: 12) {
            CardContainer {
                Text("状态栏显示")
                    .font(.system(size: 11.5, weight: .semibold))
                    .foregroundColor(.secondary)
                LazyVGrid(columns: [GridItem(.flexible()), GridItem(.flexible())], spacing: 6) {
                    ForEach(DisplayMode.allCases) { mode in
                        let selected = store.displayMode == mode
                        Button {
                            store.displayMode = mode
                        } label: {
                            VStack(alignment: .leading, spacing: 2) {
                                Text(mode.shortTitle)
                                    .font(.system(size: 11.5, weight: selected ? .semibold : .medium))
                                    .foregroundColor(.primary)
                                Text(mode.preview)
                                    .font(.system(size: 10.5).monospacedDigit())
                                    .foregroundColor(.secondary)
                            }
                            .frame(maxWidth: .infinity, alignment: .leading)
                            .padding(.horizontal, 9)
                            .padding(.vertical, 7)
                            .background(
                                RoundedRectangle(cornerRadius: 8, style: .continuous)
                                    .fill(selected ? Color.accentColor.opacity(0.14) : Color.primary.opacity(0.04))
                            )
                            .overlay(
                                RoundedRectangle(cornerRadius: 8, style: .continuous)
                                    .strokeBorder(selected ? Color.accentColor.opacity(0.6) : Color.primary.opacity(0.06), lineWidth: 1)
                            )
                        }
                        .buttonStyle(.plain)
                    }
                }
            }

            CardContainer {
                Text("启用的服务")
                    .font(.system(size: 11.5, weight: .semibold))
                    .foregroundColor(.secondary)
                VStack(spacing: 8) {
                    ForEach(Provider.allCases) { p in
                        Toggle(isOn: Binding(
                            get: { store.isEnabled(p) },
                            set: { enabled in
                                store.setEnabled(p, enabled)
                                if !enabled, selectedTab == .provider(p) {
                                    selectedTab = .all
                                }
                            }
                        )) {
                            HStack(spacing: 6) {
                                Text(p.symbol)
                                    .foregroundColor(p.accentColor)
                                Text(p.name)
                                    .font(.system(size: 12))
                            }
                        }
                        .toggleStyle(.switch)
                        .controlSize(.small)
                    }
                }
            }

            CardContainer {
                VStack(spacing: 8) {
                    Toggle("用量提醒 (80% / 95% / 重置)", isOn: $store.alertsEnabled)
                        .font(.system(size: 12))
                        .toggleStyle(.switch)
                        .controlSize(.small)
                    Divider().opacity(0.35)
                    Toggle("登录时启动", isOn: Binding(
                        get: { store.loginItemEnabled },
                        set: { store.toggleLoginItem($0) }
                    ))
                    .font(.system(size: 12))
                    .toggleStyle(.switch)
                    .controlSize(.small)
                }
            }

            HStack(spacing: 8) {
                linkButton("Claude 用量页") {
                    NSWorkspace.shared.open(URL(string: "https://claude.ai/settings/usage")!)
                }
                linkButton("Codex 用量页") {
                    NSWorkspace.shared.open(URL(string: "https://chatgpt.com/codex/settings/usage")!)
                }
                linkButton("Gemini 网页版") {
                    NSWorkspace.shared.open(URL(string: "https://gemini.google.com/")!)
                }
            }
        }
        .padding(12)
    }

    private func linkButton(_ title: String, action: @escaping () -> Void) -> some View {
        Button(action: action) {
            HStack(spacing: 4) {
                Text(title)
                    .font(.system(size: 11.5, weight: .medium))
                Image(systemName: "arrow.up.right")
                    .font(.system(size: 9.5, weight: .semibold))
            }
            .foregroundColor(.secondary)
            .frame(maxWidth: .infinity)
            .padding(.vertical, 7)
            .background(
                RoundedRectangle(cornerRadius: 8, style: .continuous)
                    .fill(Color.primary.opacity(0.05))
            )
        }
        .buttonStyle(.plain)
    }

    // MARK: Footer

    private var footerBar: some View {
        HStack(spacing: 8) {
            HStack(spacing: 4) {
                Text("近 7 天合计")
                    .font(.system(size: 11))
                    .foregroundColor(.secondary)
                Text(formatCost(store.totalWeekCost, hasUnpriced: store.weekHasUnpriced))
                    .font(.system(size: 11.5, weight: .semibold).monospacedDigit())
                    .foregroundColor(.primary)
            }
            Spacer()
            Button {
                NSApplication.shared.terminate(nil)
            } label: {
                Text("退出")
                    .font(.system(size: 11.5, weight: .medium))
                    .foregroundColor(.secondary)
                    .padding(.horizontal, 8)
                    .padding(.vertical, 3)
                    .background(
                        RoundedRectangle(cornerRadius: 5, style: .continuous)
                            .fill(Color.primary.opacity(0.05))
                    )
            }
            .buttonStyle(.plain)
        }
        .padding(.horizontal, 12)
        .padding(.vertical, 8)
    }
}

// MARK: - Reusable SwiftUI Components

struct CardContainer<Content: View>: View {
    @ViewBuilder let content: Content

    var body: some View {
        VStack(alignment: .leading, spacing: 7) {
            content
        }
        .padding(10)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(
            RoundedRectangle(cornerRadius: 11, style: .continuous)
                .fill(Color.primary.opacity(0.04))
        )
        .overlay(
            RoundedRectangle(cornerRadius: 11, style: .continuous)
                .strokeBorder(Color.primary.opacity(0.07), lineWidth: 0.75)
        )
    }
}

struct QuotaBarRow: View {
    let label: String
    let percent: Double
    let resetDate: Date?
    let accent: Color

    var body: some View {
        let clamped = max(0, min(100, percent))
        let rounded = Int(clamped.rounded())
        let color = barColor(percent: clamped, accent: accent)
        let reset = resetShortText(date: resetDate)

        VStack(spacing: 4) {
            HStack(alignment: .firstTextBaseline, spacing: 6) {
                Text(label)
                    .font(.system(size: 11.5, weight: .medium))
                    .foregroundColor(.primary.opacity(0.9))
                    .lineLimit(1)
                if !reset.isEmpty {
                    Text(reset)
                        .font(.system(size: 10.5).monospacedDigit())
                        .foregroundColor(.secondary.opacity(0.85))
                        .lineLimit(1)
                }
                Spacer(minLength: 4)
                Text("\(rounded)%")
                    .font(.system(size: 12, weight: .semibold).monospacedDigit())
                    .foregroundColor(clamped >= 70 ? color : .primary)
            }
            GeometryReader { geo in
                ZStack(alignment: .leading) {
                    Capsule()
                        .fill(Color.primary.opacity(0.08))
                    if clamped > 0 {
                        Capsule()
                            .fill(color)
                            .frame(width: max(5, geo.size.width * (clamped / 100.0)))
                    }
                }
            }
            .frame(height: 5)
        }
        .help(resetDate != nil ? resetDescription(date: resetDate) : "")
    }
}

struct IconButton: View {
    let systemName: String
    var spinning: Bool = false
    var help: String = ""
    let action: () -> Void

    @State private var hovering = false

    var body: some View {
        Button(action: action) {
            Group {
                if spinning {
                    ProgressView()
                        .controlSize(.mini)
                        .scaleEffect(0.75)
                } else {
                    Image(systemName: systemName)
                        .font(.system(size: 11.5, weight: .medium))
                        .foregroundColor(hovering ? .primary : .secondary)
                }
            }
            .frame(width: 24, height: 24)
            .background(
                RoundedRectangle(cornerRadius: 6, style: .continuous)
                    .fill(hovering ? Color.primary.opacity(0.08) : Color.clear)
            )
        }
        .buttonStyle(.plain)
        .onHover { hovering = $0 }
        .help(help)
    }
}

struct VisualEffectBackground: NSViewRepresentable {
    func makeNSView(context: Context) -> NSVisualEffectView {
        let v = NSVisualEffectView()
        v.material = .popover
        v.blendingMode = .behindWindow
        v.state = .active
        return v
    }

    func updateNSView(_ nsView: NSVisualEffectView, context: Context) {}
}

final class FloatingPanel: NSPanel {
    override var canBecomeKey: Bool { true }
    override var canBecomeMain: Bool { false }
}

// MARK: - AppDelegate (Status Bar + Floating Panel)

final class AppDelegate: NSObject, NSApplicationDelegate, UNUserNotificationCenterDelegate {
    var statusItem: NSStatusItem!
    var panel: FloatingPanel!
    var hosting: NSHostingController<UsagePopoverView>!
    let store = UsageStore()
    var timer: Timer?
    var globalClickMonitor: Any?
    var panelWidth: CGFloat = 356
    var panelHeight: CGFloat = 460
    var anchoredOriginX: CGFloat?
    var anchoredTopY: CGFloat?

    private var maxPopoverBodyHeight: CGFloat {
        let screenH = (statusItem.button?.window?.screen ?? NSScreen.main)?.visibleFrame.height ?? 900
        return max(480, min(800, screenH - 120))
    }

    func applicationDidFinishLaunching(_ notification: Notification) {
        statusItem = NSStatusBar.system.statusItem(withLength: NSStatusItem.variableLength)
        if let button = statusItem.button {
            button.title = "✳ …"
            button.action = #selector(togglePanel(_:))
            button.target = self
            button.sendAction(on: [.leftMouseUp, .rightMouseUp])
        }

        let rootView = UsagePopoverView(store: store, maxScrollHeight: maxPopoverBodyHeight) { [weak self] totalHeight in
            DispatchQueue.main.async {
                self?.updatePanelHeight(totalHeight)
            }
        }
        hosting = NSHostingController(rootView: rootView)

        panel = FloatingPanel(
            contentRect: NSRect(x: 0, y: 0, width: panelWidth, height: panelHeight),
            styleMask: [.nonactivatingPanel, .borderless, .fullSizeContentView],
            backing: .buffered,
            defer: false
        )
        panel.isOpaque = false
        panel.backgroundColor = .clear
        panel.hasShadow = true
        panel.level = .statusBar
        panel.collectionBehavior = [.canJoinAllSpaces, .fullScreenAuxiliary, .transient]
        panel.isMovable = false
        panel.hidesOnDeactivate = false
        panel.contentViewController = hosting

        store.onStatusChange = { [weak self] in
            self?.updateStatusButton()
        }

        UNUserNotificationCenter.current().delegate = self
        if store.alertsEnabled { store.requestNotificationAuth() }

        updateStatusButton()
        store.startLocalSyncServer()
        store.refreshAll(minInterval: 0)
        store.scanLocal(minInterval: 0)

        timer = Timer.scheduledTimer(withTimeInterval: 30, repeats: true) { [weak self] _ in
            guard let self = self else { return }
            self.store.refreshAll(minInterval: UsageStore.pollInterval)
            self.store.scanLocal(minInterval: UsageStore.pollInterval)
            self.store.tick = Date()
            self.updateStatusButton()
        }

        // 支持 ⌘R 刷新、⌘Q 退出、Esc 收起
        NSEvent.addLocalMonitorForEvents(matching: .keyDown) { [weak self] event in
            if event.keyCode == 53, self?.panel.isVisible == true {
                self?.closePanel()
                return nil
            }
            if event.modifierFlags.contains(.command) {
                if event.charactersIgnoringModifiers == "r" {
                    self?.store.manualRefresh()
                    return nil
                }
                if event.charactersIgnoringModifiers == "q" {
                    NSApplication.shared.terminate(nil)
                    return nil
                }
            }
            return event
        }
    }

    @objc func togglePanel(_ sender: AnyObject?) {
        if panel.isVisible {
            closePanel()
        } else {
            openPanel()
        }
    }

    func openPanel() {
        guard let button = statusItem.button, let btnWin = button.window else { return }
        store.refreshAll(minInterval: UsageStore.popoverOpenInterval)
        store.scanLocal(minInterval: 10)
        store.loginItemEnabled = SMAppService.mainApp.status == .enabled

        let anchor = btnWin.frame
        let screen = btnWin.screen ?? NSScreen.main
        let visible = screen?.visibleFrame ?? NSRect(x: 0, y: 0, width: 1440, height: 900)
        let x = min(max(anchor.midX - panelWidth / 2, visible.minX + 8), visible.maxX - panelWidth - 8)
        let topY = anchor.minY - 6
        anchoredOriginX = x
        anchoredTopY = topY

        let fit = hosting.sizeThatFits(in: NSSize(width: panelWidth, height: maxPopoverBodyHeight + 90))
        if fit.height > 80 {
            panelHeight = ceil(min(fit.height, maxPopoverBodyHeight + 90))
        }
        panel.setFrame(NSRect(x: x, y: topY - panelHeight, width: panelWidth, height: panelHeight), display: true)
        panel.makeKeyAndOrderFront(nil)

        globalClickMonitor = NSEvent.addGlobalMonitorForEvents(matching: [.leftMouseDown, .rightMouseDown]) { [weak self] _ in
            self?.closePanel()
        }
    }

    func closePanel() {
        panel.orderOut(nil)
        if let mon = globalClickMonitor {
            NSEvent.removeMonitor(mon)
            globalClickMonitor = nil
        }
    }

    func updatePanelHeight(_ totalHeight: CGFloat) {
        let maxTotal = maxPopoverBodyHeight + 90
        let newH = ceil(min(max(totalHeight, 120), maxTotal))
        guard abs(newH - panelHeight) > 0.5 else { return }
        panelHeight = newH
        guard panel.isVisible, let x = anchoredOriginX, let topY = anchoredTopY else { return }
        // 锁定顶部 Y 和水平 X,只向下平滑伸展/收缩,绝不水平漂移
        panel.setFrame(NSRect(x: x, y: topY - newH, width: panelWidth, height: newH), display: true, animate: false)
    }

    func userNotificationCenter(_ center: UNUserNotificationCenter, willPresent notification: UNNotification,
                                withCompletionHandler completionHandler: @escaping (UNNotificationPresentationOptions) -> Void) {
        completionHandler([.banner, .sound])
    }

    // MARK: Status Bar Rendering

    struct StatusSegment {
        let text: String
        let color: NSColor
        let tooltip: String
    }

    func segment(for provider: Provider) -> StatusSegment {
        switch provider {
        case .claude:
            if store.claudeUsage == nil, let err = store.claudeError {
                return StatusSegment(text: "✳ !", color: .systemRed, tooltip: "Claude: \(err.message)")
            }
            guard let u = store.claudeUsage else {
                return StatusSegment(text: "✳ …", color: .secondaryLabelColor, tooltip: "Claude: 加载中")
            }
            let session = u.fiveHour?.utilization ?? 0
            let weekly = store.maxClaudeWeeklyPercent() ?? 0
            var text = statusText(symbol: "✳", percent: session, resetDate: parseDate(u.fiveHour?.resetsAt))
            if weekly >= 75 { text += " ⚠W\(Int(weekly.rounded()))%" }
            let color = colorFor(percent: max(session, weekly >= 75 ? weekly : 0))
            return StatusSegment(text: text, color: color,
                                 tooltip: "Claude: 5h \(Int(session.rounded()))% · 周 \(Int(weekly.rounded()))%")

        case .antigravity:
            if store.agUsage == nil, let err = store.agError {
                return StatusSegment(text: "✦ !", color: .systemRed, tooltip: "Antigravity: \(err.message)")
            }
            guard let u = store.agUsage else {
                return StatusSegment(text: "✦ …", color: .secondaryLabelColor, tooltip: "Antigravity: 加载中")
            }
            let fiveH = u.maxFiveHourBucket
            let session = fiveH?.usedPercent ?? 0
            let weekly = u.maxWeeklyPercent ?? 0
            var text = statusText(symbol: "✦", percent: session, resetDate: parseDate(fiveH?.resetTime))
            if weekly >= 75 { text += " ⚠W\(Int(weekly.rounded()))%" }
            let color = colorFor(percent: max(session, weekly >= 75 ? weekly : 0))
            return StatusSegment(text: text, color: color,
                                 tooltip: "Antigravity: 5h \(Int(session.rounded()))% · 周 \(Int(weekly.rounded()))%")

        case .codex:
            if store.codexUsage == nil, let err = store.codexError {
                return StatusSegment(text: "◎ !", color: .systemRed, tooltip: "Codex: \(err.message)")
            }
            guard let u = store.codexUsage else {
                return StatusSegment(text: "◎ …", color: .secondaryLabelColor, tooltip: "Codex: 加载中")
            }
            let mainWin = u.statusWindow
            let mainPct = mainWin?.usedPercent ?? 0
            let weeklyWarn = u.weeklyWarningPercent ?? 0
            var text = statusText(symbol: "◎", percent: mainPct, resetDate: mainWin?.resetDate)
            if weeklyWarn >= 75 { text += " ⚠W\(Int(weeklyWarn.rounded()))%" }
            let color = colorFor(percent: max(mainPct, weeklyWarn >= 75 ? weeklyWarn : 0))
            let label = mainWin?.windowLabel ?? "用量"
            var tip = "Codex: \(label) \(Int(mainPct.rounded()))%"
            if let w = u.weeklyWarningPercent { tip += " · 周 \(Int(w.rounded()))%" }
            return StatusSegment(text: text, color: color, tooltip: tip)

        case .geminiWeb:
            let todayCount = store.geminiWebSummary?.today.count ?? 0
            let todayTokens = store.geminiWebSummary?.today.total ?? 0
            let todayCost = store.geminiWebSummary?.today.cost ?? 0
            let hasRL = (store.geminiWebSummary?.rateLimitedToday ?? 0) > 0
            let text = hasRL ? "✧ \(todayCount)次 ⚠" : "✧ \(todayCount)次"
            let color: NSColor = hasRL ? .systemOrange : (todayCount > 0 ? .labelColor : .secondaryLabelColor)
            let tip = "Gemini 网页: 今日 \(todayCount) 次 · \(formatTokens(todayTokens)) (\(formatCost(todayCost, hasUnpriced: store.geminiWebSummary?.today.hasUnpriced == true)))"
            return StatusSegment(text: text, color: color, tooltip: tip)
        }
    }

    func updateStatusButton() {
        guard let button = statusItem.button else { return }
        let font = NSFont.monospacedDigitSystemFont(ofSize: 12, weight: .medium)
        let combined = NSMutableAttributedString()
        var tooltips: [String] = []

        for (idx, provider) in store.enabledProviders.enumerated() {
            if idx > 0 {
                combined.append(NSAttributedString(
                    string: "  ",
                    attributes: [.font: font, .foregroundColor: NSColor.tertiaryLabelColor]))
            }
            let seg = segment(for: provider)
            combined.append(NSAttributedString(
                string: seg.text,
                attributes: [.font: font, .foregroundColor: seg.color]))
            tooltips.append(seg.tooltip)
        }

        button.attributedTitle = combined
        button.toolTip = tooltips.joined(separator: "\n")
    }

    func statusText(symbol: String, percent: Double, resetDate: Date?) -> String {
        let pct = Int(percent.rounded())
        switch store.displayMode {
        case .used:
            return "\(symbol) \(pct)%"
        case .remaining:
            return "\(symbol) 余\(100 - pct)%"
        case .countdown:
            guard let date = resetDate else { return "\(symbol) \(pct)%" }
            let remain = max(0, Int(date.timeIntervalSinceNow))
            if remain >= 86400 {
                return String(format: "%@ %d%% · %dd%dh", symbol, pct, remain / 86400, (remain % 86400) / 3600)
            }
            return String(format: "%@ %d%% · %d:%02d", symbol, pct, remain / 3600, (remain % 3600) / 60)
        case .bar:
            let filled = min(5, max(0, Int((percent / 20).rounded())))
            return "\(symbol) " + String(repeating: "▰", count: filled) + String(repeating: "▱", count: 5 - filled)
        }
    }
}

// MARK: - Entry

let app = NSApplication.shared
let delegate = AppDelegate()
app.delegate = delegate
app.setActivationPolicy(.accessory)
app.run()
