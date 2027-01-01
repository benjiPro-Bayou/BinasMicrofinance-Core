package et.binascore.phonekey

import android.annotation.SuppressLint
import android.content.pm.PackageManager
import android.os.Build
import android.provider.Settings
import android.security.keystore.KeyGenParameterSpec
import android.security.keystore.KeyProperties
import android.security.keystore.StrongBoxUnavailableException
import android.util.Base64
import expo.modules.kotlin.exception.Exceptions
import expo.modules.kotlin.modules.Module
import expo.modules.kotlin.modules.ModuleDefinition
import java.io.File
import java.security.KeyPairGenerator
import java.security.KeyStore
import java.security.Signature
import java.security.spec.ECGenParameterSpec

private const val STORE = "AndroidKeyStore"
private const val NAME = "binas.phone"

/** The key of the phone. It is made in the safe part of the phone and never comes out. */
class PhoneKeyModule : Module() {
  private val context get() = appContext.reactContext ?: throw Exceptions.ReactContextLost()

  override fun definition() = ModuleDefinition {
    Name("PhoneKey")

    /** The public half, or nothing when there is no key yet. */
    AsyncFunction("publicKey") { publicKey() }

    AsyncFunction("make") {
      publicKey() ?: run {
        if (context.packageManager.hasSystemFeature(PackageManager.FEATURE_STRONGBOX_KEYSTORE) && Build.VERSION.SDK_INT >= Build.VERSION_CODES.P) {
          try { make(true) } catch (_: StrongBoxUnavailableException) { make(false) }
        } else {
          make(false)
        }
        publicKey()
      }
    }

    AsyncFunction("sign") { text: String ->
      val key = store().getKey(NAME, null) as? java.security.PrivateKey ?: throw IllegalStateException("there is no key")
      val sign = Signature.getInstance("SHA256withECDSA")
      sign.initSign(key)
      sign.update(text.toByteArray(Charsets.UTF_8))
      Base64.encodeToString(sign.sign(), Base64.NO_WRAP)
    }

    Function("facts") {
      mapOf(
        "model" to "${Build.MANUFACTURER} ${Build.MODEL}",
        "system" to "android",
        "system_version" to Build.VERSION.RELEASE,
        "hint" to hint(),
        "changed_system" to changed(),
      )
    }
  }

  private fun store() = KeyStore.getInstance(STORE).apply { load(null) }

  private fun publicKey(): String? = store().getCertificate(NAME)?.publicKey?.encoded?.let { Base64.encodeToString(it, Base64.NO_WRAP) }

  private fun make(strong: Boolean) {
    val spec = KeyGenParameterSpec.Builder(NAME, KeyProperties.PURPOSE_SIGN)
      .setAlgorithmParameterSpec(ECGenParameterSpec("secp256r1"))
      .setDigests(KeyProperties.DIGEST_SHA256)
    if (strong && Build.VERSION.SDK_INT >= Build.VERSION_CODES.P) spec.setIsStrongBoxBacked(true)
    KeyPairGenerator.getInstance(KeyProperties.KEY_ALGORITHM_EC, STORE).apply { initialize(spec.build()) }.generateKeyPair()
  }

  /** The same after the app was installed again, and different for the app of another company. */
  @SuppressLint("HardwareIds")
  private fun hint(): String = Settings.Secure.getString(context.contentResolver, Settings.Secure.ANDROID_ID) ?: ""

  /** Only what is easy to see. Whether the app itself was changed, Google says to the core. */
  private fun changed(): Boolean = Build.TAGS?.contains("test-keys") == true ||
    listOf("/system/bin/su", "/system/xbin/su", "/sbin/su", "/system/app/Superuser.apk", "/data/local/bin/su", "/data/local/xbin/su").any { File(it).exists() }
}
