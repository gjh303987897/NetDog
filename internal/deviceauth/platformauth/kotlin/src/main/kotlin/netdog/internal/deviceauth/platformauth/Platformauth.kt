package netdog.internal.deviceauth.platformauth

import android.app.Activity
import android.app.KeyguardManager
import android.content.Intent
import android.hardware.biometrics.BiometricManager.Authenticators
import android.hardware.biometrics.BiometricPrompt
import android.os.Build
import android.os.CancellationSignal
import androidx.activity.ComponentActivity
import androidx.activity.result.ActivityResultLauncher
import androidx.activity.result.contract.ActivityResultContracts
import dev.mygo.Native
import dev.mygo.NativeUnsupportedException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.suspendCancellableCoroutine
import kotlinx.coroutines.withContext
import java.util.UUID
import kotlin.coroutines.resume

fun makeVerifier(): Verifier = DeviceVerifier()

private class DeviceVerifier : Verifier {
    override suspend fun verify(reason: String, cancelLabel: String): Boolean = withContext(Dispatchers.Main.immediate) {
        val activity = Native.activity as? ComponentActivity ?: throw NativeUnsupportedException()
        if (activity.isFinishing || activity.isDestroyed) throw NativeUnsupportedException()
        val keyguard = activity.getSystemService(KeyguardManager::class.java) ?: throw NativeUnsupportedException()
        if (!keyguard.isDeviceSecure) throw NativeUnsupportedException()
        if (Build.VERSION.SDK_INT >= 30) {
            verifyWithPrompt(activity, reason)
        } else {
            verifyWithKeyguard(activity, keyguard, reason)
        }
    }

    override fun close() {}

    @android.annotation.TargetApi(30)
    private suspend fun verifyWithPrompt(activity: Activity, reason: String): Boolean =
        suspendCancellableCoroutine { continuation ->
            val signal = CancellationSignal()
            val prompt = BiometricPrompt.Builder(activity)
                .setTitle(reason)
                .setAllowedAuthenticators(Authenticators.BIOMETRIC_STRONG or Authenticators.DEVICE_CREDENTIAL)
                .build()
            continuation.invokeOnCancellation { signal.cancel() }
            prompt.authenticate(signal, activity.mainExecutor, object : BiometricPrompt.AuthenticationCallback() {
                override fun onAuthenticationSucceeded(result: BiometricPrompt.AuthenticationResult) {
                    if (continuation.isActive) continuation.resume(true)
                }

                override fun onAuthenticationError(errorCode: Int, errString: CharSequence) {
                    if (continuation.isActive) continuation.resume(false)
                }
            })
        }

    @Suppress("DEPRECATION") // Earlier Android versions use the system confirmation activity.
    private suspend fun verifyWithKeyguard(activity: ComponentActivity, keyguard: KeyguardManager, reason: String): Boolean {
        val intent = keyguard.createConfirmDeviceCredentialIntent(reason, null) ?: throw NativeUnsupportedException()
        var launcher: ActivityResultLauncher<Intent>? = null
        try {
            return suspendCancellableCoroutine { continuation ->
                val registration = activity.activityResultRegistry.register(
                    "netdog-private-key-${UUID.randomUUID()}", ActivityResultContracts.StartActivityForResult()
                ) { result ->
                    if (continuation.isActive) continuation.resume(result.resultCode == Activity.RESULT_OK)
                }
                launcher = registration
                registration.launch(intent)
            }
        } finally {
            launcher?.unregister()
        }
    }
}
