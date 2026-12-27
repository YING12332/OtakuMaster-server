'use strict';
const $ = (s) => document.querySelector(s);
const view = $('#view'),
  tools = $('#tools'),
  filters = $('#filters'),
  pages = $('#pages');
const shell = $('#shell'),
  dialog = $('dialog'),
  editor = $('#edit');
let signedIn = false,
  page = 1,
  tab = 'home',
  params = {},
  epoch = 0,
  timer;
const labels = {
  ACTIVE: '正常',
  DISABLED: '已禁用',
  DEACTIVATED: '已注销',
  NORMAL: '普通',
  TRUSTED: '可信',
  FULL: '完整存档',
  ANIME_LIST: '番剧清单',
  PUBLIC: '已公开',
  HIDDEN: '已下架',
  DRAFT: '草稿',
  CURRENT: '当前版本',
  ARCHIVED: '历史版本',
  SUCCEEDED: '已完成',
  RUNNING: '运行中',
  QUEUED: '排队中',
  FAILED: '失败',
  BACKUP: '数据备份',
  VERIFY_FILES: '文件核验',
  INHERIT: '继承全局',
  LIMIT: '指定上限',
  UNLIMITED: '不限制',
  NONE: '全部免审核',
  NORMAL_ONLY: '仅审核普通用户',
  ALL: '全部审核',
};
const errors = {
  INVALID_ARGUMENT: '请检查填写的内容',
  INVALID_CREDENTIALS: '用户名或密码错误',
  FORBIDDEN: '无权进行此操作',
  SESSION_EXPIRED: '登录已失效，请重新登录',
  RATE_LIMITED: '操作过于频繁，请稍后重试',
  PREVIEW_STALE: '内容已变化，请重新预览',
  STATE_CONFLICT: '状态已变化，请刷新后重试',
  RELEASE_CONFLICT: '版本已存在或版本号没有递增',
  FILE_TOO_LARGE: '文件超过允许大小',
  INVALID_APK: '无法识别 APK 文件',
  INVALID_IMAGE: '图片不符合规格',
  NAME_CONFLICT: '作品名称已存在或有多个匹配',
  BACKUP_TARGET_UNAVAILABLE: '请先配置机外备份目录',
  STORAGE_LOW: '服务器剩余空间不足',
  JOB_BUSY: '已有任务正在运行',
  NOT_FOUND: '未找到记录',
};
const menu = {
  home: ['概览', 'M3 3h7v7H3z M14 3h7v7h-7z M3 14h7v7H3z M14 14h7v7h-7z'],
  users: [
    '用户管理',
    'M16 21v-2a5 5 0 0 0-5-5H8a5 5 0 0 0-5 5v2M13 7a4 4 0 1 1-8 0 4 4 0 1 1 8 0 M17 4q6 3 0 7m1 4q4 1 4 6',
  ],
  backups: ['云端存档', 'M7 18a5 5 0 0 1-1-10 7 7 0 0 1 13 2 4 4 0 0 1-1 8 M12 21V11m-4 4 4-4 4 4'],
  works: ['作品库', 'M3 5l9-3 9 3v16l-9-3-9 3zM12 2v16'],
  covers: ['封面管理', 'M3 4h18v16H3z M3 17l6-6 5 5 3-3 4 4 M17 8a1.5 1.5 0 1 1-3 0 1.5 1.5 0 1 1 3 0'],
  submissions: ['审核与归属', 'M4 3h16v18H4zM7 12l3 3 7-7'],
  releases: ['版本发布', 'M12 17V3m-5 5 5-5 5 5M4 15v6h16v-6'],
  jobs: ['备份与核验', 'M4 4h16v16H4z M4 10h16M8 7h1m-1 8h1'],
  logs: ['操作日志', 'M5 2h14v20H5zM9 7h6M9 12h6M9 17h4'],
  runtime: ['运行日志', 'M2 12h5l3-8 4 16 3-8h5'],
  settings: ['系统设置', 'M3 6h18M3 12h18M3 18h18M8 3v6m8 0v6m-6 0v6'],
};
function el(tag, cls, ...nodes) {
  const n = document.createElement(tag);
  if (cls) n.className = cls;
  n.append(...nodes.filter((x) => x != null));
  return n;
}
const div = (...n) => el('div', '', ...n),
  hint = (x) => el('small', '', x),
  badge = (x) => el('span', 'badge', labels[x] || x);
const date = (t) => (t ? new Date(t).toLocaleString('zh-CN', { hour12: false }) : '—');
function bytes(n) {
  if (n == null) return '—';
  const k = Math.min(4, Math.max(0, Math.floor(Math.log2(n || 1) / 10)));
  return +(n / 1024 ** k).toFixed(2) + ' ' + ['B', 'KiB', 'MiB', 'GiB', 'TiB'][k];
}
function notice(t) {
  clearTimeout(timer);
  const box = $('#notice');
  box.textContent = t;
  box.hidden = false;
  timer = setTimeout(() => (box.hidden = true), 3600);
}
function warn(e) {
  if (dialog.open) {
    $('.error').textContent = e.message;
  } else if (!signedIn) $('#loginError').textContent = e.message;
  else notice(e.message);
}
function button(title, action, cls = '') {
  const b = el('button', cls, title);
  b.type = 'button';
  b.onclick = async () => {
    b.disabled = true;
    try {
      await action();
    } catch (e) {
      warn(e);
    } finally {
      b.disabled = false;
    }
  };
  return b;
}
const acts = (...n) => el('div', 'actions', ...n);
const sessions = typeof BroadcastChannel === 'function' ? new BroadcastChannel('otaku-admin') : null;
let expiryTimer, deadline = 0, sessionEpoch = 0;
function signOut(message = '') {
  clearTimeout(expiryTimer);
  deadline = 0;
  signedIn = false;
  sessionEpoch++;
  epoch++;
  dialog.close();
  $('#fields').replaceChildren();
  editor.onsubmit = null;
  shell.hidden = true;
  shell.classList.remove('open');
  $('#login').hidden = false;
  $('#operator').textContent = '';
  view.replaceChildren();
  filters.replaceChildren();
  tools.replaceChildren();
  pages.replaceChildren();
  $('#notice').hidden = true;
  $('#auth').reset();
  $('#loginError').textContent = message;
  history.replaceState(null, '', location.pathname);
}
function endSession() {
  signOut();
  sessions?.postMessage('logout');
}
function activate(session) {
  clearTimeout(expiryTimer);
  const remaining = session.expiresAt - session.serverTime;
  if (!(remaining > 0)) return signOut(errors.SESSION_EXPIRED);
  deadline = Date.now() + remaining;
  expiryTimer = setTimeout(() => signOut(errors.SESSION_EXPIRED), remaining);
  $('#operator').textContent = (session.admin || session).username;
  $('#operator').title = '登录有效至 ' + date(session.expiresAt);
  if (signedIn) return;
  signedIn = true;
  $('#auth').reset();
  $('#login').hidden = true;
  shell.hidden = false;
  const target = location.hash.slice(1);
  go(Object.hasOwn(menu, target) ? target : 'home');
}
async function restoreSession() {
  const generation = sessionEpoch;
  try {
    const me = await api('me');
    if (generation === sessionEpoch) activate(me);
  } catch (e) {
    if (generation !== sessionEpoch) return;
    if (!signedIn) signOut('暂时无法核对登录状态，请刷新重试');
  }
}
function onResume() {
  if (!signedIn || document.hidden) return;
  if (Date.now() >= deadline) signOut(errors.SESSION_EXPIRED);
  else restoreSession();
}
document.addEventListener('visibilitychange', onResume);
window.addEventListener('pageshow', (event) => { if (event.persisted) onResume(); });
sessions?.addEventListener('message', ({ data }) => {
  if (data === 'logout') signOut();
  if (data === 'login') restoreSession();
});
async function api(path, method = 'GET', data, headers = {}, blob = false) {
  const generation = sessionEpoch;
  const h = { ...headers, 'X-Otaku-Admin': '1' };
  const form = data instanceof FormData;
  if (data && !form) h['Content-Type'] = 'application/json';
  const res = await fetch('/api/v1/admin/' + path, {
    headers: h,
    credentials: 'same-origin',
    signal: path === 'me' ? AbortSignal.timeout(10000) : undefined,
    method,
    body: form ? data : JSON.stringify(data),
  });
  if (generation !== sessionEpoch) throw new Error(errors.SESSION_EXPIRED);
  if (res.status === 204) return;
  if (blob && res.ok) return res.blob();
  const result = await res.json();
  if (!res.ok) {
    if (result.code === 'SESSION_EXPIRED') signOut(signedIn ? errors.SESSION_EXPIRED : '');
    throw new Error(errors[result.code] || result.code || '请求失败');
  }
  return result;
}
const keyed = () => ({ 'Idempotency-Key': crypto.randomUUID() });
function input(name, label, value = '', type = 'text', options = null) {
  const n = el(options ? 'select' : type === 'textarea' ? 'textarea' : 'input');
  n.name = name;
  if (options) for (const [v, t] of Object.entries(options)) n.add(new Option(t, v));
  else if (type !== 'textarea') n.type = type;
  if (type === 'checkbox') n.checked = !!value;
  else if (type !== 'file') n.value = value ?? '';
  if (type === 'number') {
    n.min = '0';
    n.step = '1';
  }
  if (type === 'password' || type === 'file') n.required = true;
  return el('label', '', label, n);
}
function options(keys) {
  return Object.fromEntries(keys.map((k) => [k, labels[k]]));
}
const select = (key, t, v, keys) => input(key, t, v, '', options(keys));
const num = (k, t, v) => input(k, t, v, 'number');
const toggle = (k, t, v) => input(k, t, v, 'checkbox');
function modal(title, fields, commit, action = '保存', danger = false) {
  if (dialog.open) dialog.close();
  $('#edit h2').textContent = title;
  $('#fields').replaceChildren(...fields, el('p', 'error'));
  const ok = $('#confirm');
  ok.textContent = action;
  ok.hidden = !commit;
  ok.className = danger ? 'danger' : 'primary';
  editor.onsubmit = async (e) => {
    e.preventDefault();
    if (!commit || ok.disabled) return;
    const body = {};
    for (const n of editor.elements) {
      if (!n.name) continue;
      body[n.name] =
        n.type === 'checkbox'
          ? n.checked
          : n.type === 'number'
            ? n.value === ''
              ? null
              : Number(n.value)
            : n.type === 'file'
              ? n.files
              : n.value;
    }
    ok.disabled = true;
    $('#cancel').disabled = true;
    try {
      const message = await commit(body);
      dialog.close();
      if (!signedIn) return;
      await load();
      if (message) modal('操作结果', [div(message)]);
      else if (signedIn) notice('操作已完成');
    } catch (e) {
      warn(e);
    } finally {
      ok.disabled = false;
      $('#cancel').disabled = false;
    }
  };
  dialog.showModal();
}
const confirmAction = (title, description, fn, danger = false) =>
  modal(
    title,
    [div(description)],
    async () => {
      await fn();
    },
    '确认' + title,
    danger,
  );
$('#cancel').onclick = () => dialog.close();
dialog.oncancel = (e) => {
  if ($('#confirm').disabled) e.preventDefault();
};
$('#auth').onsubmit = async (e) => {
  e.preventDefault();
  const b = $('#auth button');
  b.disabled = true;
  $('#loginError').textContent = '';
  try {
    const result = await api('auth/login', 'POST', Object.fromEntries(new FormData(e.target)));
    sessionEpoch++;
    activate(result);
    sessions?.postMessage('login');
  } catch (err) {
    warn(err);
  } finally {
    b.disabled = false;
  }
};
$('#menu').onclick = () => shell.classList.toggle('open');
$('#shade').onclick = () => shell.classList.remove('open');
$('#logout').onclick = async () => {
  try {
    await api('auth/logout', 'POST');
    endSession();
  } catch (e) {
    if (signedIn) notice('退出未完成，请检查网络后重试');
  }
};
$('#password').onclick = () =>
  modal(
    '修改管理密码',
    [
      input('currentPassword', '原密码', '', 'password'),
      input('newPassword', '新密码（8–128 字符）', '', 'password'),
    ],
    async (d) => {
      await api('me/password', 'PUT', d);
      endSession();
    },
  );
for (const [name, [title, path]] of Object.entries(menu)) {
  const group = { home: '工作台', works: '公共资源', releases: '服务管理' }[name];
  if (group) $('nav').append(hint(group));
  const b = button(title, () => go(name));
  b.dataset.tab = name;
  const svg = document.createElementNS('http://www.w3.org/2000/svg', 'svg'),
    p = document.createElementNS(svg.namespaceURI, 'path');
  svg.setAttribute('viewBox', '0 0 24 24');
  p.setAttribute('d', path);
  svg.append(p);
  b.prepend(svg);
  $('nav').append(b);
}
function go(name, query = {}) {
  tab = name;
  history.replaceState(null, '', '#' + name);
  params = query;
  page = 1;
  shell.classList.remove('open');
  document
    .querySelectorAll('nav button')
    .forEach((b) => b.classList.toggle('active', b.dataset.tab === tab));
  $('#title').textContent = $('#crumb').textContent = menu[tab][0];
  window.scrollTo(0, 0);
  load();
}
function filter(fields) {
  for (const [k, label, opts] of fields) {
    const n = opts ? el('select') : el('input');
    n.name = k;
    n.setAttribute('aria-label', label);
    if (opts) {
      n.add(new Option(label, ''));
      for (const [v, t] of Object.entries(opts)) n.add(new Option(t, v));
    } else n.placeholder = label;
    n.value = params[k] || '';
    filters.append(n);
  }
  filters.append(
    el('button', '', '查询'),
    button('重置', () => go(tab)),
  );
  filters.hidden = false;
}
filters.onsubmit = (e) => {
  e.preventDefault();
  params = Object.fromEntries([...new FormData(filters)].filter(([, v]) => v !== ''));
  page = 1;
  load();
};
function table(names, rows) {
  const t = el('table');
  t.append(el('thead', '', el('tr', '', ...names.map((t) => el('th', '', t)))));
  const body = el('tbody');
  t.append(body);
  for (const row of rows) {
    const tr = el('tr');
    row.forEach((v, i) => {
      const td = el('td', '', div(v ?? '—'));
      td.dataset.title = names[i];
      tr.append(td);
    });
    body.append(tr);
  }
  return el('div', 'panel table', t);
}
const line = (a, b) => el('div', 'line', a, el('b', '', b));
function overview(d) {
  const panel = el(
    'div',
    'panel banner',
    hint('OTAKUMASTER  /  CLOUD'),
    el('h2', '', '服务概览'),
    el('p', '', '更新于 ' + date(d.sampledAt)),
  );
  const stats = el('div', 'stats');
  for (const [title, n, target] of [
    ['活跃账号', d.activeUsers, 'users'],
    ['云端存档', d.backupCount, 'backups'],
    ['公共作品', d.workCount, 'works'],
    ['公开封面', d.publicCoverCount, 'covers'],
  ]) {
    stats.append(
      el(
        'div',
        'stat',
        hint(title),
        el('strong', '', n),
        button(menu[target][0] + ' →', () => go(target)),
      ),
    );
  }
  const usage = el('div', 'panel', el('h3', '', '主机资源'));
  for (const [t, total, free] of [
    ['磁盘', d.diskTotalBytes, d.diskFreeBytes],
    ['内存', d.memoryTotalBytes, d.memoryAvailableBytes],
  ]) {
    usage.append(line(t, total ? bytes(total - free) + ' / ' + bytes(total) : '无主机数据'));
    if (total) {
      const bar = el('progress');
      bar.max = total;
      bar.value = total - free;
      usage.append(bar);
    }
  }
  usage.append(line('存档占用', bytes(d.backupBytes)), line('封面占用', bytes(d.coverBytes)));
  const queue = el(
    'div',
    'panel',
    el('h3', '', '资源与账号'),
    line('待审核封面', d.pendingReviewCount),
    line('待分配作品', d.pendingMatchCount),
    line('已共享存档', d.sharedCount),
    line('已禁用 / 已注销', d.disabledUsers + ' / ' + d.deactivatedUsers),
    button('打开审核队列 →', () => go('submissions')),
  );
  return divPanel(panel, stats, el('div', 'duo', usage, queue));
}
function divPanel(...children) {
  const d = document.createDocumentFragment();
  d.append(...children);
  return d;
}
function manageUser(u) {
  const path = 'users/' + u.uid;
  modal(
    '编辑 · ' + u.username,
    [
      hint('UID ' + u.uid),
      select('level', '等级', u.level, ['NORMAL', 'TRUSTED']),
      toggle('canContribute', '允许贡献封面', u.canContribute),
    ],
    async (d) => {
      await api(path, 'PATCH', d);
    },
  );
}
function quotas(u) {
  const fields = [hint('每项可独立继承全局。指定上限为 0 时停止新增。')];
  for (const k of ['count', 'bytes']) {
    const v = u.overrides[k];
    fields.push(
      select(k, k === 'count' ? '存档数量' : '总容量', v.mode, ['INHERIT', 'UNLIMITED', 'LIMIT']),
      num(k + 'Value', k === 'count' ? '指定份数' : '指定字节数', v.value),
    );
  }
  modal(u.username + ' · 配额', fields, async (d) => {
    const val = (k) => ({ mode: d[k], value: d[k] === 'LIMIT' ? d[k + 'Value'] : null });
    await api('users/' + u.uid + '/quota', 'PUT', { count: val('count'), bytes: val('bytes') });
  });
}
function users(items) {
  return table(
    ['用户名', '等级 / 状态', '份数 / 上限', '占用 / 上限', '操作'],
    items.map((u) => {
      const q = u.quota,
        p = 'users/' + u.uid;
      const [a, t] = {
        ACTIVE: ['disable', '禁用'],
        DISABLED: ['enable', '启用'],
        DEACTIVATED: ['restore', '恢复'],
      }[u.status];
      return [
        div(u.username, hint(u.uid)),
        div(labels[u.level] + ' ', badge(u.status)),
        q.usedCount + ' / ' + (q.limitCount ?? '不限'),
        bytes(q.usedBytes) + ' / ' + (q.limitBytes == null ? '不限' : bytes(q.limitBytes)),
        acts(
          button('编辑', () => manageUser(u)),
          button('配额', () => quotas(u)),
          button('存档', () => go('backups', { uid: u.uid })),
          u.status === 'ACTIVE'
            ? button('重置密码', () =>
                modal(
                  '重置密码',
                  [div('请核实 ' + u.username + ' 的身份。全部会话将失效。')],
                  async () => {
                    const v = await api(p + '/reset-password', 'POST');
                    return (
                      '临时密码 ' +
                      v.temporaryPassword +
                      '，本次显示后无法再次查看。有效期至 ' +
                      date(v.expiresAt)
                    );
                  },
                  '确认重置',
                  true,
                ),
              )
            : null,
          button(t, () =>
            confirmAction(
              t + '账号',
              u.username + (a === 'disable' ? ' 的全部会话和共享将失效。' : ' 将恢复登录能力。'),
              () => api(p + '/' + a, 'POST'),
              a === 'disable',
            ),
          ),
        ),
      ];
    }),
  );
}
function backups(items) {
  return table(
    ['所有者', '类型 / 共享', '存档时间', '上传时间', '文件大小', '操作'],
    items.map((b) => [
      div(b.username, hint(b.cloudBackupId)),
      div(badge(b.backupType), hint(b.isShared ? '已共享' : '私有')),
      date(b.backupTime),
      date(b.uploadedAt),
      div(bytes(b.sizeBytes), hint('版本 ' + b.versionCode)),
      button(
        '删除',
        () =>
          confirmAction(
            '删除存档',
            b.username + ' 在 ' + date(b.backupTime) + ' 的存档将被永久删除，分享同步失效。',
            () => api('backups/' + b.cloudBackupId, 'DELETE'),
            true,
          ),
        'danger',
      ),
    ]),
  );
}
function editWork(w) {
  const fields = [
    input('name', '标准名', w?.name),
    input('aliases', '别名，每行一个', w?.aliases.join('\n'), 'textarea'),
  ];
  if (!w) fields.push(toggle('allowSameName', '允许创建同名作品', false));
  modal(w ? '编辑作品' : '新增作品', fields, async (d) => {
    d.aliases = d.aliases
      .split('\n')
      .map((a) => a.trim())
      .filter(Boolean);
    await api(w ? 'works/' + w.workId : 'works', w ? 'PATCH' : 'POST', d);
  });
}
async function mergePreview(w, id) {
  const d = { sourceWorkId: w.workId, targetWorkId: id };
  const pre = await api('works/merge-preview', 'POST', d);
  const choices = Object.fromEntries(pre.candidateDefaultIds.map((i) => [i, i]));
  const fields = [
    div(w.name + ' → ' + pre.target.name),
    hint('合并后别名 ' + pre.mergedAliases.join('、')),
    hint('旧作品 ID 将自动指向保留的作品。'),
  ];
  if (pre.candidateDefaultIds.length)
    fields.push(
      input(
        'defaultCoverId',
        '合并后默认封面 ID',
        pre.target.defaultCoverId || pre.candidateDefaultIds[0],
        '',
        choices,
      ),
    );
  modal(
    '确认合并',
    fields,
    async (form) => {
      await api(
        'works/merge',
        'POST',
        { ...d, previewToken: pre.previewToken, defaultCoverId: form.defaultCoverId || null },
        keyed(),
      );
    },
    '合并作品',
    true,
  );
}
function works(items) {
  return table(
    ['标准名 / ID', '别名', '公开封面', '操作'],
    items.map((w) => [
      div(w.name, hint(w.workId)),
      w.aliases.join('、') || '—',
      w.coverCount,
      acts(
        button('编辑', () => editWork(w)),
        button('查看封面', () => go('covers', { workId: w.workId })),
        button('导入', () => importCover(w.workId)),
        button('合并', () => {
          const id = prompt('输入要保留的目标作品 ID');
          if (id) return mergePreview(w, id.trim());
        }),
      ),
    ]),
  );
}
async function standardize(file, maxBytes) {
  const img = await createImageBitmap(file);
  const canvas = document.createElement('canvas');
  canvas.width = 600;
  canvas.height = 900;
  const scale = Math.max(600 / img.width, 900 / img.height);
  canvas
    .getContext('2d')
    .drawImage(
      img,
      (600 - img.width * scale) / 2,
      (900 - img.height * scale) / 2,
      img.width * scale,
      img.height * scale,
    );
  img.close();
  for (const q of [0.9, 0.75, 0.6, 0.45]) {
    const data = await new Promise((resolve) => canvas.toBlob(resolve, 'image/webp', q));
    if (data?.type === 'image/webp' && data.size <= maxBytes) return data;
  }
  throw new Error('图片无法压缩到指定大小');
}
function importCover(id = '') {
  const pick = input('image', '图片（最多 20 张）', '', 'file');
  pick.lastChild.multiple = true;
  pick.lastChild.accept = 'image/*';
  modal(
    '导入封面',
    [
      input('workId', '目标作品 ID', id),
      pick,
      hint('图片将居中裁剪为 600 × 900。多张图片会导入同一作品。'),
    ],
    async (d) => {
      if (!d.workId.trim() || d.image.length > 20) throw new Error('请检查作品 ID 和图片数量');
      const cfg = await api('settings'),
        fd = new FormData();
      for (const f of d.image) fd.append('image', await standardize(f, cfg.maxCoverBytes), 'cover.webp');
      if (d.image.length === 1) {
        fd.append('workId', d.workId.trim());
        await api('covers', 'POST', fd, keyed());
        return;
      }
      fd.append('workIds', JSON.stringify(Array(d.image.length).fill(d.workId.trim())));
      const result = await api('covers/import', 'POST', fd, keyed());
      const failed = result.items.filter((i) => i.errorCode);
      return (
        '成功 ' +
        (result.items.length - failed.length) +
        ' 张。' +
        failed.map((i) => d.image[i.index].name + ' ' + i.errorCode).join('、')
      );
    },
    '开始导入',
  );
}
function photo(path) {
  const img = el('img');
  img.alt = '封面预览';
  api(path, 'GET', undefined, {}, true)
    .then((blob) => {
      if (!img.isConnected) return;
      const url = URL.createObjectURL(blob);
      img.onload = img.onerror = () => URL.revokeObjectURL(url);
      img.src = url;
    })
    .catch(() => (img.alt = '图片不可用'));
  return img;
}
async function deleteCover(path) {
  const pre = await api(path + '/deletion-preview');
  const list = pre.affected.map((i) =>
    line(i.name, i.wasDefault ? (i.nextDefaultCoverId ? '改用候选图' : '回退文字') : '移除引用'),
  );
  confirmAction(
    '全库删除',
    div(hint('共影响 ' + list.length + ' 部作品，此操作无法撤销。'), ...list),
    () => api(path, 'DELETE', undefined, { 'X-Preview-Token': pre.previewToken }),
    true,
  );
}
function covers(items) {
  const tiles = el('div', 'tiles');
  for (const item of items) {
    const path = 'covers/' + item.coverId,
      isPublic = item.state === 'PUBLIC',
      action = isPublic ? '下架' : '重新公开';
    const wid = params.workId || item.workIds[0];
    tiles.append(
      el(
        'article',
        'tile',
        photo(path + '/image?size=MEDIUM'),
        hint(item.coverId),
        div(badge(item.state), item.defaultFor.includes(wid) ? ' · 默认图' : ''),
        hint(item.workIds.length + ' 部作品 · ' + bytes(item.sizeBytes)),
        acts(
          isPublic
            ? button('设为默认', () =>
                modal(
                  '选择作品',
                  [
                    input(
                      'workId',
                      '关联作品 ID',
                      wid,
                      '',
                      Object.fromEntries(item.workIds.map((id) => [id, id])),
                    ),
                  ],
                  async (d) => {
                    await api('works/' + d.workId + '/default-cover', 'PUT', { coverId: item.coverId });
                  },
                ),
              )
            : null,
          button(action, () =>
            confirmAction(action, '将影响关联的 ' + item.workIds.length + ' 部作品。', () =>
              api(path, 'PATCH', { state: isPublic ? 'HIDDEN' : 'PUBLIC' }),
            ),
          ),
          button('删除', () => deleteCover(path), 'danger'),
        ),
      ),
    );
  }
  return tiles;
}
async function review(item) {
  const path = 'submissions/' + item.submissionId;
  const sub = await api(path);
  const opts = { '': sub.needsMatch ? '请选择归属' : '自动按名称匹配' };
  for (const id of sub.candidateWorkIds) {
    const w = await api('works/' + id);
    opts[id] = w.name + ' · ' + id;
  }
  modal(
    sub.name,
    [
      photo(path + '/image'),
      hint(
        sub.submitter ? '提交人 ' + sub.submitter.username + ' · ' + sub.submitter.uid : '待分配作品',
      ),
      input('workId', '已有作品', '', '', opts),
      input('newWorkName', '或新建作品（留空则不新建）'),
    ],
    async (d) => {
      const result = { action: sub.needsReview ? 'APPROVE' : 'ASSIGN' };
      if (d.workId) result.workId = d.workId;
      if (d.newWorkName) result.newWorkName = d.newWorkName;
      await api(path + '/resolve', 'POST', result);
    },
    sub.needsReview ? '通过审核' : '确认归属',
  );
}
function submissions(items) {
  return el(
    'div',
    'tiles',
    ...items.map((s) =>
      el(
        'article',
        'tile',
        photo('submissions/' + s.submissionId + '/image'),
        el('b', '', s.name),
        hint(date(s.submittedAt)),
        acts(
          button(s.needsReview ? '审核' : '分配作品', () => review(s), 'primary'),
          button(
            '拒绝',
            () =>
              confirmAction(
                '拒绝提交',
                s.name,
                () => api('submissions/' + s.submissionId + '/resolve', 'POST', { action: 'REJECT' }),
                true,
              ),
            'danger',
          ),
        ),
      ),
    ),
  );
}
function newRelease() {
  const picker = input('file', 'APK 安装包', '', 'file');
  picker.lastChild.accept = '.apk';
  modal(
    '上传版本草稿',
    [
      picker,
      num('versionCode', '版本号（例如 30300）'),
      input('versionName', '版本名称（例如 3.3.0）'),
      hint('上传后仍为草稿。请先核对版本和更新策略，再发布。'),
    ],
    async (d) => {
      const fd = new FormData();
      fd.append('file', d.file[0]);
      fd.append('versionCode', d.versionCode);
      fd.append('versionName', d.versionName);
      await api('releases', 'POST', fd, keyed());
    },
    '上传',
  );
}
function editRelease(path, v) {
  modal(
    '更新策略 · ' + v.latestVersionName,
    [
      num('minSupportedVersionCode', '最低版本号', v.minSupportedVersionCode),
      input('minSupportedVersionName', '最低版本名称', v.minSupportedVersionName),
      input('releaseNotes', '更新说明', v.releaseNotes, 'textarea'),
      toggle('forceUpdate', '强制更新', v.forceUpdate),
      input('forceUpdateMessage', '强制更新提示', v.forceUpdateMessage),
    ],
    async (d) => {
      await api(path, 'PATCH', d);
    },
  );
}
async function publish(path, v) {
  const current = await api('releases?state=CURRENT');
  confirmAction(
    '发布版本',
    div(
      '发布 ' + v.latestVersionName + ' 后，客户端将获取这个版本。',
      hint('SHA-256 ' + v.checksumSha256),
    ),
    () =>
      api(
        path + '/publish',
        'POST',
        { expectedCurrentId: current.items[0]?.releaseId ?? null },
        keyed(),
      ),
  );
}
function releases(items) {
  return table(
    ['版本', '状态', '安装包', '发布时间', '操作'],
    items.map((item) => {
      const v = item.version,
        path = 'releases/' + item.releaseId;
      return [
        div(v.latestVersionName, hint(v.latestVersionCode)),
        badge(item.state),
        bytes(v.apkSizeBytes),
        item.fileModifiedAt ? div('未记录', hint('文件时间 ' + date(item.fileModifiedAt))) : date(item.publishedAt),
        acts(
          button('详情', () =>
            modal('版本 ' + v.latestVersionName, [
              el('div', 'notes', v.releaseNotes || '暂无更新说明'),
              item.packageName ? hint('应用包名 ' + item.packageName) : null,
              hint(v.minSupportedVersionName ? '最低支持 ' + v.minSupportedVersionName : '旧版更新策略未记录'),
              hint('SHA-256 ' + v.checksumSha256),
              item.state !== 'DRAFT' ? apkLink(v) : null,
            ]),
          ),
          item.state !== 'ARCHIVED' ? button('更新策略', () => editRelease(path, v)) : null,
          item.state === 'DRAFT' ? button('发布', () => publish(path, v), 'primary') : null,
          item.state === 'DRAFT'
            ? button(
                '删除',
                () => confirmAction('删除草稿', v.latestVersionName, () => api(path, 'DELETE'), true),
                'danger',
              )
            : null,
        ),
      ];
    }),
  );
}
function apkLink(v) {
  const link = el('a', '', '下载此版本 APK');
  link.href = '/download/OtakuMaster_' + encodeURIComponent(v.latestVersionName) + '.apk';
  link.download = '';
  return link;
}
function settings(d) {
  const form = el('form', 'panel');
  form.id = 'settings';
  form.append(
    el('h3', '', '账号与贡献'),
    toggle('registrationEnabled', '允许注册', d.registrationEnabled),
    select('defaultUserLevel', '新用户默认等级', d.defaultUserLevel, ['NORMAL', 'TRUSTED']),
    select('reviewMode', '封面审核', d.reviewMode, ['NONE', 'NORMAL_ONLY', 'ALL']),
    el('h3', '', '全局存档配额'),
    hint('留空代表不限，0 表示禁止新增。降低上限不会删除存档。'),
    num('defaultCountLimit', '份数上限', d.defaultCountLimit),
    num('defaultBytesLimit', '容量上限（字节）', d.defaultBytesLimit),
    el('h3', '', '上传与磁盘保护'),
  );
  for (const [k, t] of Object.entries({
    maxBackupBytes: '单个存档',
    maxCoverBytes: '单张封面',
    maxTemporaryBytes: '临时空间上限',
    minFreeDiskBytes: '最小剩余空间',
  })) {
    const field = num(k, t + '（字节）', d[k]);
    field.lastChild.required = true;
    form.append(field);
  }
  form.append(el('div', 'end', el('button', 'primary', '保存设置')));
  form.onsubmit = async (e) => {
    e.preventDefault();
    const patch = {};
    for (const f of form.elements) {
      if (!f.name) continue;
      const v =
        f.type === 'number'
          ? f.value === ''
            ? null
            : Number(f.value)
          : f.type === 'checkbox'
            ? f.checked
            : f.value;
      if (v !== d[f.name]) patch[f.name] = v;
    }
    if (!Object.keys(patch).length) return notice('没有更改');
    try {
      await api('settings', 'PATCH', patch);
      notice('设置已更新');
      await load();
    } catch (err) {
      warn(err);
    }
  };
  return form;
}
function jobs(items) {
  return table(
    ['任务', '状态', '创建时间', '结果'],
    items.map((j) => [
      labels[j.type],
      badge(j.state),
      date(j.createdAt),
      !j.result
        ? j.errorCode || '—'
        : j.type === 'BACKUP'
          ? div(bytes(j.result.sizeBytes), hint(j.result.snapshotId))
          : '核对 ' +
            j.result.checked +
            ' · 缺失 ' +
            j.result.missing +
            ' · 孤立 ' +
            j.result.orphaned +
            ' · 损坏 ' +
            j.result.corrupt,
    ]),
  );
}
function logs(items) {
  return table(
    ['时间', '管理账号 ID', '操作', '对象', '结果'],
    items.map((l) => [
      date(l.occurredAt),
      l.adminId,
      l.action,
      l.targetId,
      l.success ? '完成' : l.errorCode,
    ]),
  );
}
let autoLog = false;
function runtime(items) {
  return table(
    ['时间', '级别', '事件 / 请求', '状态码', '耗时'],
    items.map((l) => [
      date(l.occurredAt),
      el('span', 'badge log-' + l.level, { INFO: '信息', WARN: '警告', ERROR: '错误' }[l.level]),
      div(el('code', '', l.message), l.errorCode ? hint(l.errorCode) : null,
          l.requestId ? hint('请求 ID ' + l.requestId) : null),
      l.status,
      l.durationMs != null ? l.durationMs + ' ms' : '—',
    ]),
  );
}
const render = {
  runtime,
  home: overview,
  users,
  backups,
  works,
  covers,
  submissions,
  releases,
  settings,
  jobs,
  logs,
};
const filtersByTab = {
  runtime: [
    ['level', '全部级别', { INFO: '信息', WARN: '警告', ERROR: '错误' }],
    ['q', '事件、接口、错误码或请求 ID'],
  ],
  users: [
    ['q', '用户名或 UID'],
    ['level', '全部等级', options(['NORMAL', 'TRUSTED'])],
    ['status', '全部状态', options(['ACTIVE', 'DISABLED', 'DEACTIVATED'])],
  ],
  backups: [
    ['uid', '用户 UID'],
    ['backupType', '全部类型', options(['FULL', 'ANIME_LIST'])],
    ['isShared', '全部共享状态', { true: '已共享', false: '私有' }],
    [
      'sort',
      '按上传时间倒序',
      { UPLOAD_ASC: '上传时间正序', TIME_DESC: '存档时间倒序', TIME_ASC: '存档时间正序' },
    ],
  ],
  works: [
    ['q', '作品名称或别名'],
    ['hasCover', '全部作品', { true: '有封面', false: '无封面' }],
  ],
  covers: [
    ['workId', '作品 ID'],
    ['state', '全部状态', options(['PUBLIC', 'HIDDEN'])],
  ],
  submissions: [
    ['needsReview', '全部提交', { true: '待审核', false: '免审核' }],
    ['needsMatch', '全部归属', { true: '待分配', false: '已有归属' }],
  ],
  releases: [['state', '全部版本', options(['DRAFT', 'CURRENT', 'ARCHIVED'])]],
  logs: [
    ['action', '操作路径模板'],
    ['adminId', '管理账号 ID'],
  ],
  jobs: [['type', '任务类型', options(['BACKUP', 'VERIFY_FILES'])]],
};
async function load(quiet = false) {
  const request = ++epoch;
  if (!quiet) tools.replaceChildren(button('刷新', load));
  if (tab === 'runtime' && !quiet) {
    const control = toggle('live', '每 5 秒刷新首页', autoLog);
    control.lastChild.onchange = () => {
      autoLog = control.lastChild.checked;
      if (autoLog) { page = 1; load(true); }
    };
    tools.append(control);
  }
  pages.replaceChildren();
  if (!quiet) {
    filters.replaceChildren();
    filters.hidden = true;
  }
  const action = (label, fn) => tools.append(button(label, fn, 'primary'));
  if (tab === 'works') action('新增作品', () => editWork());
  if (tab === 'covers') action('导入图片', () => importCover(params.workId));
  if (tab === 'releases') action('上传 APK', newRelease);
  if (tab === 'jobs')
    for (const type of ['VERIFY_FILES', 'BACKUP'])
      action(labels[type], () =>
        confirmAction(
          labels[type],
          type === 'BACKUP'
            ? '将快照保存至预配置目录，请确保目标有足够空间。'
            : '核对文件与记录，不会删除数据。',
          () => api('jobs', 'POST', { type }, keyed()),
        ),
      );
  if (!quiet && filtersByTab[tab]) filter(filtersByTab[tab]);
  const resource = { home: 'dashboard', logs: 'audit-logs', runtime: 'runtime-logs' }[tab] || tab;
  const q = filtersByTab[tab] ? '?' + new URLSearchParams({ ...params, page, pageSize: 16 }) : '';
  if (!quiet) view.replaceChildren(el('div', 'empty', '读取中…'));
  try {
    const d = await api(resource + q);
    if (request !== epoch) return;
    view.replaceChildren(
      d.items?.length === 0 ? el('div', 'empty', '暂无符合条件的记录') : render[tab](d.items || d),
    );
    if (d.items) {
      if (tab === 'runtime') {
        view.prepend(hint(d.memoryOnly ? '日志文件写入失败，当前仅在内存中记录' :
          '最近 1,000 条服务事件与 API 请求 · ' + new Date().toLocaleTimeString('zh-CN') + ' 更新'));
        if (autoLog && page === 1)
          setTimeout(() => {
            if (epoch === request && autoLog && signedIn) load(true);
          }, 5000);
      }
      if (page > 1)
        pages.append(
          button('上一页', () => {
            page--;
            load();
          }),
        );
      pages.append(hint('第 ' + page + ' 页 · 共 ' + d.total + ' 条'));
      if (page * d.pageSize < d.total)
        pages.append(
          button('下一页', () => {
            page++;
            load();
          }),
        );
      if (tab === 'jobs' && d.items.some((j) => ['RUNNING', 'QUEUED'].includes(j.state)))
        setTimeout(() => {
          if (epoch === request) load();
        }, 5000);
    }
  } catch (e) {
    if (request === epoch)
      view.replaceChildren(el('div', 'empty', e.message, ' ', button('重试', load)));
    else if (!signedIn) warn(e);
  }
}
restoreSession();
