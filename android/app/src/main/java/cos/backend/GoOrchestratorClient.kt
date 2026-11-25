package cos.backend

import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import java.net.HttpURLConnection
import java.net.URL

/**
 * Client for the Go orchestrator's POST /evaluate endpoint.
 *
 * The kernel requires an X-Auth-Token header (see src/main.go); without one
 * every request is answered 401, so the token is an explicit parameter rather
 * than something baked into the APK.
 */
class GoOrchestratorClient(
    private val endpoint: String = "http://127.0.0.1:8501/evaluate",
    private val authToken: String = ""
) {
    suspend fun evaluateVector(input: String): String = withContext(Dispatchers.IO) {
        val escaped = input
            .replace("\\", "\\\\")
            .replace("\"", "\\\"")
            .replace("\n", "\\n")

        val json = """{"entropy":0.89,"qubits":2,"capability_gate":true,"lease_active":true,"prompt":"$escaped"}"""

        val conn = (URL(endpoint).openConnection() as HttpURLConnection).apply {
            requestMethod = "POST"
            connectTimeout = 10_000
            readTimeout = 15_000
            doOutput = true
            setRequestProperty("Content-Type", "application/json")
            if (authToken.isNotEmpty()) {
                setRequestProperty("X-Auth-Token", authToken)
            }
        }

        try {
            conn.outputStream.use { it.write(json.toByteArray()) }

            val code = conn.responseCode
            val stream = if (code in 200..299) conn.inputStream else conn.errorStream
            val body = stream?.bufferedReader()?.use { it.readText() }.orEmpty()

            if (code in 200..299) body else "HTTP $code: $body"
        } catch (error: Exception) {
            "request failed: ${error.message}"
        } finally {
            conn.disconnect()
        }
    }
}
