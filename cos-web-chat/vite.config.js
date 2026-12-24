import { defineConfig } from 'vite';
import react from '@vitejs/plugin-react';

// The chat UI proxies /api to the Express backend (cos-chat-backend).
export default defineConfig({
  plugins: [react()],
  server: {
    host: '0.0.0.0',
    port: 5173,
    proxy: {
      '/api': {
        target: process.env.COS_CHAT_BACKEND || 'http://localhost:4000',
        changeOrigin: true,
      },
    },
  },
});
