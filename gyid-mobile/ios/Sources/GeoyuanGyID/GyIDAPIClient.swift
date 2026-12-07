// MARK: - GyIDAPIClient: 两阶段登录协议
//
// 和 Web 入口完全复用同一个 /api/v1/auth/gyid-init + gyid-complete 端点。
// entry_type 参数由服务端根据 Accept 头或客户端传值自动识别为 "mobile"。

import Foundation

/// GyID 登录结果
public struct GyIDAuthResult: Codable {
    public let status: String       // "ok"
    public let gyid: String         // 32 hex chars
    public let confidence: Double   // 0.0 ~ 1.0
    public let entryType: String    // "mobile"
    public let factorCount: Int
    public let newBinding: Bool
    public let sessionToken: String
    public let sessionExpires: Int  // seconds
    public let needChallenge: Bool
    public let geoyuanUserID: Int64

    enum CodingKeys: String, CodingKey {
        case status, gyid, confidence
        case entryType = "entry_type"
        case factorCount = "factor_count"
        case newBinding = "new_binding"
        case sessionToken = "session_token"
        case sessionExpires = "session_expires"
        case needChallenge = "need_challenge"
        case geoyuanUserID = "geoyuan_user_id"
    }
}

/// GyID API 客户端
public final class GyIDAPIClient {
    private let baseURL: URL
    private let session: URLSession

    /// - Parameter baseURL: API 根地址，例: URL(string: "https://geoyuan.com")!
    /// - Parameter session: 可选自定义 URLSession（通常用于注入网络层 / Mock）
    public init(baseURL: URL, session: URLSession = .shared) {
        self.baseURL = baseURL
        self.session = session
    }

    // MARK: Stage 1 — gyid-init

    /// 第一阶段：用用户名向服务器要 challenge。
    /// - Returns: session_id + challenge，下一步回传给 complete
    public func initiate(username: String) async throws -> (sessionID: String, challenge: String) {
        let url = baseURL.appendingPathComponent("api/v1/auth/gyid-init")
        var req = URLRequest(url: url)
        req.httpMethod = "POST"
        req.setValue("application/json", forHTTPHeaderField: "Content-Type")
        req.httpBody = try JSONEncoder().encode(["username": username])
        req.setValue("geoyuan-ios", forHTTPHeaderField: "X-Geoyuan-Client")

        let (data, response) = try await session.data(for: req)
        guard let http = response as? HTTPURLResponse else { throw GyIDError.networkError }
        guard http.statusCode == 200 else {
            throw GyIDError.serverError(code: http.statusCode, body: String(data: data, encoding: .utf8))
        }

        struct InitResp: Decodable {
            let session_id: String
            let challenge: String
        }
        let resp = try JSONDecoder().decode(InitResp.self, from: data)
        return (resp.session_id, resp.challenge)
    }

    // MARK: Stage 2 — gyid-complete

    /// 第二阶段：提交 challenge + 采集到的因子 → 服务器算 GyID + 绑定 + 签发 JWT
    /// - Parameters:
    ///   - username: 用户名（必须和 init 一致）
    ///   - sessionID: init 返回的 session_id
    ///   - challenge: init 返回的 challenge
    ///   - factors: GeoyuanGyID.collectFactors() 的输出
    ///   - entry: "mobile"（默认）
    public func complete(username: String, sessionID: String, challenge: String,
                          factors: [String: String], entry: String = "mobile") async throws -> GyIDAuthResult {
        let url = baseURL.appendingPathComponent("api/v1/auth/gyid-complete")
        var req = URLRequest(url: url)
        req.httpMethod = "POST"
        req.setValue("application/json", forHTTPHeaderField: "Content-Type")
        req.setValue("geoyuan-ios", forHTTPHeaderField: "X-Geoyuan-Client")

        struct CompleteReq: Encodable {
            let session_id, challenge, username: String
            let factors: [String: String]
            let entry_type: String
        }
        req.httpBody = try JSONEncoder().encode(
            CompleteReq(session_id: sessionID, challenge: challenge,
                        username: username, factors: factors, entry_type: entry)
        )

        let (data, response) = try await session.data(for: req)
        guard let http = response as? HTTPURLResponse else { throw GyIDError.networkError }
        guard http.statusCode == 200 else {
            throw GyIDError.serverError(code: http.statusCode, body: String(data: data, encoding: .utf8))
        }

        return try JSONDecoder().decode(GyIDAuthResult.self, from: data)
    }
}

// MARK: - Errors

public enum GyIDError: LocalizedError {
    case networkError
    case serverError(code: Int, body: String?)
    case decodeFailed

    public var errorDescription: String? {
        switch self {
        case .networkError: return "Network unreachable"
        case .serverError(let code, let body): return "Server error \(code): \(body ?? "")"
        case .decodeFailed: return "Failed to decode API response"
        }
    }
}
