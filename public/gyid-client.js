/**
 * Geoyuan GyID — 浏览器端动态身份采集库（纯原生 JS，零依赖，< 6KB gzipped）
 *
 * 用法:
 *   import GyID from '/gyid-client.js';
 *   // 或 <script src="/gyid-client.js"></script>
 *
 *   // Step 1: 向服务器要 challenge
 *   const { session_id, challenge } = await GyID.initiate('my_user');
 *
 *   // Step 2: 用户同意后采集因子（需要用户交互时机，否则 GPS 等 API 会拒绝）
 *   const opts = { gps: true }; // 是否请求 navigator.geolocation
 *   const factors = await GyID.collectFactors(opts);
 *
 *   // Step 3: 提交 complete → 服务器算 GyID + 返回 JWT session_token
 *   const result = await GyID.complete({ session_id, challenge, username, factors });
 *   // result = { gyid, confidence, entry_type, session_token, ... }
 *
 *   // Step 4: 存 session_token（优先 secure cookie；跨域 localStorage 兜底）
 *   GyID.storeToken(result.session_token);
 *
 *   // 后续 API 调用自动带 Authorization
 *   const me = await GyID.me();
 *   // me = { username, gyid, confidence, bindings: [...] }
 */

(function (global) {
  'use strict';

  // ════════════════════════════════════════════
  // 配置
  // ════════════════════════════════════════════
  const API_BASE = (() => {
    const meta = document.querySelector('meta[name="gyid-api-base"]');
    if (meta) return meta.getAttribute('content') || '';
    // 默认同 origin /api，由 Nginx 代理到 Go API
    return '/api';
  })();

  const COOKIE_NAME = 'gyid_token';
  const LS_KEY = 'gyid_token';
  const LS_FP_KEY = 'gyid_fp';

  // ════════════════════════════════════════════
  // 1. 因子采集
  // ════════════════════════════════════════════

  /** 一键采集所有可用因子（会自动处理缺失/未授权的情况） */
  async function collectFactors(opts = {}) {
    const factors = {};

    // device_uuid — localStorage 持久化 UUID（跨会话稳定，零权限）
    factors.device_uuid = getOrCreateUUID();

    // browser_fp — Canvas + WebGL + 屏幕 + UA + TZ + 硬件并发
    factors.browser_fp = collectBrowserFP();

    // gps — 需要用户在页面上点了允许（或者直接 await getCurrentPosition）
    if (opts.gps !== false && navigator.geolocation) {
      const gps = await collectGPS();
      if (gps) factors.gps = gps;
    }

    return factors;
  }

  /** localStorage 持久化 UUID */
  function getOrCreateUUID() {
    let id = localStorage.getItem(LS_FP_KEY);
    if (!id) {
      // crypto.randomUUID() 在现代浏览器里可用；polyfill 用时间戳+随机
      try {
        id = crypto.randomUUID();
      } catch {
        id = 'fp-' + Date.now().toString(36) + '-' + Math.random().toString(36).slice(2, 10);
      }
      localStorage.setItem(LS_FP_KEY, id);
    }
    return id;
  }

  /** Canvas + WebGL + Screen + UA 指纹（djb2 hash，够指纹识别用） */
  function collectBrowserFP() {
    let pieces = [];

    // Canvas hash
    try {
      const c = document.createElement('canvas');
      c.width = 200; c.height = 50;
      const g = c.getContext('2d');
      g.textBaseline = 'top';
      g.font = '14px "Arial"';
      g.fillStyle = '#f60';
      g.fillRect(0, 0, 200, 50);
      g.fillStyle = '#069';
      g.fillText('Geoyuan FP 🔒', 2, 2);
      g.strokeStyle = 'rgba(102,204,0,0.7)';
      g.beginPath();
      g.arc(12, 25, 20, 0, 2 * Math.PI);
      g.stroke();
      pieces.push(simpleHash(c.toDataURL()));
    } catch {}

    // WebGL renderer + vendor
    try {
      const c = document.createElement('canvas');
      const gl = c.getContext('webgl') || c.getContext('experimental-webgl');
      if (gl) {
        let glHash = '';
        try {
          glHash += gl.getParameter(gl.RENDERER) + '|';
          glHash += gl.getParameter(gl.VENDOR) + '|';
          glHash += gl.getParameter(gl.VERSION) + '|';
          const debug = gl.getExtension('WEBGL_debug_renderer_info');
          if (debug) glHash += gl.getParameter(debug.UNMASKED_RENDERER_WEBGL);
        } catch {}
        pieces.push(simpleHash(glHash));
      }
    } catch {}

    // UA 截取到前 80 字符（服务器端也会截断，canonicalize 对齐）
    pieces.push((navigator.userAgent || '').slice(0, 80));

    // Screen 尺寸
    pieces.push(`${screen.width}x${screen.height}x${screen.colorDepth}`);

    // Timezone
    try { pieces.push(Intl.DateTimeFormat().resolvedOptions().timeZone); } catch {}

    // Lang
    try { pieces.push((navigator.languages || [navigator.language]).join(',')); } catch {}

    // Hardware concurrency（可用内存可选）
    pieces.push(String(navigator.hardwareConcurrency || 0));

    try { pieces.push(String(navigator.deviceMemory || 0)); } catch {}

    return simpleHash(pieces.join('|'));
  }

  /** 异步 GPS（需要用户点"允许"才会 resolve） */
  function collectGPS(timeoutMs = 10000) {
    return new Promise((resolve) => {
      if (!navigator.geolocation) { resolve(null); return; }

      let settled = false;
      const settle = (v) => { if (!settled) { settled = true; resolve(v); } };

      // 超时兜底
      const timer = setTimeout(() => settle(null), timeoutMs);

      try {
        navigator.geolocation.getCurrentPosition(
          (pos) => {
            clearTimeout(timer);
            if (!settled) {
              // canonical 格式 "lat,lng"（4 位小数，≈11m 精度，服务器端 HMAC 会再 canonicalize）
              const lat = pos.coords.latitude.toFixed(4);
              const lng = pos.coords.longitude.toFixed(4);
              settle(`${lat},${lng}`);
            }
          },
          () => { clearTimeout(timer); settle(null); }, // 用户拒绝
          { enableHighAccuracy: true, timeout: timeoutMs }
        );
      } catch {
        clearTimeout(timer);
        settle(null);
      }
    });
  }

  /** simple djb2 hash（纯 32bit，够指纹识别） */
  function simpleHash(str) {
    let h = 5381;
    for (let i = 0; i < str.length; i++) {
      h = ((h << 5) + h + str.charCodeAt(i)) | 0;
    }
    return (h >>> 0).toString(16);
  }

  // ════════════════════════════════════════════
  // 2. 两阶段登录协议
  // ════════════════════════════════════════════

  async function initiate(username, deviceUUID) {
    const body = deviceUUID
      ? { username, device_uuid: deviceUUID }
      : { username };
    const resp = await fetch(`${API_BASE}/v1/auth/gyid-init`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(body),
    });
    if (!resp.ok) {
      const e = await resp.json().catch(() => ({}));
      throw new Error(e.detail || e.message || `gyid-init failed (${resp.status})`);
    }
    return resp.json();
  }

  async function complete({ session_id, challenge, username, factors }) {
    const body = { session_id, challenge, username, factors };
    const resp = await fetch(`${API_BASE}/v1/auth/gyid-complete`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(body),
    });
    if (!resp.ok) {
      const e = await resp.json().catch(() => ({}));
      throw new Error(e.detail || e.message || `gyid-complete failed (${resp.status})`);
    }
    return resp.json();
  }

  // ════════════════════════════════════════════
  // 3. Session Token 管理
  // ════════════════════════════════════════════

  function storeToken(token, expiresSeconds = 3600) {
    // 优先 secure cookie（同 origin 下，HttpOnly 后端也能读）
    // 注意: SameSite=Lax 允许顶层 GET; SameSite=Strict 更安全
    const expires = new Date(Date.now() + expiresSeconds * 1000).toUTCString();
    document.cookie = `${COOKIE_NAME}=${encodeURIComponent(token)}; path=/; SameSite=Lax; expires=${expires}`;
    // 同时 localStorage 存一份（跨页面兜底）
    localStorage.setItem(LS_KEY, token);
  }

  function getToken() {
    // 优先 cookie
    const m = document.cookie.match(new RegExp('(?:^|;\\s*)' + COOKIE_NAME + '=([^;]+)'));
    if (m) return decodeURIComponent(m[1]);
    return localStorage.getItem(LS_KEY);
  }

  function clearToken() {
    document.cookie = `${COOKIE_NAME}=; path=/; SameSite=Lax; expires=Thu, 01 Jan 1970 00:00:00 GMT`;
    localStorage.removeItem(LS_KEY);
  }

  /** 带 JWT 的 API 请求辅助 */
  async function apiRequest(path, opts = {}) {
    const token = getToken();
    const headers = { ...(opts.headers || {}) };
    if (token) headers['Authorization'] = `Bearer ${token}`;
    if (opts.body && !(opts.body instanceof FormData)) {
      headers['Content-Type'] = headers['Content-Type'] || 'application/json';
    }

    const resp = await fetch(path, { ...opts, headers });
    return resp;
  }

  /** GET /api/v1/auth/me */
  async function me() {
    const resp = await apiRequest(`${API_BASE}/v1/auth/me`);
    if (!resp.ok) throw new Error(`auth/me failed (${resp.status})`);
    return resp.json();
  }

  /** POST /api/v1/auth/invite/accept — 已认证设备扫新设备二维码后调这个 */
  async function acceptInvite(inviteToken) {
    const resp = await apiRequest(`${API_BASE}/v1/auth/invite/accept`, {
      method: 'POST',
      body: JSON.stringify({ invite_token: inviteToken }),
    });
    if (!resp.ok) {
      const e = await resp.json().catch(() => ({}));
      throw new Error(e.error || e.detail || `invite/accept failed (${resp.status})`);
    }
    return resp.json();
  }

  /** DELETE /api/v1/auth/bindings/{id} — 删除一条设备绑定 */
  async function deleteBinding(bindingId) {
    const resp = await apiRequest(`${API_BASE}/v1/auth/bindings/${bindingId}`, {
      method: 'DELETE',
    });
    if (!resp.ok) {
      const e = await resp.json().catch(() => ({}));
      throw new Error(e.error || e.detail || `delete binding failed (${resp.status})`);
    }
    return resp.json();
  }

  /**
   * 生成邀请码扫码内容（新设备 → 已认证设备扫码）
   * 格式: "geoyuan-gyid:v1:<invite_token>"
   * 前端用 qrcode 库渲染，已认证设备扫码后 parse 出 token
   */
  function buildInviteQRPayload(inviteToken) {
    return `geoyuan-gyid:v1:${inviteToken}`;
  }

  /** 从扫码字符串里 parse 出 invite_token（已认证设备用） */
  function parseInviteQRPayload(text) {
    const m = (text || '').match(/^geoyuan-gyid:v1:(.+)$/);
    return m ? m[1] : null;
  }

  // ════════════════════════════════════════════
  // 4. 一键登录（最简化用）
  // ════════════════════════════════════════════

  /**
   * 一键完成 GyID 登录（init → collect → complete → storeToken）。
   * 调用前必须已经有一次用户交互事件（click/keypress），否则 GPS 可能被浏览器拒绝。
   * @param {string} username
   * @param {object} opts { gps: true/false, silent: true(不弹窗，只采集后台能采到的) }
   * @returns {Promise<object>} GyID complete response
   */
  async function login(username, opts = {}) {
    if (!username || username.trim().length < 2) {
      throw new Error('username required (min 2 chars)');
    }
    username = username.trim().toLowerCase();

    // Step 1: init
    const init = await initiate(username);

    // Step 2: collect（必须在用户交互后才能拿 GPS 授权）
    const factors = await collectFactors(opts);

    // Step 3: complete
    const result = await complete({
      session_id: init.session_id,
      challenge: init.challenge,
      username,
      factors,
    });

    // Step 4: store token
    if (result.session_token) {
      storeToken(result.session_token, result.session_expires || 3600);
    }
    return result;
  }

  // ════════════════════════════════════════════
  // 导出
  // ════════════════════════════════════════════
  const GyID = {
    // 两阶段（高级用法）
    initiate, complete, collectFactors,
    // 一键（最简用法）
    login,
    // Session
    getToken, storeToken, clearToken, apiRequest, me,
    // 🆕 设备邀请码（扫码添加）
    acceptInvite, deleteBinding, buildInviteQRPayload, parseInviteQRPayload,
    // 直接暴露给页面用
    API_BASE,
    COOKIE_NAME,
  };

  if (typeof module !== 'undefined' && module.exports) {
    module.exports = GyID;
  }
  global.GyID = GyID;
})(typeof window !== 'undefined' ? window : globalThis);
