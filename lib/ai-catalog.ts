/**
 * The AI catalog the launcher is built from.
 *
 * Everything here is reachable without an ISI key: local engines run on loopback, web services open
 * in the browser under the user's own session. The catalog is data, so adding a newly released
 * ecosystem is one entry, and the launcher also accepts whatever the user installs later.
 */

export type CatalogCategory = 'ecosystem' | 'runtime' | 'interface' | 'platform' | 'website';

export interface CatalogEntry {
  id: string;
  name: string;
  category: CatalogCategory;
  url: string;
  docs?: string;
  note: string;
  api?: string;
}

export const CATEGORIES: { id: CatalogCategory; label: string; blurb: string }[] = [
  { id: 'ecosystem', label: 'Agent ecosystems', blurb: 'Frameworks ISI can hand work to: crews, negotiations, swarms.' },
  { id: 'runtime', label: 'Local runtimes', blurb: 'Inference and generation engines that run on this device.' },
  { id: 'interface', label: 'Interfaces', blurb: 'Front ends and editors that talk to models.' },
  { id: 'platform', label: 'Platforms', blurb: 'Hosted compute, models and datasets.' },
  { id: 'website', label: 'Web assistants', blurb: 'Browser assistants, opened under your own account.' },
];

export const CATALOG: CatalogEntry[] = [
  // Agent ecosystems
  {
    id: 'crewai',
    name: 'CrewAI',
    category: 'ecosystem',
    url: 'https://www.crewai.com',
    docs: 'https://docs.crewai.com',
    note: 'Role-based agent crews. ISI uses the crew pattern for work requests.',
  },
  {
    id: 'autogen',
    name: 'AutoGen',
    category: 'ecosystem',
    url: 'https://microsoft.github.io/autogen',
    docs: 'https://microsoft.github.io/autogen/stable',
    note: 'Multi-agent negotiation. ISI uses it when proposals disagree.',
  },
  {
    id: 'openai-agents',
    name: 'OpenAI Agents SDK (Swarm)',
    category: 'ecosystem',
    url: 'https://openai.github.io/openai-agents-python',
    docs: 'https://github.com/openai/swarm',
    note: 'Handoff-style agent swarms. ISI uses the swarm pattern for comparative questions.',
  },
  {
    id: 'langgraph',
    name: 'LangGraph',
    category: 'ecosystem',
    url: 'https://langchain.com/langgraph',
    docs: 'https://langchain-ai.github.io/langgraph',
    note: 'Stateful agent graphs with explicit edges — a natural fit for kernel-gated flows.',
  },
  {
    id: 'llamaindex',
    name: 'LlamaIndex',
    category: 'ecosystem',
    url: 'https://www.llamaindex.ai',
    docs: 'https://docs.llamaindex.ai',
    note: 'Retrieval and document agents over your own corpus.',
  },
  {
    id: 'semantic-kernel',
    name: 'Semantic Kernel',
    category: 'ecosystem',
    url: 'https://learn.microsoft.com/semantic-kernel',
    note: 'Microsoft agent and plugin runtime for .NET, Python and Java.',
  },
  {
    id: 'pydantic-ai',
    name: 'Pydantic AI',
    category: 'ecosystem',
    url: 'https://ai.pydantic.dev',
    note: 'Typed agent outputs — useful when the kernel needs structured proposals.',
  },
  {
    id: 'dspy',
    name: 'DSPy',
    category: 'ecosystem',
    url: 'https://dspy.ai',
    note: 'Programmatic prompt optimisation instead of hand-written prompts.',
  },
  {
    id: 'smolagents',
    name: 'smolagents',
    category: 'ecosystem',
    url: 'https://huggingface.co/docs/smolagents',
    note: 'Minimal code-writing agents; small enough for phone-class hardware.',
  },
  {
    id: 'haystack',
    name: 'Haystack',
    category: 'ecosystem',
    url: 'https://haystack.deepset.ai',
    note: 'Pipeline framework for search and question answering.',
  },

  // Local runtimes
  {
    id: 'ollama',
    name: 'Ollama',
    category: 'runtime',
    url: 'https://ollama.com',
    docs: 'https://github.com/ollama/ollama/blob/main/docs/api.md',
    note: 'One command per model, OpenAI-compatible on port 11434. ISI probes it automatically.',
    api: 'http://127.0.0.1:11434',
  },
  {
    id: 'lmstudio',
    name: 'LM Studio',
    category: 'runtime',
    url: 'https://lmstudio.ai',
    note: 'Desktop model host; start its local server to expose port 1234.',
    api: 'http://127.0.0.1:1234',
  },
  {
    id: 'jan',
    name: 'Jan',
    category: 'runtime',
    url: 'https://jan.ai',
    note: 'Offline assistant for desktop and Android; can serve an OpenAI-compatible API.',
    api: 'http://127.0.0.1:1337',
  },
  {
    id: 'llamacpp',
    name: 'llama.cpp',
    category: 'runtime',
    url: 'https://github.com/ggml-org/llama.cpp',
    note: 'GGUF inference with a built-in server on port 8080. Works in Termux.',
    api: 'http://127.0.0.1:8080',
  },
  {
    id: 'vllm',
    name: 'vLLM',
    category: 'runtime',
    url: 'https://docs.vllm.ai',
    note: 'High-throughput GPU serving on port 8000.',
    api: 'http://127.0.0.1:8000',
  },
  {
    id: 'localai',
    name: 'LocalAI',
    category: 'runtime',
    url: 'https://localai.io',
    note: 'Drop-in local OpenAI replacement, including speech and images.',
    api: 'http://127.0.0.1:8080',
  },
  {
    id: 'koboldcpp',
    name: 'KoboldCpp',
    category: 'runtime',
    url: 'https://github.com/LostRuins/koboldcpp',
    note: 'Single binary GGUF runner that behaves well on Android and low RAM.',
    api: 'http://127.0.0.1:5001',
  },
  {
    id: 'gpt4all',
    name: 'GPT4All',
    category: 'runtime',
    url: 'https://www.nomic.ai/gpt4all',
    note: 'Local chat and document Q&A with small quantised models.',
  },
  {
    id: 'msty',
    name: 'Msty',
    category: 'runtime',
    url: 'https://msty.app',
    note: 'Desktop front end that can bundle local and remote models side by side.',
  },
  {
    id: 'textgen',
    name: 'Text generation web UI',
    category: 'runtime',
    url: 'https://github.com/oobabooga/text-generation-webui',
    note: 'oobabooga server on port 5000 in OpenAI-compatible mode.',
    api: 'http://127.0.0.1:5000',
  },
  {
    id: 'comfyui',
    name: 'ComfyUI',
    category: 'runtime',
    url: 'https://www.comfy.org',
    note: 'Node-based image and video generation on port 8188.',
    api: 'http://127.0.0.1:8188',
  },
  {
    id: 'a1111',
    name: 'Stable Diffusion web UI',
    category: 'runtime',
    url: 'https://github.com/AUTOMATIC1111/stable-diffusion-webui',
    note: 'Automatic1111 image generation with an HTTP API on port 7860.',
    api: 'http://127.0.0.1:7860',
  },

  // Interfaces
  {
    id: 'openwebui',
    name: 'Open WebUI',
    category: 'interface',
    url: 'https://openwebui.com',
    note: 'Self-hosted chat over Ollama or any OpenAI-compatible endpoint.',
    api: 'http://127.0.0.1:3001',
  },
  {
    id: 'anythingllm',
    name: 'AnythingLLM',
    category: 'interface',
    url: 'https://anythingllm.com',
    note: 'Workspace chat over your own documents, local or hosted models.',
  },
  {
    id: 'librechat',
    name: 'LibreChat',
    category: 'interface',
    url: 'https://www.librechat.ai',
    note: 'Multi-provider chat UI you can run yourself.',
  },
  {
    id: 'sillytavern',
    name: 'SillyTavern',
    category: 'interface',
    url: 'https://docs.sillytavern.app',
    note: 'Front end for local models with character and prompt control.',
  },
  {
    id: 'continue',
    name: 'Continue',
    category: 'interface',
    url: 'https://continue.dev',
    note: 'IDE assistant that can point at a local model server.',
  },
  {
    id: 'aider',
    name: 'Aider',
    category: 'interface',
    url: 'https://aider.chat',
    note: 'Terminal pair programmer; runs in Termux against a local endpoint.',
  },
  {
    id: 'openhands',
    name: 'OpenHands',
    category: 'interface',
    url: 'https://www.all-hands.dev',
    note: 'Agentic coding environment, self-hostable.',
  },
  {
    id: 'termux',
    name: 'Termux',
    category: 'interface',
    url: 'https://termux.dev',
    docs: 'https://wiki.termux.com/wiki/Main_Page',
    note: 'The Android terminal ISI runs in. No root, no key, no cloud.',
  },

  // Platforms
  {
    id: 'huggingface',
    name: 'Hugging Face',
    category: 'platform',
    url: 'https://huggingface.co',
    note: 'Model and dataset hub; many models run locally after download.',
  },
  {
    id: 'replicate',
    name: 'Replicate',
    category: 'platform',
    url: 'https://replicate.com',
    note: 'Hosted model runs when a local box is not enough.',
  },
  {
    id: 'together',
    name: 'Together AI',
    category: 'platform',
    url: 'https://www.together.ai',
    note: 'Hosted open-weight inference.',
  },
  {
    id: 'groq',
    name: 'Groq',
    category: 'platform',
    url: 'https://groq.com',
    note: 'Low-latency hosted inference; optional, ISI does not require it.',
  },
  {
    id: 'openrouter',
    name: 'OpenRouter',
    category: 'platform',
    url: 'https://openrouter.ai',
    note: 'One endpoint over many hosted models; optional.',
  },
  {
    id: 'fireworks',
    name: 'Fireworks AI',
    category: 'platform',
    url: 'https://fireworks.ai',
    note: 'Hosted serving with fine-tuning.',
  },
  {
    id: 'nvidia-nim',
    name: 'NVIDIA NIM',
    category: 'platform',
    url: 'https://build.nvidia.com',
    note: 'Containerised inference microservices; align with the GPU request.',
  },
  {
    id: 'mistral',
    name: 'Mistral',
    category: 'platform',
    url: 'https://mistral.ai',
    note: 'Open-weight models plus a hosted API.',
  },
  {
    id: 'google-ai-studio',
    name: 'Google AI Studio',
    category: 'platform',
    url: 'https://aistudio.google.com',
    note: 'Gemini models and prototyping.',
  },
  {
    id: 'kaggle',
    name: 'Kaggle',
    category: 'platform',
    url: 'https://www.kaggle.com',
    note: 'Free GPU notebooks for evaluation runs.',
  },
  {
    id: 'modal',
    name: 'Modal',
    category: 'platform',
    url: 'https://modal.com',
    note: 'Serverless GPU for batch jobs.',
  },

  // Web assistants
  {
    id: 'chatgpt',
    name: 'ChatGPT',
    category: 'website',
    url: 'https://chatgpt.com',
    note: 'Opens in your browser under your own session.',
  },
  {
    id: 'claude',
    name: 'Claude',
    category: 'website',
    url: 'https://claude.ai',
    note: 'Opens in your browser under your own session.',
  },
  {
    id: 'gemini',
    name: 'Gemini',
    category: 'website',
    url: 'https://gemini.google.com',
    note: 'Opens in your browser under your own session.',
  },
  {
    id: 'perplexity',
    name: 'Perplexity',
    category: 'website',
    url: 'https://www.perplexity.ai',
    note: 'Answer engine with citations; useful for account research.',
  },
  {
    id: 'copilot',
    name: 'Microsoft Copilot',
    category: 'website',
    url: 'https://copilot.microsoft.com',
    note: 'Opens in your browser under your own session.',
  },
  {
    id: 'poe',
    name: 'Poe',
    category: 'website',
    url: 'https://poe.com',
    note: 'Several hosted models behind one interface.',
  },
  {
    id: 'lechat',
    name: 'Le Chat',
    category: 'website',
    url: 'https://chat.mistral.ai',
    note: 'Mistral’s assistant.',
  },
  {
    id: 'deepseek',
    name: 'DeepSeek',
    category: 'website',
    url: 'https://chat.deepseek.com',
    note: 'Reasoning-focused assistant; open weights also run locally.',
  },
  {
    id: 'qwen',
    name: 'Qwen Chat',
    category: 'website',
    url: 'https://chat.qwen.ai',
    note: 'Alibaba’s assistant; Qwen weights run locally through Ollama.',
  },
  {
    id: 'grok',
    name: 'Grok',
    category: 'website',
    url: 'https://grok.com',
    note: 'Opens in your browser under your own session.',
  },
];

export function entriesByCategory(category: CatalogCategory): CatalogEntry[] {
  return CATALOG.filter((entry) => entry.category === category);
}
