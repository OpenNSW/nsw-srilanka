/// <reference types="vitest/config" />
import { defineConfig } from 'vite'
import react from '@vitejs/plugin-react'
import tailwindcss from '@tailwindcss/vite'
import { resolve } from 'node:path'

// https://vite.dev/config/
export default defineConfig({
  plugins: [react(), tailwindcss()],
  resolve: {
    alias: {
      '@': resolve(import.meta.dirname, 'src'),
    },
    // One copy of React, shared with the workspace packages this app compiles.
    dedupe: ['react', 'react-dom'],
  },
  // Tests sit beside the code they cover as *.test.ts(x) and import from
  // 'vitest' explicitly, so no globals are configured.
  test: {
    environment: 'jsdom',
    include: ['src/**/*.test.{ts,tsx}'],
    setupFiles: ['src/test/setup.ts'],
    // Count every source file, not just the ones a test imports, so an untested
    // file shows as 0% instead of being left out.
    coverage: {
      // Vitest skips the report when a test fails; keep it so a failing run still has coverage.
      reportOnFailure: true,
      include: ['src/**/*.{ts,tsx}'],
      exclude: ['src/**/*.test.{ts,tsx}', 'src/test/**'],
    },
  },
})
