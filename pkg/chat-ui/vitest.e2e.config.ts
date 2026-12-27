import { defineConfig } from 'vitest/config';

export default defineConfig({
  test: {
    environment: 'jsdom',
    include: ['src/e2e/**/*.test.{ts,tsx}'],
  },
});
