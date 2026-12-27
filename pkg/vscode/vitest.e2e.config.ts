import { defineConfig } from 'vitest/config';
import { fileURLToPath } from 'node:url';

export default defineConfig({
  resolve: {
    alias: {
      vscode: fileURLToPath(new URL('./test/fixtures/vscode.ts', import.meta.url)),
    },
  },
  test: {
    include: ['test/e2e/**/*.test.ts'],
    environment: 'node',
    reporters: 'default',
    testTimeout: 90000,
    hookTimeout: 90000,
  },
});
