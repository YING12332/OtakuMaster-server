// Launched only by TestAdminBrowser against a disposable loopback fixture.
const { chromium } = require('playwright-core');
const assert = require('node:assert/strict');
const path = require('node:path');
const url = process.argv[2];
assert.match(url, /^http:\/\/127\.0\.0\.1:\d+$/);
(async () => {
  const browser = await chromium.launch({ channel: 'chrome', headless: true });
  try {
    const context = await browser.newContext({ viewport: { width: 1366, height: 850 } });
    const page = await context.newPage();
    const errors = [];
    page.setDefaultTimeout(4500);
    page.on('pageerror', (error) => errors.push(error.message));
    const click = async (name) => page.getByRole('button', { name, exact: true }).first().click();
    const snap = async (file) => {
      if (process.env.OTAKU_SCREENSHOTS)
        await page.screenshot({ path: path.join(process.env.OTAKU_SCREENSHOTS, file + '.png') });
    };
    await page.goto(url + '/admin/');
    await page.locator('#auth').waitFor();
    await snap('login');
    await page.locator('#auth input[name="username"]').fill(process.env.OTAKU_ADMIN_USERNAME);
    await page.locator('#auth input[name="password"]').fill(process.env.OTAKU_ADMIN_PASSWORD);
    await page.locator('#auth button').click();
    await page.getByText('主机资源').waitFor();
    const adminCookie = async () => (await page.context().cookies()).find((c) => c.name === '__Host-otaku-admin');
    const cookie = await adminCookie();
    assert(cookie && cookie.httpOnly && cookie.secure && cookie.sameSite === 'Strict');
    assert(cookie.expires > Date.now() / 1000 + 28700);
    assert(!(await page.evaluate(() => document.cookie)).includes(cookie.name));
    await page.reload();
    await page.getByText('主机资源').waitFor();
    assert.equal((await adminCookie()).expires, cookie.expires);
    await snap('desktop');
    await click('运行日志');
    await page.locator('#view').getByText('POST /api/v1/admin/auth/login', {exact:true}).first().waitFor();
    await page.locator('#filters input[name=q]').fill('dashboard');
    await click('查询');
    await page.locator('#view').getByText('GET /api/v1/admin/dashboard', {exact:true}).first().waitFor();
    await snap('runtime');
    await click('用户管理');
    await page.locator('#view tbody tr').first().waitFor();
    await page.reload();
    await page.locator('nav button[data-tab=users].active').waitFor();
    await click('配额');
    await page.locator('#edit select[name=count]').selectOption('LIMIT');
    await page.locator('#edit input[name=countValue]').fill('3');
    await click('保存');
    await page.getByText('0 / 3', { exact: true }).waitFor();
    await click('作品库');
    await click('新增作品');
    await page.locator('#edit input[name=name]').fill('测试作品');
    await click('保存');
    await page.locator('#view tbody tr').filter({ hasText: '测试作品' }).waitFor();
    await snap('works');
    await page.locator('#notice').waitFor({state:'hidden'});
    await page.setViewportSize({ width: 375, height: 812 });
    for (const name of [
      '概览',
      '用户管理',
      '云端存档',
      '作品库',
      '封面管理',
      '审核与归属',
      '版本发布',
      '备份与核验',
      '操作日志',
      '运行日志',
      '系统设置',
    ]) {
      await click('菜单');
      await page.locator('nav').getByRole('button', { name, exact: true }).click();
      await page.waitForFunction(() => document.querySelector('aside').getBoundingClientRect().right <= 0);
      await page
        .locator('#view > :not(.empty), #view .empty:text("暂无符合条件的记录")')
        .first()
        .waitFor();
      const overflow = await page.evaluate(
        () => document.documentElement.scrollWidth > window.innerWidth,
      );
      assert(!overflow, name + ' overflows on mobile');
      if (name === '概览' || name === '用户管理') await snap(name);
    }
    const count = page.locator('#settings input[name=defaultCountLimit]');
    await count.fill('16');
    await click('保存设置');
    await page.getByText('设置已更新').waitFor();
    await click('刷新');
    await page.waitForFunction(() => document.querySelector('#settings input[name=defaultCountLimit]')?.value === '16');
    const other = await context.newPage();
    other.setDefaultTimeout(4500);
    await other.goto(url + '/admin/');
    await other.getByText('主机资源').waitFor();
    await click('菜单');
    await click('退出登录');
    await page.locator('#auth').waitFor();
    await other.locator('#auth').waitFor();
    await other.close();
    assert.equal(await adminCookie(), undefined);
    await page.reload();
    await page.locator('#auth').waitFor();
    // Simulate a short remaining lifetime without waiting eight hours.
    await page.route('**/api/v1/admin/auth/login', async (route) => {
      const response = await route.fetch();
      const session = await response.json();
      assert(!session.accessToken);
      session.expiresAt = session.serverTime + 1800;
      await route.fulfill({ response, json: session });
    });
    await page.locator('#auth input[name=username]').fill(process.env.OTAKU_ADMIN_USERNAME);
    await page.locator('#auth input[name=password]').fill(process.env.OTAKU_ADMIN_PASSWORD);
    await page.locator('#auth button').click();
    await page.getByText('主机资源').waitFor();
    await page.locator('#auth').waitFor();
    await page.getByText('登录已失效，请重新登录', { exact: true }).waitFor();
    assert.deepEqual(errors, []);
    console.log('cookie persistence, reload, cross-tab logout, automatic expiry, runtime logs, quota edit, work creation and eleven mobile sections passed');
  } finally {
    await browser.close();
  }
})().catch((e) => {
  console.error(e);
  process.exitCode = 1;
});
