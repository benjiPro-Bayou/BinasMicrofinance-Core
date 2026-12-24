import { defineConfig } from '@playwright/test';

// Tests the finished build, the same that goes to the servers. The core is the
// real one on a real database, started by a Go test. The first
// test of each size signs in through the screens, and the others go on with it.
const own = !process.env.CI; // on a computer, use what runs already
const sizes = [
  { name: 'computer', use: { viewport: { width: 1440, height: 900 } } },
  { name: 'phone', use: { viewport: { width: 390, height: 844 }, hasTouch: true, isMobile: true } },
];
export default defineConfig({
  testDir: 'tests',
  fullyParallel: true,
  forbidOnly: !!process.env.CI,
  reporter: 'list',
  use: {
    baseURL: 'http://127.0.0.1:3101', trace: 'retain-on-failure',
    launchOptions: { executablePath: process.env.CHROMIUM_PATH }, // set it to use a browser that is there already
  },
  webServer: [
    { command: 'npm run start', url: 'http://127.0.0.1:3100/office/health', reuseExistingServer: own, env: { BINAS_ENVIRONMENT: 'test' } },
    {
      command: 'go test ./core/internal/app -run "^TestScreens$" -count=1 -timeout 0', cwd: '../../../backend', url: 'http://127.0.0.1:3102/v1/system',
      reuseExistingServer: own, timeout: 300_000, env: { SCREENS_LISTEN: '127.0.0.1:3102' }, gracefulShutdown: { signal: 'SIGTERM', timeout: 5_000 },
    },
    { command: 'node tests/entry.mjs', url: 'http://127.0.0.1:3101/office/health', reuseExistingServer: own },
  ],
  projects: sizes.flatMap(({ name, use }) => [
    { name: `${name} sign in`, testMatch: 'sign-in.setup.ts', use },
    { name, use: { ...use, storageState: `test-results/${name}.json` }, dependencies: [`${name} sign in`] },
  ]),
});
