import { defineConfig } from '@playwright/test';

// The browser tests of all staff portals, each in the folder "tests" of its app.
// They run on the finished build, the same that goes to the servers, with the
// real core on a real database, started by a Go test. The first test of each
// size signs in through the screens, and the others go on with it.
const own = !process.env.CI; // on a computer, use what runs already
const sizes = [
  { name: 'computer', use: { viewport: { width: 1440, height: 900 } } },
  { name: 'phone', use: { viewport: { width: 390, height: 844 }, hasTouch: true, isMobile: true } },
];
export default defineConfig({
  testDir: '.',
  fullyParallel: true,
  forbidOnly: !!process.env.CI,
  reporter: 'list',
  use: {
    baseURL: 'http://127.0.0.1:3101', trace: 'retain-on-failure',
    launchOptions: { executablePath: process.env.CHROMIUM_PATH }, // set it to use a browser that is there already
  },
  webServer: [
    { command: 'npm run start -w @binas/office-portal', url: 'http://127.0.0.1:3100/office/health', reuseExistingServer: own, env: { BINAS_ENVIRONMENT: 'test' } },
    { command: 'npm run start -w @binas/branch-portal', url: 'http://127.0.0.1:3103/branch/health', reuseExistingServer: own, env: { BINAS_ENVIRONMENT: 'test' } },
    { command: 'npm run start -w @binas/online-portal', url: 'http://127.0.0.1:3106/online/health', reuseExistingServer: own, env: { BINAS_ENVIRONMENT: 'test' } },
    {
      command: 'go test ./core/internal/app -run "^TestScreens$" -count=1 -timeout 0', cwd: '../backend', url: 'http://127.0.0.1:3102/v1/system',
      reuseExistingServer: own, timeout: 300_000, env: { SCREENS_LISTEN: '127.0.0.1:3102', SCREENS_CLIENT: '127.0.0.1:3104' }, gracefulShutdown: { signal: 'SIGTERM', timeout: 5_000 },
    },
    { command: 'node tests/phone.mjs', url: 'http://127.0.0.1:3105/', reuseExistingServer: own },
    { command: 'node tests/entry.mjs', url: 'http://127.0.0.1:3101/office/health', reuseExistingServer: own },
  ],
  projects: [...sizes.flatMap(({ name, use }) => [
    { name: `${name} sign in`, testMatch: 'tests/sign-in.setup.ts', use },
    { name, testMatch: 'apps/{office,branch}-portal/tests/*.spec.ts', use: { ...use, storageState: `test-results/${name}.json` }, dependencies: [`${name} sign in`] },
  ]),
  // What clients use: the app, with a browser in place of a phone, and online banking. And the app of the field officers. The page that the tests get is the one of the staff.
  { name: 'app', testMatch: 'apps/{client-app,field-app,online-portal}/tests/*.spec.ts', use: { ...sizes[0]!.use, storageState: 'test-results/computer.json' }, dependencies: ['computer sign in'] }],
});
