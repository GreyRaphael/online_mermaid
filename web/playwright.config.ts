import { defineConfig, devices } from '@playwright/test'

const e2ePasswordHash = '$2a$10$nhamRH6YaWi.iZqsUyClTe0qojBYuYwKYn.ddkahrplgls7KLwA5a'

export default defineConfig({
  testDir: './e2e',
  fullyParallel: false,
  retries: 0,
  reporter: [['list']],
  use: {
    baseURL: 'http://127.0.0.1:18850',
    trace: 'retain-on-failure',
    screenshot: 'only-on-failure',
  },
  webServer: {
    command: `../bin/online-mermaid --addr 127.0.0.1:18850 --db-path ../scratch/e2e-test.db --password-hash '${e2ePasswordHash}'`,
    url: 'http://127.0.0.1:18850/api/auth/session',
    reuseExistingServer: false,
    timeout: 30_000,
  },
  projects: [
    {
      name: 'desktop-chromium',
      use: {
        ...devices['Desktop Chrome'],
        viewport: { width: 1440, height: 900 },
      },
    },
    {
      name: 'mobile-chromium',
      use: {
        ...devices['Pixel 7'],
        viewport: { width: 390, height: 844 },
      },
    },
  ],
})
