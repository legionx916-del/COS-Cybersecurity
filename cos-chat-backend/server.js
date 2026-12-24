import express from 'express';
import cors from 'cors';
import dotenv from 'dotenv';

dotenv.config();

const app = express();
app.use(cors());
app.use(express.json({ limit: '64kb' }));

const PORT = process.env.PORT || 4000;
const ISI_URL = (process.env.ISI_URL || '').replace(/\/$/, '');
const COS_RUNTIME_URL = (process.env.COS_RUNTIME_URL || '').replace(/\/$/, '');
const BUSINESS = process.env.BUSINESS_PROFILE || 'default';

const SYSTEM_PROMPT =
  'You are COS-AI for COS-Cybersecurity. Respond professionally, persuasively, and with ISI brain-connection concepts.';

const PLACEHOLDER_REPLY =
  'COS-AI backend online. Replace this with OpenAI, Groq, Anthropic, or local model integration.';

app.get('/api/health', (_req, res) => {
  res.json({
    status: 'ONLINE',
    isi_configured: Boolean(ISI_URL),
    cognition_runtime_configured: Boolean(COS_RUNTIME_URL),
  });
});

// Governed cognition route: { mode, input } -> ISI kernel -> response.
app.post('/api/cos', async (req, res) => {
  if (!COS_RUNTIME_URL) {
    return res.status(503).json({
      error: 'COS_RUNTIME_URL is not configured — start cos-runtime and set it in .env',
    });
  }

  const { mode, input, target, constraints } = req.body || {};
  if (!mode) {
    return res.status(400).json({ error: 'mode is required' });
  }

  try {
    const upstream = await fetch(`${COS_RUNTIME_URL}/api/cos`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({
        mode,
        input: input ?? (target || constraints ? { target, constraints } : {}),
      }),
    });

    const data = await upstream.json().catch(() => ({}));
    return res.status(upstream.status).json(data);
  } catch (err) {
    return res.status(503).json({ error: `COS cognition runtime unreachable: ${err.message}` });
  }
});

app.post('/api/chat', async (req, res) => {
  const { messages } = req.body || {};

  const fullMessages = [
    { role: 'system', content: SYSTEM_PROMPT },
    ...(Array.isArray(messages) ? messages : []),
  ];

  console.log('COS-AI received:', fullMessages.length, 'messages');
  console.log('COS-AI received:', fullMessages);

  const lastUser = [...fullMessages].reverse().find((m) => m && m.role === 'user');

  if (ISI_URL && lastUser) {
    try {
      const upstream = await fetch(`${ISI_URL}/chat`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ message: String(lastUser.content ?? ''), business: BUSINESS }),
      });

      if (upstream.ok) {
        const data = await upstream.json();
        return res.json({ reply: data.reply ?? PLACEHOLDER_REPLY, source: 'isi' });
      }
      console.warn('ISI gateway returned', upstream.status);
    } catch (err) {
      console.warn('ISI gateway unreachable:', err.message);
    }
  }

  res.json({ reply: PLACEHOLDER_REPLY, source: 'placeholder' });
});

app.listen(PORT, () => console.log('COS backend running on port ' + PORT));
