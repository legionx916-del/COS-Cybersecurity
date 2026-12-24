import AILauncher from '@/components/AILauncher';

export const metadata = {
  title: 'ISI · AI launcher',
  description:
    'One door to every AI ecosystem on this device: local engines detected automatically, and every runtime, platform and assistant one click away.',
};

export default function LauncherPage() {
  return (
    <main className="shell">
      <p className="eyebrow">ISI · launcher · local-first · no keys</p>
      <h1 className="hero-title">
        Every AI you run. <em>One door.</em>
      </h1>
      <p className="lede">
        ISI is the buddy in the corner: tap it anywhere and it answers through whichever inference engine is
        already running on this device — Ollama, LM Studio, llama.cpp, Jan, vLLM, ComfyUI. No key, no
        account, no cloud. Everything else is here too: the agent ecosystems, the runtimes, the interfaces,
        the platforms and the assistants, plus anything you add yourself after installing it.
      </p>

      <AILauncher />
    </main>
  );
}
