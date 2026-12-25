import { defineConfig } from 'vite'
import react from '@vitejs/plugin-react'

// The bundle is embedded into the Go binary via internal/web/dist, so the
// build writes outside this directory on purpose. No CDN or external asset:
// the page must work fully offline.
export default defineConfig({
  plugins: [react()],
  build: {
    outDir: '../internal/web/dist',
    emptyOutDir: true,
  },
})
