import LocalAuthentication

func makeVerifier() -> any Verifier { DeviceVerifier() }

private final class DeviceVerifier: Verifier {
    func verify(reason: String, cancelLabel: String) async throws -> Bool {
        let authentication = LAContext()
        authentication.localizedCancelTitle = cancelLabel
        authentication.touchIDAuthenticationAllowableReuseDuration = 0
        let policy = LAPolicy.deviceOwnerAuthentication
        guard authentication.canEvaluatePolicy(policy, error: nil) else {
            throw NativeError.unsupported
        }
        return try await withTaskCancellationHandler {
            try Task.checkCancellation()
            return try await authentication.evaluatePolicy(policy, localizedReason: reason)
        } onCancel: {
            authentication.invalidate()
        }
    }

    func close() {}
}
