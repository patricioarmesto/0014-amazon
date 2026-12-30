import { defineConfig } from 'vite'
import react from '@vitejs/plugin-react'

// En `npm run dev` hacemos de nginx contra un backend local en :8080.
const backend = 'http://localhost:8080'

export default defineConfig({
  plugins: [react()],
  server: { proxy: { '/products': backend, '/offers': backend, '/cart': backend, '/checkout': backend, '/orders': backend, '/api': backend } },
})
