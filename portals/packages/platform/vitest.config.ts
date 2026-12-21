import { defineConfig } from 'vitest/config'

// Tests sit beside the code they cover as *.test.ts(x) and import from
// 'vitest' explicitly, so no globals are configured. The environment and the
// setup file match trader-app's, so a test runs the same in either place.
export default defineConfig({
  test: {
    environment: 'jsdom',
    include: ['src/**/*.test.{ts,tsx}'],
    setupFiles: ['src/test/setup.ts'],
  },
})
