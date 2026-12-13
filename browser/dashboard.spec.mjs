import { test as base, expect } from '@playwright/test';
import { execFileSync, spawn } from 'node:child_process';
import { once } from 'node:events';
import { mkdtemp, readFile, rm, writeFile } from 'node:fs/promises';
import { createServer } from 'node:net';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { fileURLToPath } from 'node:url';

const root = fileURLToPath(new URL('../', import.meta.url));
const password = 'BrowserFixtureAdmin456!';

async function unusedPort() {
  const server = createServer();
  server.listen(0, '127.0.0.1');
  await once(server, 'listening');
  const port = server.address().port;
  await new Promise((resolve, reject) => server.close(error => error ? reject(error) : resolve()));
  return port;
}

const test = base.extend({
  instance: [async ({ browser }, use) => {
    const dir = await mkdtemp(join(tmpdir(), 'dns-ui-'));
    let child;
    let stopped;
    let diagnostics = '';
    try {
      const binary = join(dir, 'kydns');
      execFileSync('go', ['build', '-o', binary, './cmd/kydns'], { cwd: root, stdio: 'pipe', timeout: 120_000 });
      const admin = await unusedPort();
      const dns = await unusedPort();
      const url = `http://127.0.0.1:${admin}`;
      await writeFile(join(dir, 'config.yaml'), `data_dir: ${join(dir, 'data')}
dns:
  listen: "127.0.0.1:${dns}"
  upstreams: ["udp://127.0.0.1:9"]
  allow_query: [127.0.0.0/8]
admin:
  listen: "127.0.0.1:${admin}"
replication:
  listen: "127.0.0.1:0"
`);
      child = spawn(binary, ['serve', '--config', join(dir, 'config.yaml')], {
        cwd: dir, env: { PATH: process.env.PATH, HOME: dir }, stdio: ['ignore', 'pipe', 'pipe'],
      });
      stopped = once(child, 'exit');
      child.stdout.on('data', chunk => { diagnostics = (diagnostics + chunk).slice(-8192); });
      child.stderr.on('data', chunk => { diagnostics = (diagnostics + chunk).slice(-8192); });
      await expect.poll(async () => {
        if (child.exitCode !== null) throw new Error(diagnostics);
        try { return (await fetch(url + '/healthz', { signal: AbortSignal.timeout(500) })).status; }
        catch { return 0; }
      }, { timeout: 20_000 }).toBe(200);

      // Bootstrap through the real form. Bad credentials must not consume setup.
      const context = await browser.newContext();
      try {
        const page = await context.newPage();
        await page.goto(url + '/setup');
        const token = (await readFile(join(dir, 'data/setup-token'), 'utf8')).trim();
        for (const [given, confirm, error] of [
          ['wrong-token', password, 'That setup token is not correct.'],
          [token, 'different-password', 'The two passwords do not match.'],
        ]) {
          await page.locator('#token').fill(given);
          await page.locator('#password').fill(password);
          await page.locator('#confirm').fill(confirm);
          await page.getByRole('button', { name: 'Create admin account' }).click();
          await expect(page.locator('.error')).toContainText(error);
        }
        await page.locator('#token').fill(token);
        await page.locator('#password').fill(password);
        await page.locator('#confirm').fill(password);
        await page.getByRole('button', { name: 'Create admin account' }).click();
        await expect(page).toHaveURL(url + '/');
        await use({ url, storageState: await context.storageState() });
      } finally { await context.close(); }
    } finally {
      if (child && child.exitCode === null && child.signalCode === null) {
        child.kill('SIGTERM');
        const timeout = setTimeout(() => child.kill('SIGKILL'), 5000);
        try { await stopped; } finally { clearTimeout(timeout); }
      }
      await rm(dir, { recursive: true, force: true });
    }
  }, { scope: 'worker', timeout: 180_000 }],
  storageState: async ({ instance }, use) => use(instance.storageState),
  baseURL: async ({ instance }, use) => use(instance.url),
  browserErrors: [async ({ context, instance }, use) => {
    const errors = [];
    context.on('page', page => page.on('pageerror', error => errors.push(error.message)));
    await context.route('**/*', route => {
      if (new URL(route.request().url()).origin === instance.url) return route.continue();
      errors.push('Unexpected external browser request: ' + route.request().url());
      return route.abort();
    });
    await use(errors);
    expect(errors).toEqual([]);
  }, { auto: true }],
});

function stats(history = []) {
  return {
    queries: { total: 37, authoritative: 20, forwarded: 10, blocked: 7, nxdomain: 2, servfail: 1, avg_ms: 3, last_query: 0 },
    cache: { hit_rate: 75, entries: 12 }, refusals: { total: 4, cgnat: 3 }, uptime_seconds: 90061, history,
  };
}

async function mockStats(page, value) {
  await page.route('**/stats.json', route => route.fulfill({ json: value }));
  await page.goto('/');
  await expect(page.locator('[data-stat="total"]')).toHaveText('37');
}

test('real dashboard counters refresh without query traffic', async ({ page }) => {
  await page.goto('/');
  await expect(page.getByRole('heading', { name: 'Dashboard', exact: true })).toBeVisible();
  const response = await page.request.get('/stats.json');
  expect(response.ok()).toBeTruthy();
  const actual = await response.json();
  expect(actual.history).toHaveLength(60);
  expect(actual.history_day).toHaveLength(144);
  expect(actual.queries.total).toBe(0);
  // The 24-hour view opens first: a quiet day draws a labelled axis and no bars.
  await expect(page.locator('#chart-queries .axis-unit')).toHaveText(/^Queries per \d+ min$/);
  await expect(page.locator('#chart-queries .bar')).toHaveCount(0);
  await page.getByRole('button', { name: 'Last hour', exact: true }).click();
  await expect(page.locator('#chart-queries svg path')).toHaveCount(6);
  await expect(page.locator('[data-stat="last_query"]')).toHaveText('never');
  // Zero counters stay off the facts line.
  await expect(page.getByText('NXDOMAIN', { exact: true })).toBeHidden();
  await expect(page.getByText('SERVFAIL', { exact: true })).toBeHidden();
});

test('stacked charts total the full window and separate missing samples', async ({ page }) => {
  await mockStats(page, stats([
    { minute: 100, authoritative: 2, forwarded: 3, blocked: 1, cache_hits: 1, cache_misses: 1, latency_count: 2, latency_sum_ms: 6 },
    { minute: 101 },
    { minute: 102, authoritative: 5, forwarded: 1, blocked: 2, cache_hits: 3, cache_misses: 1, latency_count: 1, latency_sum_ms: 1 },
  ]));
  await page.getByRole('button', { name: 'Last hour', exact: true }).click();
  await expect(page.locator('[data-series="authoritative"] b')).toHaveText('7');
  await expect(page.locator('[data-series="forwarded"] b')).toHaveText('4');
  await expect(page.locator('[data-series="blocked"] b')).toHaveText('3');
  for (const id of ['cache', 'latency']) {
    await expect(page.locator(`#chart-${id} circle`)).toHaveCount(2);
    const d = await page.locator(`#chart-${id} path`).getAttribute('d');
    expect(d.match(/M/g)).toHaveLength(2);
    expect(d).not.toMatch(/NaN|Infinity|L/);
  }
  await expect(page.locator('[data-stat="uptime"]')).toHaveText('1d 1h');
  await expect(page.locator('[data-stat="refused_cgnat"]')).toHaveText('3');
  // Counters that have counted join the facts line on refresh.
  // Each counter stands alone: SERVFAIL 1 and NXDOMAIN 2 both count here.
  await expect(page.locator('.facts div', { hasText: 'NXDOMAIN' })).toHaveText(/NXDOMAIN\s*2/);
  await expect(page.locator('.facts div', { hasText: 'SERVFAIL' })).toBeVisible();
  const svg = page.locator('#chart-queries svg');
  const width = (await svg.boundingBox()).width;
  expect(Number((await svg.getAttribute('viewBox')).split(' ')[2])).toBe(Math.round(width));
  await expect(page.locator('#chart-cache .axis')).toHaveText(['0%', '50%', '100%']);
});

// 144 ten-minute slots ending at 10:00 local time, one query of each kind per slot.
function day(end = new Date(2026, 9, 28, 10, 0)) {
  const last = Math.floor(end.getTime() / 60000);
  return Array.from({ length: 144 }, (_, i) => ({ minute: last - (143 - i) * 10, authoritative: 1, forwarded: 1, blocked: 1 }));
}

test('24-hour view labels both axes, totals the day and offers the table and the last hour', async ({ page }, info) => {
  test.skip(info.project.name === 'phone', 'phone bars are merged; the next test covers them');
  const value = stats([{ minute: 100, authoritative: 2 }]);
  value.history_day = day();
  await mockStats(page, value);
  const chart = page.locator('#chart-queries');
  await expect(chart.getByRole('button', { name: '24 hours', exact: true })).toHaveAttribute('aria-pressed', 'true');
  await expect(chart.locator('.bar')).toHaveCount(144 * 3);
  await expect(chart.locator('.axis-unit')).toHaveText('Queries per 10 min');
  // Every time label is a round clock time; 1440 wide gives one each 2 hours.
  const times = await chart.locator('.axis[text-anchor="middle"]').allTextContents();
  expect(times.length).toBeGreaterThanOrEqual(6);
  for (const t of times) expect(t).toMatch(/^\d{1,2}:00$/);
  await expect(chart.locator('[data-series="blocked"] b')).toHaveText('144');
  await expect(chart.locator('svg')).toHaveAttribute('aria-label', /last 24 hours/);
  await expect(chart.locator('svg')).toHaveAttribute('aria-description', /432 queries/);

  await chart.getByText('Show as table').click();
  // 144 slots from 10:10 to 10:00 touch 25 clock hours: 10:10-10:59 and 10:00-10:09 are partial.
  await expect(chart.locator('tbody tr')).toHaveCount(25);
  await expect(chart.locator('tbody tr').first()).toHaveText(/10:00\s*5\s*5\s*5\s*15/);
  await expect(chart.locator('tbody tr').last()).toHaveText(/10:00\s*1\s*1\s*1\s*3/);

  const svg = chart.locator('svg');
  const box = await svg.boundingBox();
  await page.mouse.move(box.x + box.width - 8, box.y + box.height / 2);
  await expect(chart.locator('.tip')).toContainText('10:00–10:10');

  await chart.getByRole('button', { name: 'Last hour', exact: true }).click();
  await expect(chart.getByRole('button', { name: '24 hours', exact: true })).toHaveAttribute('aria-pressed', 'false');
  await expect(chart.locator('.bar')).toHaveCount(0);
  await expect(chart.locator('[data-series="authoritative"] b')).toHaveText('2');
  await expect(chart.locator('[data-window-label]')).toHaveText('— last hour');
  await expect(chart.locator('.axis-unit')).toHaveText('Queries per minute');
  await expect(chart.locator('[data-table-time]')).toHaveText('From');
});

test('24-hour bars keep their width on a phone by merging slots', async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  const value = stats([{ minute: 100 }]);
  value.history_day = day();
  await mockStats(page, value);
  const chart = page.locator('#chart-queries');
  await expect(chart.locator('.axis-unit')).toHaveText(/Queries per (20|30|60) min/);
  const widths = await chart.locator('.bar').evaluateAll((bars) => bars.map((b) => Number(b.getAttribute('width'))));
  expect(Math.min(...widths)).toBeGreaterThanOrEqual(2);
  await expect(chart.locator('[data-series="blocked"] b')).toHaveText('144');
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(390);
});

test('hover shows the selected minute and clears crosshair on leave', async ({ page }) => {
  await mockStats(page, stats([{ minute: 100 }, { minute: 101, cache_hits: 1, cache_misses: 3 }]));
  const svg = page.locator('#chart-cache svg');
  await svg.scrollIntoViewIfNeeded();
  const box = await svg.boundingBox();
  await page.mouse.move(box.x + box.width - 10, box.y + 35);
  await expect(page.locator('#chart-cache .tip')).toBeVisible();
  await expect(page.locator('#chart-cache .tip')).toContainText('25% hit rate');
  // A painted vertical SVG line has a zero-width bounding box.
  await expect(page.locator('#chart-cache .crosshair')).toHaveCSS('display', 'inline');
  await page.mouse.move(0, 0);
  await expect(page.locator('#chart-cache .tip')).toBeHidden();
  await expect(page.locator('#chart-cache .crosshair')).toHaveCSS('display', 'none');
});

test('single sample and zero data have finite coordinates and unique axis labels', async ({ page }) => {
  await mockStats(page, stats([{ minute: 100, cache_hits: 1, cache_misses: 0, latency_count: 1, latency_sum_ms: 1 }]));
  await expect(page.locator('#chart-cache circle')).toHaveCount(1);
  await expect(page.locator('#chart-latency .axis')).toHaveText(['0ms', '1ms']);
  const geometry = await page.locator('svg path, svg circle').evaluateAll(nodes => nodes.map(n => n.outerHTML).join(''));
  expect(geometry).not.toMatch(/NaN|Infinity/);
});

test('empty chart windows explain missing samples and recover to valid zero values', async ({ page }) => {
  await page.clock.install();
  const value = stats([{ minute: 100 }, { minute: 101 }]);
  await mockStats(page, value);
  await expect(page.locator('#chart-cache .chart-empty')).toHaveText('No cache lookups in this window');
  await expect(page.locator('#chart-latency .chart-empty')).toHaveText('No query timings in this window');
  await expect(page.locator('#chart-cache svg')).toHaveAttribute('aria-description', 'No cache lookups in this window');
  value.history = [{ minute: 102, cache_hits: 0, cache_misses: 1, latency_count: 1, latency_sum_ms: 0 }];
  await page.clock.runFor(5000);
  for (const id of ['cache', 'latency']) {
    await expect(page.locator(`#chart-${id} .chart-empty`)).toHaveCount(0);
    await expect(page.locator(`#chart-${id} svg`)).not.toHaveAttribute('aria-description');
    await expect(page.locator(`#chart-${id} circle`)).toHaveCount(1);
  }
  const geometry = await page.locator('svg path, svg circle').evaluateAll(nodes => nodes.map(n => n.outerHTML).join(''));
  expect(geometry).not.toMatch(/NaN|Infinity/);
});

for (const failure of ['http', 'json', 'network']) {
  test(`live refresh retains data after ${failure} failure and recovers`, async ({ page }) => {
    await page.clock.install();
    let calls = 0;
    await page.route('**/stats.json', route => {
      calls++;
      if (calls !== 2) {
        const value = stats();
        if (calls > 2) value.queries.total = 38;
        return route.fulfill({ json: value });
      }
      if (failure === 'network') return route.abort();
      return route.fulfill({ status: failure === 'http' ? 503 : 200, contentType: 'application/json', body: '{broken' });
    });
    await page.goto('/');
    await expect(page.locator('[data-stat="total"]')).toHaveText('37');
    await page.clock.runFor(5000);
    await expect.poll(() => calls).toBe(2);
    await expect(page.locator('[data-stat="total"]')).toHaveText('37');
    await page.clock.runFor(5000);
    await expect.poll(() => calls).toBe(3);
    await expect(page.locator('[data-stat="total"]')).toHaveText('38');
  });
}

test('401 stops dashboard polling', async ({ page }) => {
  await page.clock.install();
  // Count invocation in the browser too: routed HTTP requests can still be
  // queued in the test driver when the simulated clock finishes advancing.
  await page.addInitScript(() => {
    const original = window.fetch;
    window.statsFetches = 0;
    window.fetch = function (...args) {
      if (args[0] === '/stats.json') window.statsFetches++;
      return original.apply(this, args);
    };
  });
  let calls = 0;
  await page.route('**/stats.json', route => { calls++; return route.fulfill({ status: 401, body: '' }); });
  await page.goto('/');
  await expect.poll(() => calls).toBe(1);
  await page.clock.runFor(15_000);
  expect(await page.evaluate(() => window.statsFetches)).toBe(1);
  expect(calls).toBe(1);
});

test('Appearance pairs persist IDs, follow OS, keep old names and synchronize another tab', async ({ page, context }) => {
  await page.emulateMedia({ colorScheme: 'light' });
  // The old Appearance page is now a Settings tab.
  await page.goto('/appearance');
  await expect(page).toHaveURL(/\/settings\/appearance$/);
  const pairs = await page.evaluate(() => window.kyThemes.pairsForBrand().length);
  await expect(page.locator('.appearance-pair')).toHaveCount(pairs);
  // One radio group across every pair: Match system, Light and Dark each.
  await expect(page.locator('[data-theme-picker] input[name="kydns-theme"]')).toHaveCount(pairs * 3);
  await expect(page.locator('input[value="system"]')).toBeChecked();
  await expect(page.locator('.appearance-mode:has(:checked) .appearance-check')).toBeVisible();
  await expect(page.locator('.appearance-check:visible')).toHaveCount(1);
  await expect(page.locator('html')).toHaveAttribute('style', /color-scheme: light/);
  await page.emulateMedia({ colorScheme: 'dark' });
  await expect(page.locator('html')).toHaveAttribute('style', /color-scheme: dark/);
  await expect(page.locator('html')).toHaveAttribute('data-scheme', 'dark');
  await page.getByRole('group', { name: 'Keystone', exact: true }).getByRole('radio', { name: 'Dark', exact: true }).check();
  await expect(page.locator('input[value="keystone-dark"]')).toBeChecked();
  expect(await page.evaluate(() => localStorage.getItem('kydns-theme'))).toBe('keystone-dark');
  await page.reload();
  await expect(page.locator('input[value="keystone-dark"]')).toBeChecked();
  // A pair follows the OS.
  await page.locator('input[value="forest-pair"]').check();
  await expect(page.locator('html')).toHaveAttribute('style', /color-scheme: dark/);
  await page.emulateMedia({ colorScheme: 'light' });
  await expect(page.locator('html')).toHaveAttribute('style', /color-scheme: light/);
  // Names saved by earlier releases still resolve; removed palettes fall back to system.
  for (const [saved, checked] of [['Keystone Dark', 'keystone-dark'], ['Ocean', 'system'], ['Coffee', 'system']]) {
    await page.evaluate(value => localStorage.setItem('kydns-theme', value), saved);
    await page.reload();
    await expect(page.locator(`input[value="${checked}"]`)).toBeChecked();
  }
  const second = await context.newPage();
  await second.goto('/settings/appearance');
  await second.locator('input[value="nord-pair"]').check();
  await expect(page.locator('input[value="nord-pair"]')).toBeChecked();
  await second.locator('input[value="system"]').check();
  await expect(page.locator('input[value="system"]')).toBeChecked();
  expect(await page.evaluate(() => localStorage.getItem('kydns-theme'))).toBeNull();
});

test('Appearance applies choices when browser storage is unavailable', async ({ page }) => {
  await page.addInitScript(() => Object.defineProperty(window, 'localStorage', { get() { throw new DOMException('disabled', 'SecurityError'); } }));
  await page.goto('/settings/appearance');
  await page.locator('input[value="busnes-dark"]').check();
  await expect(page.locator('html')).toHaveAttribute('style', /color-scheme: dark/);
});

test('Settings tabs hold Account, Appearance and the server sections, one URL each', async ({ page }) => {
  await page.goto('/');
  // Admin console: Settings is a navigation item; the footer has only the icon Sign out.
  const nav = page.getByRole('navigation', { name: 'Primary' });
  await expect(nav.getByRole('link', { name: 'Appearance' })).toHaveCount(0);
  if (page.viewportSize().width > 720) {
    const user = page.locator('.ky-user');
    await expect(user.getByRole('button', { name: 'Sign out', exact: true })).toBeVisible();
    await expect(user).not.toContainText('Sign out');
    await expect(user.getByRole('link', { name: 'Settings' })).toHaveCount(0);
  }
  await nav.getByRole('link', { name: 'Settings', exact: true }).click();
  await expect(page).toHaveURL(/\/settings\/account$/);
  await expect(nav.getByRole('link', { name: 'Settings', exact: true })).toHaveAttribute('aria-current', 'page');
  const tabs = page.getByRole('navigation', { name: 'Settings sections' });
  await expect(tabs.getByRole('link')).toHaveText(['Account', 'Appearance', 'Server', 'Views', 'API tokens', 'Single sign-on', 'Backups']);
  await expect(tabs.getByRole('link', { name: 'Account' })).toHaveAttribute('aria-current', 'page');
  await expect(page.getByRole('region', { name: 'Account' })).toContainText('Administrator');
  await tabs.getByRole('link', { name: 'Views' }).click();
  await expect(page).toHaveURL(/\/settings\/views$/);
  await expect(page.getByRole('region', { name: 'Views' })).toBeVisible();
  await expect(page.getByRole('region', { name: 'Account' })).toHaveCount(0);
  await page.goBack();
  await expect(page).toHaveURL(/\/settings\/account$/);
  // The tab row never widens the page.
  expect(await page.evaluate(() => document.documentElement.scrollWidth - innerWidth)).toBeLessThanOrEqual(0);
});

test('manual-record errors, addition, filtering and removal use actual server forms', async ({ page }) => {
  await page.goto('/records');
  const dialog = page.getByRole('dialog', { name: 'Add a record' });
  await expect(dialog).toBeHidden();
  await page.getByRole('button', { name: 'Add record', exact: true }).click();
  await expect(dialog).toBeVisible();
  await expect(page.locator('#rname')).toBeFocused();
  await page.locator('#rname').fill('browser.home.arpa.');
  await page.locator('#rtype').selectOption('A');
  await page.locator('#rvalue').fill('invalid-address');
  await dialog.getByRole('button', { name: 'Add record', exact: true }).click();
  // The server's refusal reopens the dialog with the typed values beside the reason.
  await expect(dialog.locator('.error')).toBeVisible();
  await expect(page.locator('#rname')).toHaveValue('browser.home.arpa.');
  await expect(page.getByRole('row').filter({ hasText: 'browser.home.arpa.' })).toHaveCount(0);
  await page.locator('#rvalue').fill('192.0.2.42');
  await dialog.getByRole('button', { name: 'Add record', exact: true }).click();
  await expect(dialog).toBeHidden();
  const row = page.getByRole('row').filter({ hasText: 'browser.home.arpa.' });
  await expect(row).toContainText('192.0.2.42');
  // Cancel closes without posting.
  await page.getByRole('button', { name: 'Add record', exact: true }).click();
  await dialog.getByRole('button', { name: 'Cancel', exact: true }).click();
  await expect(dialog).toBeHidden();
  // The filter hides other rows and says when nothing matches.
  const filter = page.getByRole('searchbox', { name: 'Filter records' });
  await filter.fill('192.0.2.42');
  await expect(page.locator('#record-table tr:not(.column-headings):visible')).toHaveCount(1);
  await filter.fill('no-such-record');
  await expect(page.getByText('No records match.')).toBeVisible();
  await filter.fill('');
  await expect(row).toBeVisible();
  // Remove sits in the row's ⋯ menu.
  await expect(row.getByRole('button', { name: 'Remove' })).toBeHidden();
  await row.locator('summary').click();
  await row.getByRole('button', { name: 'Remove' }).click();
  await expect(row).toHaveCount(0);
});

test('row menus stay whole and on top at mid widths', async ({ page }) => {
  for (const width of [1024, 1280]) {
    await page.setViewportSize({ width, height: 800 });
    await page.goto('/blacklists');
    // The last list row's menu, inside a card that scrolls its wide table.
    const menu = page.locator('table.lists .row-menu').last();
    await menu.locator('summary').click();
    const list = menu.locator('.row-menu-list');
    await expect(list).toBeVisible();
    const box = await list.boundingBox();
    expect(box.x).toBeGreaterThanOrEqual(0);
    expect(box.x + box.width).toBeLessThanOrEqual(width);
    expect(box.y).toBeGreaterThanOrEqual(0);
    expect(box.y + box.height).toBeLessThanOrEqual(800);
    // Every item is the topmost element at its centre, so nothing clips or covers it.
    for (const item of await list.locator('button').all()) {
      expect(await item.evaluate(node => {
        const r = node.getBoundingClientRect();
        return node.contains(document.elementFromPoint(r.x + r.width / 2, r.y + r.height / 2));
      })).toBe(true);
    }
    await page.keyboard.press('Escape');
    await expect(list).toBeHidden();
  }
});

test('Blacklists adds a list from a page-head dialog', async ({ page }) => {
  await page.goto('/blacklists');
  await expect(page.getByRole('heading', { name: 'Add a list' })).toBeHidden();
  await page.getByRole('button', { name: 'Add list', exact: true }).click();
  const dialog = page.getByRole('dialog', { name: 'Add a list' });
  await expect(dialog).toBeVisible();
  await expect(page.locator('#bl-name')).toBeFocused();
  // A plain-http source is refused and the dialog comes back with what was typed.
  await page.locator('#bl-name').fill('browser-list');
  await page.locator('#bl-url').fill('http://plain.example/hosts');
  await dialog.getByRole('button', { name: 'Add list', exact: true }).click();
  await expect(dialog.locator('.error')).toBeVisible();
  await expect(page.locator('#bl-url')).toHaveValue('http://plain.example/hosts');
  await dialog.getByRole('button', { name: 'Cancel', exact: true }).click();
  await expect(dialog).toBeHidden();
});

test('About opens from the licence line and closes with Escape', async ({ page }) => {
  await page.goto('/records');
  const link = page.getByRole('button', { name: /© \d{4} · MIT License/ });
  await link.click();
  const about = page.getByRole('dialog', { name: 'About KyDNS' });
  await expect(about).toBeVisible();
  await expect(about.locator('.ky-about-version')).toHaveText(/^v/);
  await expect(about.getByRole('textbox', { name: 'MIT License' })).toHaveValue(/Permission is hereby granted/);
  await page.keyboard.press('Escape');
  await expect(about).toBeHidden();
  await expect(link).toBeFocused();
});

test('signed-out visitors cannot read the dashboard or Appearance', async ({ browser, instance }) => {
  const context = await browser.newContext({ storageState: { cookies: [], origins: [] } });
  try {
    const page = await context.newPage();
    for (const path of ['/', '/appearance', '/settings/appearance']) {
      await page.goto(instance.url + path);
      await expect(page).toHaveURL(instance.url + '/login');
      await expect(page.getByRole('heading', { level: 1, name: 'KyDNS', exact: true })).toBeVisible();
      await expect(page.getByRole('button', { name: 'Sign in', exact: true })).toBeVisible();
    }
    expect((await context.request.get(instance.url + '/stats.json')).status()).toBe(401);
  } finally { await context.close(); }
});

test('admin layouts retain reachable fields and routing actions at shipped sizes', async ({ page }) => {
  await page.goto('/discovered');
  const phone = page.viewportSize().width < 860;
  const sidebar = await page.locator('.ky-sidebar').boundingBox();
  const content = await page.locator('.ky-content').boundingBox();
  if (phone) {
    // One header row (brand, icon-only Sign out) above one row of tabs; no user block.
    expect(sidebar.height).toBeLessThan(160);
    await expect(page.locator('.ky-mobile-head').getByRole('button', { name: 'Sign out', exact: true })).toBeVisible();
    await expect(page.locator('.ky-user')).toBeHidden();
    expect(content.x).toBe(0);
  } else {
    expect(sidebar.width).toBe(240);
    // Content starts at the shared inset; the user block and licence line close the sidebar.
    expect((await page.locator('.ky-page-head').boundingBox()).x).toBe(272);
    const foot = await page.locator('.ky-sidebar-foot').boundingBox();
    expect(Math.abs(foot.y + foot.height - (sidebar.y + sidebar.height - 16))).toBeLessThan(1);
  }

  await page.goto('/');
  // Four primary tiles: one row on desktop, two even columns on phones.
  const tiles = await page.locator('.stat-row.metrics .stat').all();
  expect(tiles).toHaveLength(4);
  const boxes = await Promise.all(tiles.map(tile => tile.boundingBox()));
  if (phone) {
    expect(boxes[0].x).toBe(16);
    expect(Math.abs(boxes[0].x - boxes[2].x)).toBeLessThan(1);
    expect(Math.abs(boxes[1].x - boxes[3].x)).toBeLessThan(1);
  } else for (const box of boxes) expect(Math.abs(box.y - boxes[0].y)).toBeLessThan(1);

  await page.goto('/settings/server');
  for (const group of await page.locator('.field-set').all()) {
    const bounds = await group.boundingBox();
    expect(bounds.x).toBeGreaterThanOrEqual(0);
    expect(bounds.x + bounds.width).toBeLessThanOrEqual(page.viewportSize().width);
  }
  await expect(page.getByRole('button', { name: 'Save settings', exact: true })).toBeInViewport();

  await page.goto('/services');
  await page.locator('.ky-page-head').getByRole('button', { name: 'Add service', exact: true }).click();
  const addService = page.getByRole('dialog', { name: 'Add a service' });
  await page.locator('#name').fill('layout-check');
  await page.locator('#address').fill('192.0.2.42');
  await addService.getByRole('button', { name: 'Add service', exact: true }).click();
  await expect(addService).toBeHidden();
  const row = page.getByRole('row').filter({ hasText: 'layout-check' });
  try {
    await expect(row.locator('.row-menu summary')).toBeVisible();
    const disclosure = row.locator('.row-routing summary');
    await disclosure.focus();
    await disclosure.press('Enter');
    const proxy = row.getByRole('textbox', { name: 'Proxy address for layout-check', exact: true });
    await expect(proxy).toBeVisible();
    await proxy.fill('192.0.2.43');
    await row.getByRole('checkbox', { name: 'Route', exact: true }).check();
    await row.getByRole('button', { name: 'Save', exact: true }).click();
    await expect(row.locator('.row-routing summary')).toHaveText('Via proxy');
    await row.locator('.row-routing summary').click();
    await expect(proxy).toHaveValue('192.0.2.43');
    await expect(row.getByRole('checkbox', { name: 'Route', exact: true })).toBeChecked();
    if (phone) {
      for (const control of await row.locator('input:not([type=hidden]),button,summary').filter({ visible: true }).all()) {
        const bounds = await control.boundingBox();
        expect(bounds.x).toBeGreaterThanOrEqual(0);
        expect(bounds.x + bounds.width).toBeLessThanOrEqual(page.viewportSize().width);
      }
    }
  } finally {
    await row.locator('.row-menu summary').click();
    await row.getByRole('button', { name: 'Remove', exact: true }).click();
    await expect(row).toHaveCount(0);
  }
});
