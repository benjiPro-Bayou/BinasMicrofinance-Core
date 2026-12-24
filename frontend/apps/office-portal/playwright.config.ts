import { defineConfig } from '@playwright/test';

// Tests the finished build, the same that goes to the servers.
export default defineConfig({
  testDir: 'tests',
  fullyParallel: true,
  forbidOnly: !!process.env.CI,
  reporter: 'list',
  use: {
    baseURL: 'http://127.0.0.1:3100', trace: 'retain-on-failure',
    launchOptions: { executablePath: process.env.CHROMIUM_PATH }, // set it to use a browser that is there already
  },
  webServer: {
    command: 'npm run start', url: 'http://127.0.0.1:3100/office/health', reuseExistingServer: !process.env.CI,
    env: { BINAS_ENVIRONMENT: 'test' },
  },
  projects: [
    { name: 'computer', use: { viewport: { width: 1440, height: 900 } } },
    { name: 'phone', use: { viewport: { width: 390, height: 844 }, hasTouch: true, isMobile: true } },
  ],
});
