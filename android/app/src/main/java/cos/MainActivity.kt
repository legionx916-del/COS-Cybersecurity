package cos

import android.os.Bundle
import androidx.activity.ComponentActivity
import androidx.activity.compose.setContent
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.darkColorScheme
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.graphics.Color
import com.isi.legion.launcher.R
import cos.backend.GoOrchestratorClient

/**
 * Launcher activity for ISI Legion.
 *
 * The kernel chat from the previous milestone is preserved; the Omnibot Buddy
 * console is embedded beside it so the Tool Fabric screens are available on a
 * device. The console URL is stored in app preferences and can be changed from
 * the console tab, so no deployment URL is baked into the APK.
 */
class MainActivity : ComponentActivity() {
    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)

        val orchestratorClient = GoOrchestratorClient(
            endpoint = getString(R.string.orchestrator_endpoint)
        )
        val preferences = getSharedPreferences(PREFERENCES, MODE_PRIVATE)
        val defaultConsoleUrl = getString(R.string.console_url)
        val savedConsoleUrl = preferences.getString(KEY_CONSOLE_URL, null) ?: defaultConsoleUrl

        setContent {
            var consoleUrl by remember { mutableStateOf(savedConsoleUrl) }

            MaterialTheme(colorScheme = darkColorScheme()) {
                Surface(color = Color(0xFF0A0A0F)) {
                    OmnibotShell(
                        orchestratorClient = orchestratorClient,
                        consoleUrl = consoleUrl,
                        onConsoleUrlChange = { next ->
                            consoleUrl = next
                            preferences.edit().putString(KEY_CONSOLE_URL, next).apply()
                        }
                    )
                }
            }
        }
    }

    private companion object {
        const val PREFERENCES = "omnibot"
        const val KEY_CONSOLE_URL = "console_url"
    }
}
