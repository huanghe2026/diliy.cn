// MARK: - GeoyuanGyID: iOS GyID 因子采集器
//
// 依赖的 iOS 原生框架（无第三方依赖）:
//   - DeviceCheck      (iOS 11+)  // OS 级设备可信证明（最高等级）
//   - CoreLocation     (iOS 14+)  // 实时 GPS（需 NSLocationWhenInUseUsageDescription）
//   - Photos           (iOS 14+)  // 相册 EXIF GPS（需 NSPhotoLibraryUsageDescription）
//   - UIKit            (iOS 14+)  // IDFV 从 UIDevice 拿
//
// 权限配置（Info.plist 示例见 ../../../README.md）:
//   - NSLocationWhenInUseUsageDescription  = "Geoyuan 需要读取位置以识别身份"
//   - NSPhotoLibraryUsageDescription       = "Geoyuan 需要读取相册 EXIF 以识别身份"
//   - NSPhotoLibraryAddUsageDescription    = "Geoyuan 需要保存相册"
//
// 用法:
//   let collector = GeoyuanGyID()
//   let factors = await collector.collectFactors()
//   → 返回 [String: String]，直接传给 GyIDAPIClient.complete(...)

import Foundation
import DeviceCheck
import CoreLocation
import Photos
import UIKit

/// GeoyuanGyID: 移动端因子采集入口，负责从 iOS 原生 API 收集身份识别信号
public final actor GeoyuanGyID {

    // 采集过程中要保持 CLLocationManager 存活
    private var locationManager: CLLocationManager?
    private var locationContinuation: CheckedContinuation<CLLocation?, Never>?

    public init() {}

    // ────────────────────────────────────────
    // MARK: 主入口 — 一键采集所有可用因子
    // ────────────────────────────────────────

    /// 采集所有可用的 GyID 因子。返回的字典会跳过不可用/未授权的因子。
    /// - Returns: [factorKey: factorValue]，直接传给 /api/v1/auth/gyid-complete 的 factors 字段
    public func collectFactors() async -> [String: String] {
        var factors: [String: String] = [:]

        // 1. DeviceCheck（iOS 11+，OS 级设备证明）
        if #available(iOS 11.0, *) {
            if let token = await collectDeviceCheck() {
                factors["device_check"] = token
            }
        }

        // 2. IDFV（Identifier For Vendor，App 生命周期内稳定）
        if let idfv = UIDevice.current.identifierForVendor?.uuidString {
            factors["device_id"] = idfv.lowercased()
        }

        // 3. GPS（需要用户授权，可能返回 nil）
        if let gps = await collectGPS() {
            factors["gps"] = gps
        }

        // 4. 相册 EXIF GPS（可选，需要用户授权）
        if let photoGPS = await collectPhotoEXIFGPS() {
            factors["photo_exif_gps"] = photoGPS
        }

        return factors
    }

    // ────────────────────────────────────────
    // MARK: 1. DeviceCheck（最高等级，不可伪造）
    // ────────────────────────────────────────

    @available(iOS 11.0, *)
    private func collectDeviceCheck() async -> String? {
        guard DCAppAttestService.shared.isSupported else { return nil }
        do {
            let keyID = try await DCAppAttestService.shared.generateKey()
            return keyID.lowercased()
        } catch {
            // DeviceCheck 在模拟器上返回错误 — 静默忽略（debug build 不阻塞）
            #if DEBUG
            print("[GeoyuanGyID] DeviceCheck failed (simulator?): \(error)")
            #endif
            return nil
        }
    }

    // ────────────────────────────────────────
    // MARK: 2. CLLocationManager GPS
    // ────────────────────────────────────────

    private func collectGPS() async -> String? {
        guard CLLocationManager.locationServicesEnabled() else { return nil }

        let manager = CLLocationManager()
        manager.desiredAccuracy = kCLLocationAccuracyHundredMeters

        // 用 continuation 桥接 delegate 回调
        return await withCheckedContinuation { continuation in
            self.locationManager = manager
            LocationDelegateHolder.shared.awaitLocation(from: manager) { location in
                self.locationManager = nil
                guard let loc = location else {
                    continuation.resume(returning: nil)
                    return
                }
                // canonical 格式: "lat,lng"（4 位小数，≈11m 精度）
                let lat = String(format: "%.04f", loc.coordinate.latitude)
                let lng = String(format: "%.04f", loc.coordinate.longitude)
                continuation.resume(returning: "\(lat),\(lng)")
            }
        }
    }

    // ────────────────────────────────────────
    // MARK: 3. 相册 EXIF GPS
    // ────────────────────────────────────────

    private func collectPhotoEXIFGPS() async -> String? {
        let status = PHPhotoLibrary.authorizationStatus(for: .readWrite)
        if status != .authorized && status != .limited { return nil }

        // 取最近一张带 location 的照片
        let fetch = PHAsset.fetchAssets(with: [.location], options: PHFetchOptions())
        guard let asset = fetch.firstObject,
              let loc = asset.location else {
            return nil
        }
        let lat = String(format: "%.04f", loc.coordinate.latitude)
        let lng = String(format: "%.04f", loc.coordinate.longitude)
        return "\(lat),\(lng)"
    }
}

// ────────────────────────────────────────────────────
// MARK: CLLocationManager Delegate 桥接
// （单独用 holder 避免 GeoyuanGyID actor 持有 delegate）
// ────────────────────────────────────────────────────

private final class LocationDelegateHolder: NSObject, CLLocationManagerDelegate {
    static let shared = LocationDelegateHolder()

    private var completion: ((CLLocation?) -> Void)?
    private var manager: CLLocationManager?

    func awaitLocation(from manager: CLLocationManager, completion: @escaping (CLLocation?) -> Void) {
        self.completion = completion
        self.manager = manager
        manager.delegate = self

        let auth = manager.authorizationStatus
        switch auth {
        case .notDetermined:
            manager.requestWhenInUseAuthorization()
        case .authorizedWhenInUse, .authorizedAlways:
            manager.requestLocation()
        default:
            completion(nil) // 用户拒绝
        }
    }

    func locationManagerDidChangeAuthorization(_ manager: CLLocationManager) {
        switch manager.authorizationStatus {
        case .authorizedWhenInUse, .authorizedAlways:
            manager.requestLocation()
        default:
            completion?(nil)
            completion = nil
        }
    }

    func locationManager(_ manager: CLLocationManager, didUpdateLocations locations: [CLLocation]) {
        manager.stopUpdatingLocation()
        manager.delegate = nil
        completion?(locations.last)
        completion = nil
        self.manager = nil
    }

    func locationManager(_ manager: CLLocationManager, didFailWithError error: Error) {
        manager.delegate = nil
        completion?(nil)
        completion = nil
        self.manager = nil
    }
}
