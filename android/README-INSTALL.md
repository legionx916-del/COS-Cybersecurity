# ISI Launcher 1.0 — install and first run

A real Android home screen with the ISI buddy floating above it. Built and signed as an APK here:
`isi-launcher.apk` (package `com.isi.launcher`, minSdk 26, targetSdk 34).

## Install

1. Copy `isi-launcher.apk` to the phone.
2. Tap it. Android will ask to allow install from this source — allow it for the file manager or
   browser you opened it from.
3. Open **ISI** from the app drawer.

## First run (three taps)

1. **Make it the launcher.** Press Home, or tap `Default launcher` at the bottom of the ISI screen and
   choose **ISI** → *Always*. From then on Home returns to ISI.
2. **Allow the bubble.** Tap `Allow bubble` (built into the chip row). Android opens *Display over
   other apps* — switch ISI on. Return to ISI; the bubble appears and the chip reads `Bubble on`.
3. **Start the server.** In Termux, from the project folder:

   ```
   ./scripts/termux-start.sh
   ```

   Then tap the bubble (or `Open ISI`). The panel loads the Trinity chat, the launcher grid and the
   kernel console from this phone.

If the panel says the server is not answering, it is telling the truth: run the script and press
`Retry`. Nothing is fetched from the internet at any point.

## What the home screen does

- Every installed app, alphabetically, with its real icon.
- Search field filtering as you type.
- `AI only` chip: filters to anything whose name or package looks like an AI tool (AI, GPT, LLM,
  Ollama, Claude, Gemini, Perplexity, Copilot, Qwen, DeepSeek, Grok, Termux, Jan, Llama, Mistral,
  Whisper, Comfy, OpenAI, Hugging Face, Poe, LM Studio, LocalAI).
- Tap to launch, long-press for **Open** / **App info**.
- Clock, and `Default launcher` shortcut to Android's home settings.

## What the bubble does

- Floats over the launcher and every other app, draggable anywhere.
- Position is remembered across restarts.
- Tap opens the ISI panel: Trinity chat, launcher catalog, kernel console, accounts.
- Runs as a foreground service so Android does not kill it; the notification keeps it honest.
- `Bubble off` stops it; `Bubble on` starts it again.

## Permissions, and why each exists

| Permission | Reason |
| --- | --- |
| `SYSTEM_ALERT_WINDOW` | draw the bubble over other apps |
| `QUERY_ALL_PACKAGES` | list every app for the launcher grid |
| `FOREGROUND_SERVICE` + `FOREGROUND_SERVICE_SPECIAL_USE` | keep the bubble alive without being killed |
| `POST_NOTIFICATIONS` | show the "ISI is floating" notification |
| `INTERNET` | load `http://127.0.0.1:3000` from this phone |

Cleartext HTTP is allowed **only** for `127.0.0.1`, `localhost` and `10.0.2.2` through
`res/xml/network_security_config.xml`. Every other host must be HTTPS.

## Changing the address

`URL` in the ISI panel top bar. Default is `http://127.0.0.1:3000`. If you run the server on a laptop
and reach it over Wi-Fi, put that machine's LAN address here — the phone will then need that address,
not loopback.

## Rebuilding from source

Source lives in this folder. With JDK 17 and Android SDK build-tools 34:

```
JAVA_HOME=$HOME/.local/jdk17 ANDROID_HOME=$HOME/android-sdk ./build.sh
```

`build.sh` runs aapt2 → javac → d8 → zipalign → apksigner and writes `isi-launcher.apk`. No Gradle, no
AndroidX, no dependency downloads. `keystore.jks` is the local signing key (password `isi-launcher`);
it is fine for sideloading and is **not** a Play Store key — generate your own before publishing.

## Limits, stated plainly

- Built to a launcher: app grid, search, launch, long-press actions. **Not** built: widgets,
  wallpaper picker, folders, dock, icon packs, per-app shortcuts.
- The bubble and the panel are Android code; the panel's content is the existing web app, so the
  Trinity chat needs the local server running. No server, no chat — the fallback screen says so.
- The APK was compiled and verified here (v2 + v3 signatures, HOME intent, overlay service, dex
  contents) but **not installed on a physical device** in this environment. First-run behaviour on
  Android 14/15 is the one thing still to confirm by installing it.

## Version 1.1

The panel bar now carries a **Tesseract** button beside **Reload** and **URL**. It loads
`<your configured address>/tesseract`, which is the live Legion tesseract: the four sandbox faces,
the gray shared bus, and a pulse for every real crossing. That page talks to the Python sandbox
runtime on port 8000 of whichever machine serves the app, so run it alongside the Next.js server:

```
python -m legion_runtime
```

The APK itself is still the launcher, the overlay bubble and the panel shell. The tesseract, the
kernel console and the Trinity chat are served by the app the panel points at.
