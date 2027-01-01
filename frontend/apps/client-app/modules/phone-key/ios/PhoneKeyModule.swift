import ExpoModulesCore
import Security
import UIKit

private let tag = "binas.phone".data(using: .utf8)!
/// What stands before the point of a P-256 key in the usual form (SubjectPublicKeyInfo).
private let head = Data([0x30, 0x59, 0x30, 0x13, 0x06, 0x07, 0x2A, 0x86, 0x48, 0xCE, 0x3D, 0x02, 0x01, 0x06, 0x08, 0x2A, 0x86, 0x48, 0xCE, 0x3D, 0x03, 0x01, 0x07, 0x03, 0x42, 0x00])

struct NoKey: Error {}

/// The key of the phone. It is made in the Secure Enclave and never comes out.
public class PhoneKeyModule: Module {
  public func definition() -> ModuleDefinition {
    Name("PhoneKey")

    /// The public half, or nothing when there is no key yet.
    AsyncFunction("publicKey") { () -> String? in try self.key().map(self.shown) }

    AsyncFunction("make") { () -> String in
      if let key = try self.key() { return try self.shown(key) }
      var error: Unmanaged<CFError>?
      guard let access = SecAccessControlCreateWithFlags(nil, kSecAttrAccessibleAfterFirstUnlockThisDeviceOnly, .privateKeyUsage, &error) else { throw error!.takeRetainedValue() }
      var wish: [CFString: Any] = [
        kSecAttrKeyType: kSecAttrKeyTypeECSECPrimeRandom, kSecAttrKeySizeInBits: 256,
        kSecPrivateKeyAttrs: [kSecAttrIsPermanent: true, kSecAttrApplicationTag: tag, kSecAttrAccessControl: access] as [CFString: Any],
      ]
      #if !targetEnvironment(simulator)
      wish[kSecAttrTokenID] = kSecAttrTokenIDSecureEnclave
      #endif
      guard let key = SecKeyCreateRandomKey(wish as CFDictionary, &error) else { throw error!.takeRetainedValue() }
      return try self.shown(key)
    }

    AsyncFunction("sign") { (text: String) -> String in
      guard let key = try self.key() else { throw NoKey() }
      var error: Unmanaged<CFError>?
      guard let sign = SecKeyCreateSignature(key, .ecdsaSignatureMessageX962SHA256, Data(text.utf8) as CFData, &error) else { throw error!.takeRetainedValue() }
      return (sign as Data).base64EncodedString()
    }

    Function("facts") { () -> [String: Any] in
      [
        "model": self.model(), "system": "ios", "system_version": UIDevice.current.systemVersion,
        "hint": UIDevice.current.identifierForVendor?.uuidString ?? "", "changed_system": self.changed(),
      ]
    }
  }

  private func key() throws -> SecKey? {
    let ask: [CFString: Any] = [kSecClass: kSecClassKey, kSecAttrApplicationTag: tag, kSecAttrKeyType: kSecAttrKeyTypeECSECPrimeRandom, kSecReturnRef: true]
    var found: CFTypeRef?
    let status = SecItemCopyMatching(ask as CFDictionary, &found)
    if status == errSecItemNotFound { return nil }
    guard status == errSecSuccess, let key = found else { throw NSError(domain: NSOSStatusErrorDomain, code: Int(status)) }
    return (key as! SecKey)
  }

  private func shown(_ key: SecKey) throws -> String {
    var error: Unmanaged<CFError>?
    guard let open = SecKeyCopyPublicKey(key), let point = SecKeyCopyExternalRepresentation(open, &error) else { throw NoKey() }
    return (head + (point as Data)).base64EncodedString()
  }

  /// Such as iPhone16,2.
  private func model() -> String {
    var info = utsname()
    uname(&info)
    return withUnsafeBytes(of: &info.machine) { String(decoding: $0.prefix(while: { $0 != 0 }), as: UTF8.self) }
  }

  /// Only what is easy to see. Whether the app itself was changed, Apple says to the core.
  private func changed() -> Bool {
    ["/Applications/Cydia.app", "/Library/MobileSubstrate/MobileSubstrate.dylib", "/usr/sbin/sshd", "/etc/apt", "/var/jb"].contains { FileManager.default.fileExists(atPath: $0) }
  }
}
