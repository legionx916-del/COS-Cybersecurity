package cos

import android.os.Bundle
import androidx.activity.ComponentActivity
import androidx.activity.compose.setContent
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.darkColorScheme
import androidx.compose.ui.graphics.Color
import com.isi.legion.launcher.R
import cos.backend.GoOrchestratorClient
import cos.ui.FlagshipChatDashboard

/**
 * Launcher activity for the ISI Legion console.
 *
 * The Compose surface is the pre-existing [FlagshipChatDashboard]; this class
 * only supplies the activity lifecycle and the orchestrator endpoint, which is
 * configurable through the `orchestrator_endpoint` string resource instead of
 * being hardcoded in the client.
 */
class MainActivity : ComponentActivity() {
    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)

        val orchestratorClient = GoOrchestratorClient(
            endpoint = getString(R.string.orchestrator_endpoint)
        )

        setContent {
            MaterialTheme(colorScheme = darkColorScheme()) {
                Surface(color = Color(0xFF0A0A0F)) {
                    FlagshipChatDashboard(orchestratorClient = orchestratorClient)
                }
            }
        }
    }
}
