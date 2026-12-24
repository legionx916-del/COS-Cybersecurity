package cos.ui

import android.os.Bundle
import androidx.activity.ComponentActivity
import androidx.activity.compose.setContent
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.ui.graphics.Color
import com.isi.legion.launcher.BuildConfig
import cos.backend.GoOrchestratorClient

/**
 * Entry point for the ISI-Legion Android surface.
 *
 * The endpoint is overridable with `-PcosGateway=http://host:port/evaluate`
 * (exposed as BuildConfig.COS_GATEWAY).
 */
class MainActivity : ComponentActivity() {
    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        val client = GoOrchestratorClient(BuildConfig.COS_GATEWAY)
        setContent {
            MaterialTheme {
                Surface(color = Color(0xFF0A0A0F)) {
                    FlagshipChatDashboard(orchestratorClient = client)
                }
            }
        }
    }
}
