import { useState } from 'react';
import axios from 'axios';

function App() {
  const [message, setMessage] = useState('');
  const [chat, setChat] = useState([]);
  const [sending, setSending] = useState(false);

  const sendMessage = async () => {
    if (!message.trim() || sending) return;

    const updatedChat = [...chat, { role: 'user', content: message }];
    setChat(updatedChat);
    setMessage('');
    setSending(true);

    try {
      const res = await axios.post('/api/chat', { messages: updatedChat });
      setChat([...updatedChat, { role: 'assistant', content: res.data.reply }]);
    } catch (err) {
      console.error(err);
      setChat([...updatedChat, { role: 'assistant', content: '[COS-AI backend unreachable]' }]);
    } finally {
      setSending(false);
    }
  };

  return (
    <div style={{ padding: 20, fontFamily: 'sans-serif', maxWidth: 760, margin: '0 auto' }}>
      <h1>COS-AI Chatbot</h1>

      <div
        style={{
          border: '1px solid #444',
          padding: 10,
          height: 300,
          overflowY: 'auto',
          marginBottom: 20,
        }}
      >
        {chat.length === 0 && <div style={{ color: '#888' }}>Ask COS-AI about the Legion COS stack…</div>}
        {chat.map((msg, index) => (
          <div key={index} style={{ marginBottom: 10 }}>
            <strong>{msg.role}:</strong> {msg.content}
          </div>
        ))}
      </div>

      <input
        value={message}
        onChange={(e) => setMessage(e.target.value)}
        onKeyDown={(e) => {
          if (e.key === 'Enter') sendMessage();
        }}
        placeholder="Ask COS-AI..."
        style={{ width: '70%', padding: 10 }}
      />

      <button onClick={sendMessage} disabled={sending} style={{ padding: 10, marginLeft: 10 }}>
        {sending ? 'Sending…' : 'Send'}
      </button>
    </div>
  );
}

export default App;
