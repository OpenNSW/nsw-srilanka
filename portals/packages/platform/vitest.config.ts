import { defineConfig } from 'vitest/config'

// Tests sit beside the code they cover as *.test.ts(x) and import from
// 'vitest' explicitly, so no globals are configured. The environment and the
// setup file match trader-app's, so a test runs the same in either place.
export default defineConfig({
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
