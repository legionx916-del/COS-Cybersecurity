package cos.backend

import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import java.net.HttpURLConnection
import java.net.URL

class GoOrchestratorClient(
    private val endpoint: String = "http://127.0.0.1:8501/evaluate"
) {
    suspend fun evaluateVector(input: String): String = withContext(Dispatchers.IO) {
        val json = """{"entropy":0.89,"qubits":2,"capability_gate":true,"lease_active":true}"""
        val url = URL(endpoint)
        val conn = url.openConnection() as HttpURLConnection
        conn.requestMethod = "POST"
        conn.setRequestProperty("Content-Type", "application/json")
        conn.doOutput = true
        conn.outputStream.use { it.write(json.toByteArray()) }
        conn.inputStream.bufferedReader().readText()
    }
}
