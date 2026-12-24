package cos

import android.annotation.SuppressLint
import android.webkit.CookieManager
import android.webkit.WebChromeClient
import android.webkit.WebResourceError
import android.webkit.WebResourceRequest
import android.webkit.WebSettings
import android.webkit.WebView
import android.webkit.WebViewClient
import androidx.activity.compose.BackHandler
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.material3.Button
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Tab
import androidx.compose.material3.TabRow
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.compose.ui.viewinterop.AndroidView
import cos.backend.GoOrchestratorClient
import cos.ui.FlagshipChatDashboard

/**
 * The launcher shell.
 *
 * The pre-existing native kernel chat is untouched and remains available on the
 * first tab. The second tab is the Omnibot Buddy console itself, so the
 * assistant, Tool Fabric, approvals and receipts are reachable on a phone
 * without duplicating that UI natively.
 */
@Composable
fun OmnibotShell(
    orchestratorClient: GoOrchestratorClient,
    consoleUrl: String,
    onConsoleUrlChange: (String) -> Unit
) {
    var tab by rememberSaveable { mutableStateOf(1) }

    Column(modifier = Modifier.fillMaxSize().background(Color(0xFF0A0A0F))) {
        TabRow(
            selectedTabIndex = tab,
            containerColor = Color(0xFF111115),
            contentColor = Color(0xFFE4E4E7)
        ) {
            Tab(
                selected = tab == 0,
                onClick = { tab = 0 },
                text = { Text("Kernel chat", fontSize = 12.sp) }
            )
            Tab(
                selected = tab == 1,
                onClick = { tab = 1 },
                text = { Text("Omnibot console", fontSize = 12.sp) }
            )
        }

        Box(modifier = Modifier.fillMaxSize()) {
            if (tab == 0) {
                FlagshipChatDashboard(orchestratorClient = orchestratorClient)
            } else {
                OmnibotConsole(
                    initialUrl = consoleUrl,
                    onUrlPersist = onConsoleUrlChange
                )
            }
        }
    }
}

private fun normalizeConsoleUrl(input: String): String {
    val trimmed = input.trim()
    if (trimmed.isEmpty()) return ""
    return if (trimmed.startsWith("http://") || trimmed.startsWith("https://")) {
        trimmed
    } else {
        "https://$trimmed"
    }
}

@SuppressLint("SetJavaScriptEnabled")
@Composable
fun OmnibotConsole(initialUrl: String, onUrlPersist: (String) -> Unit) {
    val context = LocalContext.current
    var activeUrl by rememberSaveable { mutableStateOf(initialUrl) }
    var field by rememberSaveable { mutableStateOf(initialUrl) }
    var loading by remember { mutableStateOf(true) }
    var progress by remember { mutableFloatStateOf(0f) }
    var error by remember { mutableStateOf<String?>(null) }
    var canGoBack by remember { mutableStateOf(false) }

    val webView = remember {
        WebView(context).apply {
            settings.javaScriptEnabled = true
            settings.domStorageEnabled = true
            settings.databaseEnabled = true
            settings.loadWithOverviewMode = true
            settings.useWideViewPort = true
            settings.setSupportZoom(false)
            settings.builtInZoomControls = false
            settings.mediaPlaybackRequiresUserGesture = true
            settings.allowFileAccess = false
            settings.allowContentAccess = false
            settings.mixedContentMode = WebSettings.MIXED_CONTENT_NEVER_ALLOW
            settings.cacheMode = WebSettings.LOAD_DEFAULT
            webViewClient = object : WebViewClient() {
                override fun onPageStarted(view: WebView?, url: String?, favicon: android.graphics.Bitmap?) {
                    loading = true
                    error = null
                    canGoBack = view?.canGoBack() == true
                }

                override fun onPageFinished(view: WebView?, url: String?) {
                    loading = false
                    progress = 1f
                    canGoBack = view?.canGoBack() == true
                }

                override fun onReceivedError(
                    view: WebView?,
                    request: WebResourceRequest?,
                    webError: WebResourceError?
                ) {
                    if (request?.isForMainFrame == true) {
                        loading = false
                        error = "Could not reach $activeUrl (${webError?.description ?: "network error"}). " +
                            "Set the console URL to the machine running Omnibot Buddy."
                    }
                }

                override fun shouldOverrideUrlLoading(
                    view: WebView?,
                    request: WebResourceRequest?
                ): Boolean {
                    val target = request?.url?.toString().orEmpty()
                    return !(target.startsWith("http://") || target.startsWith("https://"))
                }
            }
            webChromeClient = object : WebChromeClient() {
                override fun onProgressChanged(view: WebView?, newProgress: Int) {
                    progress = newProgress / 100f
                    loading = newProgress < 100
                }
            }
        }
    }

    LaunchedEffect(Unit) {
        CookieManager.getInstance().setAcceptCookie(true)
        CookieManager.getInstance().setAcceptThirdPartyCookies(webView, true)
        webView.loadUrl(activeUrl)
    }

    DisposableEffect(Unit) {
        onDispose {
            webView.stopLoading()
            webView.destroy()
        }
    }

    BackHandler(enabled = canGoBack) { webView.goBack() }

    Column(modifier = Modifier.fillMaxSize().background(Color(0xFF0A0A0F))) {
        Column(modifier = Modifier.fillMaxWidth().padding(horizontal = 12.dp, vertical = 8.dp)) {
            Row(verticalAlignment = Alignment.CenterVertically) {
                OutlinedTextField(
                    value = field,
                    onValueChange = { field = it },
                    modifier = Modifier.weight(1f),
                    singleLine = true,
                    label = { Text("Console URL", fontSize = 10.sp) },
                    textStyle = MaterialTheme.typography.bodySmall,
                    keyboardOptions = KeyboardOptions(
                        keyboardType = KeyboardType.Uri,
                        imeAction = ImeAction.Go
                    )
                )
                Spacer(modifier = Modifier.width(8.dp))
                Button(
                    onClick = {
                        val next = normalizeConsoleUrl(field)
                        if (next.isNotEmpty()) {
                            activeUrl = next
                            field = next
                            error = null
                            onUrlPersist(next)
                            webView.loadUrl(next)
                        }
                    }
                ) {
                    Text("Load", fontSize = 12.sp)
                }
            }
            Row(
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(4.dp)
            ) {
                Text(
                    text = activeUrl,
                    color = Color(0xFF71717A),
                    fontSize = 10.sp,
                    modifier = Modifier.weight(1f)
                )
                TextButton(onClick = { webView.reload() }) {
                    Text("Reload", fontSize = 11.sp)
                }
                TextButton(
                    onClick = {
                        val next = normalizeConsoleUrl(initialUrl)
                        activeUrl = next
                        field = next
                        error = null
                        onUrlPersist(next)
                        webView.loadUrl(next)
                    }
                ) {
                    Text("Default", fontSize = 11.sp)
                }
            }
        }

        if (loading) {
            LinearProgressIndicator(
                progress = { progress },
                modifier = Modifier.fillMaxWidth(),
                color = Color(0xFF10B981)
            )
        }
        error?.let {
            Text(
                text = it,
                color = Color(0xFFFCD34D),
                fontSize = 11.sp,
                modifier = Modifier.fillMaxWidth().padding(horizontal = 12.dp, vertical = 6.dp)
            )
        }

        AndroidView(
            factory = { webView },
            modifier = Modifier.fillMaxSize()
        )
    }
}
