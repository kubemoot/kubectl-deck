// Opens the address the demo BROWSER script recorded, in Playwright's own Chromium, and saves a screenshot.
// Usage: node capture.mjs headlamp <url-file> <token-file> <out.png>
//        node capture.mjs grafana <url-file> <out.png>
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

const browser = await chromium.launch();
try {
  const page = await browser.newPage({ viewport, colorScheme: 'dark' });
  if (mode === 'headlamp') {
    const [urlFile, tokenFile, out] = args;
    await headlamp(page, readFileSync(urlFile, 'utf8').trim(), readFileSync(tokenFile, 'utf8').trim());
    await page.screenshot({ path: out });
  } else if (mode === 'grafana') {
    const [urlFile, out] = args;
    await grafana(page, readFileSync(urlFile, 'utf8').trim());
    await page.screenshot({ path: out });
  } else {
    throw new Error(`capture: unknown mode ${mode}`);
  }
} finally {
  await browser.close();
}
