import { defineConfig } from '@playwright/test'
import { existsSync } from 'node:fs'

const mac = '/Applications/Google Chrome.app/Contents/MacOS/Google Chrome'
const executablePath = process.env.ZH_CHROME || (existsSync(mac) ? mac : undefined)
const baseURL = process.env.ZH_TEST_URL || 'http://127.0.0.1:8714'
if (
  !/^http:\/\/127\.0\.0\.1:(8711|8714)$/.test(baseURL) &&
  !(process.env.ZH_TEST_SANDBOX === '1' && baseURL === 'http://127.0.0.1:8719')
)
  throw Error('UI tests require a loopback demo instance')
export default defineConfig({
  testDir: 'tests/e2e',
  timeout: 60000,
  workers: 1,
  fullyParallel: false,
  reporter: 'list',
  use: {
    baseURL,
    viewport: { width: 1440, height: 960 },
    locale: 'zh-CN',
    timezoneId: 'Asia/Shanghai',
    colorScheme: 'light',
    reducedMotion: 'reduce',
    trace: 'retain-on-failure',
    screenshot: 'only-on-failure',
    launchOptions: {
      executablePath,
      args: ['--disable-background-networking', '--disable-component-update', '--disable-sync'],
    },
  },
  expect: { timeout: 15000 },
})
