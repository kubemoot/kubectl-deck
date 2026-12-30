// Holds one WebKit tab for the browser tests (browser_webkit_medium_test.go): one JSON request a line on stdin, one
// JSON answer a line on stdout, in order. It ends, closing the browser, when stdin ends.
import { createInterface } from 'node:readline';
import { webkit } from 'playwright';

let browser;
let page;
const dialogs = [];

// pollExpression resolves in the page when the expression turns true, checked each frame. It is evaluated through the
// automation protocol, so the page's content security policy, which forbids eval, does not apply.
const pollExpression = (js) => `new Promise((resolve, reject) => {
  const check = () => { try { if (${js}) { resolve(true); } else { requestAnimationFrame(check); } } catch (e) { reject(e); } };
  check();
})`;

// navigated says whether an evaluation failed only because the page it ran in was replaced.
const navigated = (error) => /context was destroyed|navigation|navigating/i.test(error.message);

// poll follows the expression across page loads; the limit is a safety net.
async function poll(js, limit) {
  let timer;
  let expired = false;
  const deadline = new Promise((_, reject) => {
    timer = setTimeout(() => {
      expired = true;
      reject(new Error(`never true in ${limit} ms: ${js}`));
    }, limit);
  });
  const attempt = async () => {
    while (!expired) {
      try {
        return await page.evaluate(pollExpression(js));
      } catch (error) {
        if (!navigated(error)) {
          throw error;
        }
        await page.waitForLoadState();
      }
    }
    return false;
  };
  try {
    await Promise.race([attempt(), deadline]);
  } finally {
    clearTimeout(timer);
  }
}

const operations = {
  launch: async () => {
    browser = await webkit.launch();
    page = await browser.newPage();
  },
  navigate: (address) => page.goto(address).then(() => undefined),
  waitVisible: (selector) => page.waitForSelector(selector, { state: 'visible' }).then(() => undefined),
  location: () => page.url(),
  evaluate: (js) => page.evaluate(js),
  poll,
  press: (key) => page.keyboard.press(key),
  type: (text) => page.keyboard.type(text),
  focus: (selector) => page.focus(selector),
  colorScheme: (colorScheme) => page.emulateMedia({ colorScheme }),
  watchDialogs: () => {
    page.on('dialog', (dialog) => {
      dialogs.push(dialog.message());
      dialog.dismiss();
    });
  },
  dialogs: () => dialogs,
};

for await (const line of createInterface({ input: process.stdin })) {
  const { op, arg, limit } = JSON.parse(line);
  let answer;
  try {
    answer = { value: await operations[op](arg, limit) };
  } catch (error) {
    answer = { error: `${op}: ${error.message}` };
  }
  process.stdout.write(`${JSON.stringify(answer)}\n`);
}
await browser?.close();
