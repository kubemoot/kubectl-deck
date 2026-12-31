// Opens the address the demo BROWSER script recorded, in Playwright's own Chromium, and saves a screenshot.
// Usage: node capture.mjs headlamp <url-file> <token-file> <out.png>
//        node capture.mjs grafana <url-file> <out.png>
//        node capture.mjs settings <url-file> <out.png>
import { readFileSync } from 'node:fs';
import { chromium } from 'playwright';

const [mode, ...args] = process.argv.slice(2);
const viewport = { width: 1250, height: 533 };

async function headlamp(page, url, token) {
  await page.goto(url, { waitUntil: 'networkidle', timeout: 60000 });
  await page.waitForTimeout(3000);
  // Headlamp asks for a service account token when it has no other login. deck copies a token to the clipboard when it
  // knows where one is kept; the demo stands in for the paste.
  const field = page.locator('input[type="password"], textarea, input[id*="token" i]').first();
  try {
    await field.waitFor({ timeout: 10000 });
    await field.fill(token);
    await page.getByRole('button', { name: /authenticate/i }).click({ timeout: 10000 });
    await page.waitForLoadState('networkidle');
    await page.waitForTimeout(3000);
  } catch (err) {
    // The sign-in form is a convenience. The page is shown as it is when the form is not found.
    console.error('capture: sign-in skipped:', err.message.split('\n')[0]);
  }
}

// grafana opens the provisioned dashboard on the address deck opened; the demo cluster's Grafana lets a viewer in, so
// the page is the dashboard and not the login.
async function grafana(page, url) {
  const dashboard = new URL('/d/deck-demo/cluster-overview', url);
  dashboard.search = 'orgId=1&kiosk';
  await page.goto(dashboard.toString(), { waitUntil: 'networkidle', timeout: 60000 });
  try {
    await page.getByText('Requests per second').first().waitFor({ timeout: 30000 });
  } catch (err) {
    // Keep what the page showed, so a failed run says why.
    await page.screenshot({ path: 'grafana-failed.png' });
    throw err;
  }
  await page.waitForTimeout(5000);
}

// settings opens deck's settings page on its one-time address and shows one entry of the person's own, cut to the
// height of what the page holds.
async function settings(page, url, out) {
  await page.goto(url, { waitUntil: 'load', timeout: 60000 });
  await page.goto(new URL('../entries?item=Runbooks', url).toString(), { waitUntil: 'load' });
  await page.locator('input[name="name"]').first().waitFor({ timeout: 30000 });
  const height = await page.evaluate(() => Math.ceil(document.body.getBoundingClientRect().height));
  await page.screenshot({ path: out, clip: { x: 0, y: 0, width: viewport.width, height: Math.min(height, 980) } });
}

const browser = await chromium.launch();
try {
  const settingsShot = mode === 'settings';
  const page = await browser.newPage({
    viewport: settingsShot ? { width: viewport.width, height: 980 } : viewport,
    deviceScaleFactor: settingsShot ? 2 : 1,
    colorScheme: 'dark',
  });
  if (mode === 'headlamp') {
    const [urlFile, tokenFile, out] = args;
    await headlamp(page, readFileSync(urlFile, 'utf8').trim(), readFileSync(tokenFile, 'utf8').trim());
    await page.screenshot({ path: out });
  } else if (mode === 'grafana') {
    const [urlFile, out] = args;
    await grafana(page, readFileSync(urlFile, 'utf8').trim());
    await page.screenshot({ path: out });
  } else if (mode === 'settings') {
    const [urlFile, out] = args;
    await settings(page, readFileSync(urlFile, 'utf8').trim(), out);
  } else {
    throw new Error(`capture: unknown mode ${mode}`);
  }
} finally {
  await browser.close();
}
