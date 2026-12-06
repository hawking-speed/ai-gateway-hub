package main

const loginHTML = `<!doctype html>
<html lang="zh-CN">
<head>
  <meta charset="UTF-8" />
  <meta name="viewport" content="width=device-width, initial-scale=1.0" />
  <title>登录 · AI 反代控制台</title>
  <style>
    :root {
      --bg: #eff1f5; --card: #ffffff; --surface: #f5f6fa; --border: #e2e5ec;
      --text: #2c313c; --muted: #6c7589; --accent: #4f7fd9; --err: #b84a48;
      --shadow: 0 4px 24px rgba(28, 35, 51, 0.06);
    }
    [data-theme="dark"] {
      color-scheme: dark;
      --bg: #16181e; --card: #1d2028; --surface: #242833; --border: #2c313f;
      --text: #e4e7ef; --muted: #8e96a8; --accent: #6393eb; --err: #e38684;
      --shadow: 0 8px 32px rgba(0, 0, 0, 0.35);
    }
    * { box-sizing: border-box; margin: 0; padding: 0; }
    body {
      font-family: -apple-system, BlinkMacSystemFont, "SF Pro Text", "PingFang SC", sans-serif;
      background: var(--bg); color: var(--text); min-height: 100vh;
      display: flex; align-items: center; justify-content: center; padding: 20px;
    }
    .box {
      width: 100%; max-width: 380px; background: var(--card); border: 1px solid var(--border);
      border-radius: 16px; padding: 30px 26px; box-shadow: var(--shadow);
    }
    .icon {
      width: 44px; height: 44px; border-radius: 12px; background: var(--surface);
      border: 1px solid var(--border); display: flex; align-items: center; justify-content: center;
      font-size: 20px; margin: 0 auto 14px;
    }
    h1 { font-size: 19px; font-weight: 650; text-align: center; margin-bottom: 6px; }
    .sub { font-size: 12.5px; color: var(--muted); text-align: center; margin-bottom: 22px; }
    .btn-pk {
      width: 100%; padding: 11px 16px; border-radius: 10px; border: none;
      background: var(--accent); color: #fff; font-size: 14px; font-weight: 600;
      cursor: pointer; display: flex; align-items: center; justify-content: center; gap: 8px;
      transition: opacity .15s;
    }
    .btn-pk:hover { opacity: .92; }
    .btn-pk:disabled { opacity: .55; cursor: not-allowed; }
    .divider {
      display: flex; align-items: center; gap: 10px; margin: 18px 0;
      font-size: 11.5px; color: var(--muted);
    }
    .divider::before, .divider::after { content: ""; flex: 1; height: 1px; background: var(--border); }
    input {
      width: 100%; padding: 10px 12px; border-radius: 10px; border: 1px solid var(--border);
      background: var(--surface); color: var(--text); font-size: 13.5px; outline: none;
    }
    input:focus { border-color: var(--accent); }
    .btn-pw {
      width: 100%; margin-top: 10px; padding: 10px 14px; border-radius: 10px;
      border: 1px solid var(--border); background: var(--card); color: var(--text);
      font-size: 13px; font-weight: 500; cursor: pointer;
    }
    .btn-pw:hover { background: var(--surface); }
    .msg { margin-top: 12px; font-size: 12.5px; text-align: center; min-height: 18px; color: var(--err); }
    .hint { margin-top: 16px; font-size: 11.5px; color: var(--muted); text-align: center; }
  </style>
</head>
<body>
  <div class="box">
    <div class="icon">🔐</div>
    <h1>AI 反代控制台</h1>
    <div class="sub">验证身份后查看实时配额与用量统计</div>

    <div id="pkWrap" style="display:none;">
      <button class="btn-pk" id="pkBtn" onclick="loginPasskey()">👆 使用 Touch ID / Passkey 登录</button>
      <div class="divider" id="pwDivider">或使用管理员密码</div>
    </div>

    <form id="pwForm" onsubmit="loginPassword(event)">
      <input type="password" id="pw" placeholder="输入管理密码" autocomplete="current-password" required />
      <button class="btn-pw" type="submit" id="pwBtn">密码登录</button>
    </form>

    <div class="msg" id="msg"></div>
    <div class="hint" id="firstHint" style="display:none;">首次登录后可在右上角一键绑定 Touch ID / Face ID</div>
  </div>

  <script>
    if (localStorage.getItem('proxy_dash_theme') === 'dark') {
      document.documentElement.setAttribute('data-theme', 'dark');
    }
    function b64uToBuf(s) {
      const pad = '='.repeat((4 - s.length % 4) % 4);
      const bin = atob(s.replace(/-/g, '+').replace(/_/g, '/') + pad);
      const bytes = new Uint8Array(bin.length);
      for (let i = 0; i < bin.length; i++) bytes[i] = bin.charCodeAt(i);
      return bytes.buffer;
    }
    function bufToB64u(buf) {
      const bytes = new Uint8Array(buf);
      let bin = '';
      for (let i = 0; i < bytes.length; i++) bin += String.fromCharCode(bytes[i]);
      return btoa(bin).replace(/\+/g, '-').replace(/\//g, '_').replace(/=+$/, '');
    }
    function setMsg(t) { document.getElementById('msg').textContent = t || ''; }

    async function init() {
      try {
        const d = await (await fetch('/auth/status')).json();
        if (d.authenticated) { location.reload(); return; }
        if (d.has_passkey && window.PublicKeyCredential) {
          document.getElementById('pkWrap').style.display = 'block';
          if (d.passkey_only) {
            document.getElementById('pwForm').style.display = 'none';
            document.getElementById('pwDivider').style.display = 'none';
          }
        } else {
          document.getElementById('firstHint').style.display = 'block';
        }
      } catch {}
    }

    async function loginPasskey() {
      const btn = document.getElementById('pkBtn');
      btn.disabled = true; setMsg('');
      try {
        const r1 = await fetch('/auth/passkey/login/begin', { method: 'POST' });
        const d1 = await r1.json();
        if (!r1.ok) throw new Error(d1.error || '无法发起 Passkey 验证');
        const pub = d1.options.publicKey;
        pub.challenge = b64uToBuf(pub.challenge);
        if (pub.allowCredentials) {
          pub.allowCredentials = pub.allowCredentials.map(c => ({ ...c, id: b64uToBuf(c.id) }));
        }
        const cred = await navigator.credentials.get({ publicKey: pub });
        const payload = {
          id: cred.id,
          rawId: bufToB64u(cred.rawId),
          type: cred.type,
          response: {
            authenticatorData: bufToB64u(cred.response.authenticatorData),
            clientDataJSON: bufToB64u(cred.response.clientDataJSON),
            signature: bufToB64u(cred.response.signature),
            userHandle: cred.response.userHandle ? bufToB64u(cred.response.userHandle) : null,
          }
        };
        const r2 = await fetch('/auth/passkey/login/finish?challenge_id=' + encodeURIComponent(d1.challenge_id), {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify(payload)
        });
        const d2 = await r2.json();
        if (!r2.ok) throw new Error(d2.error || '指纹校验失败');
        location.reload();
      } catch (e) {
        if (e.name !== 'NotAllowedError') setMsg(e.message);
      } finally {
        btn.disabled = false;
      }
    }

    async function loginPassword(ev) {
      ev.preventDefault();
      const btn = document.getElementById('pwBtn');
      btn.disabled = true; setMsg('');
      try {
        const res = await fetch('/auth/password', {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ password: document.getElementById('pw').value })
        });
        const d = await res.json();
        if (!res.ok) throw new Error(d.error || '登录失败');
        location.reload();
      } catch (e) {
        setMsg(e.message);
      } finally {
        btn.disabled = false;
      }
    }
    init();
  </script>
</body>
</html>`

const panelDashboardHTML = `<!doctype html>
<html lang="zh-CN">
<head>
  <meta charset="UTF-8" />
  <meta name="viewport" content="width=device-width, initial-scale=1.0" />
  <title>AI 反代控制台</title>
  <style>
    :root {
      --bg: #eff1f5;
      --card: #ffffff;
      --surface: #f5f6fa;
      --border: #e2e5ec;
      --border-soft: #eceef4;
      --text: #2c313c;
      --muted: #6c7589;
      --shadow: 0 1px 3px rgba(28, 35, 51, 0.04), 0 4px 14px rgba(28, 35, 51, 0.03);

      --accent-ai: #4f7fd9;
      --accent-agy: #d4825a;
      --accent-gpt: #5aa987;
      --accent-fb: #8b6fd6;
      --accent-out: #5aa987;

      --ok-bg: #edf7f1;
      --ok-fg: #2f7d57;
      --ok-bar: #5fb88b;

      --warn-bg: #fdf6e9;
      --warn-fg: #a6721e;
      --warn-bar: #e0a94f;

      --err-bg: #fceded;
      --err-fg: #b84a48;
      --err-bar: #df7270;

      --blue-bg: #edf3fd;
      --blue-fg: #3e69bd;
      --purple-bg: #fbf0ea;
      --purple-fg: #b5613a;
      --muted-bg: #f1f3f7;
    }

    [data-theme="dark"] {
      color-scheme: dark;
      --bg: #16181e;
      --card: #1d2028;
      --surface: #242833;
      --border: #2c313f;
      --border-soft: #252a36;
      --text: #e4e7ef;
      --muted: #8e96a8;
      --shadow: 0 2px 10px rgba(0, 0, 0, 0.22);

      --accent-ai: #6393eb;
      --accent-agy: #e0936d;
      --accent-gpt: #68b594;
      --accent-fb: #a48ce6;
      --accent-out: #68b594;

      --ok-bg: rgba(95, 184, 139, 0.14);
      --ok-fg: #76c99f;
      --ok-bar: #58ad82;

      --warn-bg: rgba(224, 169, 79, 0.14);
      --warn-fg: #e2b467;
      --warn-bar: #d49e46;

      --err-bg: rgba(223, 114, 112, 0.14);
      --err-fg: #e38684;
      --err-bar: #cf6b69;

      --blue-bg: rgba(99, 147, 235, 0.15);
      --blue-fg: #8ab2f5;
      --purple-bg: rgba(224, 147, 109, 0.16);
      --purple-fg: #eba886;
      --muted-bg: rgba(142, 150, 168, 0.12);
    }

    * { box-sizing: border-box; margin: 0; padding: 0; }
    body {
      font-family: -apple-system, BlinkMacSystemFont, "SF Pro Text", "PingFang SC", "Segoe UI", sans-serif;
      background: var(--bg);
      color: var(--text);
      padding: 22px 28px 48px;
      line-height: 1.45;
      transition: background .2s, color .2s;
    }
    .container { max-width: 1440px; margin: 0 auto; }

    header {
      display: flex; flex-wrap: wrap; justify-content: space-between; align-items: center;
      gap: 14px; margin-bottom: 20px;
    }
    h1 { font-size: 21px; font-weight: 650; letter-spacing: -.3px; display: flex; align-items: center; gap: 9px; }
    .subtitle { color: var(--muted); font-size: 12.5px; margin-top: 5px; display: flex; gap: 8px; flex-wrap: wrap; align-items: center; }

    .actions { display: flex; gap: 8px; flex-wrap: wrap; align-items: center; }
    .seg {
      display: inline-flex; background: var(--card); border: 1px solid var(--border);
      border-radius: 9px; padding: 3px; box-shadow: var(--shadow);
    }
    .seg button {
      border: none; background: transparent; padding: 5px 11px; border-radius: 6px;
      font-size: 12px; color: var(--muted); cursor: pointer; box-shadow: none;
    }
    .seg button.active { background: var(--surface); color: var(--text); font-weight: 600; }

    button, .btn {
      background: var(--card); color: var(--text); border: 1px solid var(--border);
      padding: 7px 12px; border-radius: 9px; font-size: 12.5px; font-weight: 500;
      cursor: pointer; text-decoration: none; display: inline-flex; align-items: center; gap: 6px;
      box-shadow: var(--shadow); transition: all .15s;
    }
    button:hover, .btn:hover { background: var(--surface); border-color: var(--muted); }
    button.primary { background: var(--accent-ai); border-color: var(--accent-ai); color: #fff; }
    button.primary:hover { opacity: .92; }

    .kpi-grid { display: grid; grid-template-columns: repeat(auto-fit, minmax(240px, 1fr)); gap: 14px; margin-bottom: 18px; }
    .card {
      background: var(--card); border: 1px solid var(--border); border-radius: 13px;
      padding: 18px 20px; box-shadow: var(--shadow);
    }
    .card-title { font-size: 12.5px; color: var(--muted); margin-bottom: 8px; display: flex; justify-content: space-between; align-items: center; }
    .big { font-size: 25px; font-weight: 700; letter-spacing: -.5px; color: var(--text); }
    .sub-metric { font-size: 12px; color: var(--muted); margin-top: 7px; display: flex; justify-content: space-between; gap: 8px; flex-wrap: wrap; }

    .badge {
      display: inline-flex; align-items: center; gap: 5px; font-size: 11.5px; font-weight: 500;
      padding: 2px 8px; border-radius: 999px; white-space: nowrap;
    }
    .badge.ok     { background: var(--ok-bg); color: var(--ok-fg); }
    .badge.warn   { background: var(--warn-bg); color: var(--warn-fg); }
    .badge.err    { background: var(--err-bg); color: var(--err-fg); }
    .badge.blue   { background: var(--blue-bg); color: var(--blue-fg); }
    .badge.purple { background: var(--purple-bg); color: var(--purple-fg); }
    .badge.gpt    { background: var(--ok-bg); color: var(--ok-fg); }
    .badge.muted  { background: var(--muted-bg); color: var(--muted); }

    .stack-bar { height: 7px; border-radius: 999px; background: var(--surface); overflow: hidden; display: flex; margin-top: 11px; }
    .stack-seg { height: 100%; transition: width .35s ease; }
    .legend { display: flex; gap: 12px; flex-wrap: wrap; margin-top: 8px; font-size: 11.5px; color: var(--muted); }
    .dot { width: 7px; height: 7px; border-radius: 50%; display: inline-block; margin-right: 5px; vertical-align: middle; }

    .q-row { display: flex; align-items: center; gap: 6px; margin: 2px 0; }
    .q-label { width: 18px; font-size: 11px; color: var(--muted); flex-shrink: 0; }
    .q-track {
      flex: 1; min-width: 110px; max-width: 170px; height: 7px;
      background: var(--surface); border: 1px solid var(--border); border-radius: 999px; overflow: hidden;
    }
    .q-track.empty { background: var(--err-bg); border-color: rgba(223, 114, 112, 0.45); }
    .q-fill { height: 100%; border-radius: 999px; transition: width .35s ease; }
    .q-fill.high { background: var(--ok-bar); }
    .q-fill.mid  { background: var(--warn-bar); }
    .q-fill.low  { background: var(--err-bar); }
    .q-pct { width: 36px; text-align: right; font-family: ui-monospace, SFMono-Regular, Menlo, monospace; font-size: 11.5px; font-weight: 600; flex-shrink: 0; }
    .q-pct.high { color: var(--ok-fg); }
    .q-pct.mid  { color: var(--warn-fg); }
    .q-pct.low  { color: var(--err-fg); }

    .rst-row { display: flex; align-items: center; gap: 5px; margin: 2px 0; white-space: nowrap; font-family: ui-monospace, SFMono-Regular, Menlo, monospace; font-size: 11px; color: var(--text); }
    .rst-row.idle { opacity: .52; }
    .rst-row.urgent .rst-t { color: var(--err-fg); font-weight: 600; }
    .rst-tag { display: inline-block; width: 15px; height: 15px; line-height: 15px; text-align: center; border-radius: 4px; font-size: 10px; font-weight: 700; flex-shrink: 0; font-family: -apple-system, sans-serif; }
    .rst-tag.c { background: var(--purple-bg); color: var(--purple-fg); }
    .rst-tag.g { background: var(--blue-bg); color: var(--blue-fg); }
    .rst-cd { color: var(--muted); font-size: 10.5px; }

    .two-col { display: grid; grid-template-columns: 1.55fr 1fr; gap: 14px; margin-bottom: 18px; align-items: stretch; }
    .two-col > .card { display: flex; flex-direction: column; }
    @media (max-width: 960px) { .two-col { grid-template-columns: 1fr; } }

    .section-title { font-size: 14px; font-weight: 600; margin: 16px 0 8px; display: flex; align-items: center; justify-content: space-between; gap: 10px; flex-wrap: wrap; color: var(--text); }
    table { width: 100%; border-collapse: collapse; }
    th, td { text-align: left; padding: 6px 10px; border-bottom: 1px solid var(--border-soft); font-size: 12px; vertical-align: middle; }
    th { color: var(--muted); font-weight: 500; font-size: 11.5px; background: var(--surface); padding: 7px 10px; }
    th:first-child { border-radius: 7px 0 0 7px; }
    th:last-child { border-radius: 0 7px 7px 0; }
    tr:last-child td { border-bottom: none; }
    tr:hover td { background: var(--surface); }
    .mono { font-family: ui-monospace, SFMono-Regular, Menlo, monospace; font-size: 11.5px; }
    .small { font-size: 11px; color: var(--muted); }

    .chart-shell { position: relative; flex: 1; display: flex; gap: 8px; min-height: 242px; margin-top: 4px; }
    .chart-yaxis {
      display: flex; flex-direction: column; justify-content: space-between;
      padding: 6px 0 36px; font-size: 10.5px; color: var(--muted);
      font-family: ui-monospace, monospace; text-align: right; min-width: 40px; flex-shrink: 0;
    }
    .chart-scroll {
      flex: 1; overflow: hidden; user-select: none; position: relative;
    }
    .chart-inner {
      position: relative; display: flex; align-items: flex-end; gap: 4px;
      height: 100%; min-height: 242px; padding: 10px 4px 4px; width: 100%;
    }
    .chart-grid {
      position: absolute; left: 0; right: 0; top: 10px; bottom: 38px; pointer-events: none;
      display: flex; flex-direction: column; justify-content: space-between;
    }
    .chart-grid-line { border-top: 1px dashed var(--border-soft); width: 100%; }
    .bar-col {
      flex: 1; min-width: 0; display: flex; flex-direction: column; align-items: center;
      height: 100%; justify-content: flex-end; position: relative; z-index: 1;
      border-radius: 6px; transition: background .12s;
    }
    .bar-col:hover { background: rgba(128, 128, 128, 0.08); }
    .bar-col.day-sep::before {
      content: ""; position: absolute; left: -2px; top: 6px; bottom: 30px;
      border-left: 1px dashed var(--border); pointer-events: none;
    }
    .bar-col:hover .bar-stack:not(.empty) { filter: brightness(1.08); transform: scaleX(1.06); }
    .bar-stack {
      width: 72%; max-width: 34px; min-width: 5px; display: flex; flex-direction: column-reverse;
      border-radius: 4px 4px 0 0; overflow: hidden; background: transparent;
      transition: transform .12s, filter .12s;
    }
    .bar-stack.empty {
      height: 2px !important; background: var(--border-soft); border-radius: 2px; opacity: .75;
    }
    .bar-ai { background: var(--accent-ai); width: 100%; }
    .bar-agy { background: var(--accent-agy); width: 100%; }
    .bar-gpt { background: var(--accent-gpt); width: 100%; }
    .bar-fb { background: var(--accent-fb); width: 100%; }
    .nav-tabs { display: inline-flex; gap: 4px; background: var(--card); border: 1px solid var(--border); border-radius: 10px; padding: 3px; box-shadow: var(--shadow); margin-bottom: 16px; }
    .nav-tabs button { border: none; background: transparent; padding: 6px 14px; border-radius: 7px; font-size: 12.5px; color: var(--muted); cursor: pointer; box-shadow: none; }
    .nav-tabs button.active { background: var(--accent-ai); color: #fff; font-weight: 600; }
    .tab-pane { display: none; }
    .tab-pane.active { display: block; }
    .form-grid { display: grid; grid-template-columns: repeat(auto-fit, minmax(180px, 1fr)); gap: 10px; margin-bottom: 12px; }
    .field label { display: block; font-size: 11.5px; color: var(--muted); margin-bottom: 4px; }
    .field input, .field select { width: 100%; padding: 7px 10px; border-radius: 8px; border: 1px solid var(--border); background: var(--surface); color: var(--text); font-size: 12.5px; outline: none; }
    .field input:focus { border-color: var(--accent-ai); }
    .btn-sm { padding: 3px 8px; font-size: 11px; border-radius: 6px; box-shadow: none; }
    .btn-danger { color: var(--err-fg); border-color: rgba(223,114,112,0.45); }
    .stat-row { display: grid; grid-template-columns: repeat(4, 1fr); gap: 10px; margin-top: 8px; }
    .stat-box { background: var(--surface); border: 1px solid var(--border-soft); border-radius: 9px; padding: 10px 12px; }
    .stat-box .k { font-size: 11px; color: var(--muted); }
    .stat-box .v { font-size: 17px; font-weight: 700; font-family: ui-monospace, monospace; margin-top: 3px; }
    .switch-row { display: flex; align-items: center; justify-content: space-between; gap: 12px; padding: 10px 0; border-bottom: 1px solid var(--border-soft); }
    .switch-row:last-child { border-bottom: none; }
    .err-chips { display: flex; gap: 6px; flex-wrap: wrap; margin-top: 10px; }
    .bar-x { font-size: 10px; color: var(--muted); margin-top: 6px; font-family: ui-monospace, monospace; height: 14px; line-height: 14px; white-space: nowrap; overflow: visible; }
    .bar-date { font-size: 9.5px; color: var(--muted); opacity: .82; font-family: ui-monospace, monospace; height: 12px; line-height: 12px; white-space: nowrap; overflow: visible; }

    .chart-head-right { display: flex; align-items: center; gap: 10px; flex-wrap: wrap; }
    .seg-mini {
      display: none; background: var(--surface); border: 1px solid var(--border);
      border-radius: 7px; padding: 2px;
    }
    .seg-mini.show { display: inline-flex; }
    .seg-mini button {
      border: none; background: transparent; padding: 2px 8px; border-radius: 5px;
      font-size: 11px; color: var(--muted); cursor: pointer; box-shadow: none;
    }
    .seg-mini button.active { background: var(--card); color: var(--text); font-weight: 600; box-shadow: 0 1px 2px rgba(0, 0, 0, 0.08); }

    .custom-range-bar {
      display: none; margin-bottom: 16px; padding: 11px 16px; border-radius: 11px;
      background: var(--card); border: 1px solid var(--border); font-size: 12.5px; box-shadow: var(--shadow);
      align-items: center; justify-content: space-between; flex-wrap: wrap; gap: 10px;
    }
    .custom-range-bar.show { display: flex; }
    .custom-inputs { display: flex; align-items: center; gap: 8px; flex-wrap: wrap; }
    .custom-inputs input[type="datetime-local"] {
      background: var(--surface); color: var(--text); border: 1px solid var(--border);
      border-radius: 8px; padding: 5px 9px; font-size: 12px;
      font-family: ui-monospace, SFMono-Regular, Menlo, monospace; outline: none;
    }
    .custom-inputs input[type="datetime-local"]:focus { border-color: var(--accent-ai); }
    .quick-chips { display: flex; align-items: center; gap: 6px; flex-wrap: wrap; }
    .chip-btn {
      padding: 4px 9px; border-radius: 7px; font-size: 11.5px; background: var(--surface);
      border: 1px solid var(--border); color: var(--muted); cursor: pointer; box-shadow: none;
    }
    .chip-btn:hover { color: var(--text); border-color: var(--muted); }

    .chart-tooltip {
      position: fixed; z-index: 999; pointer-events: none;
      background: var(--card); border: 1px solid var(--border); color: var(--text);
      padding: 8px 11px; border-radius: 9px; font-size: 12px;
      box-shadow: 0 6px 20px rgba(0, 0, 0, 0.16);
      opacity: 0; transform: translate(-50%, -100%) translateY(-8px);
      transition: opacity .12s ease; white-space: nowrap;
    }
    .chart-tooltip.show { opacity: 1; }
    .tt-title { font-weight: 600; margin-bottom: 4px; font-family: ui-monospace, monospace; }
    .tt-line { display: flex; justify-content: space-between; gap: 14px; font-size: 11.5px; color: var(--muted); }
    .tt-line b { color: var(--text); font-family: ui-monospace, monospace; }

    .m-list { flex: 1; display: flex; flex-direction: column; justify-content: space-between; gap: 10px; margin-top: 8px; }
    .m-head { display: flex; justify-content: space-between; align-items: center; font-size: 12px; margin-bottom: 5px; gap: 8px; }
    .m-track { height: 7px; background: var(--surface); border-radius: 999px; overflow: hidden; }
    .m-fill { height: 100%; border-radius: 999px; }

    .copy-row { display: flex; align-items: center; justify-content: space-between; gap: 10px; padding: 7px 0; border-bottom: 1px solid var(--border-soft); }
    .copy-row:last-child { border-bottom: none; }
    .copy-row button { padding: 4px 10px; font-size: 11.5px; box-shadow: none; }

    .toast {
      position: fixed; bottom: 24px; right: 24px; background: var(--text); color: var(--card);
      padding: 9px 15px; border-radius: 9px; font-size: 12.5px;
      opacity: 0; pointer-events: none; transition: opacity .2s;
    }
    .toast.show { opacity: 1; }
    .ping-bar {
      display: none; margin-bottom: 16px; padding: 11px 16px; border-radius: 11px;
      background: var(--card); border: 1px solid var(--border); font-size: 12.5px; box-shadow: var(--shadow);
    }
    .ping-bar.show { display: flex; justify-content: space-between; flex-wrap: wrap; gap: 12px; }

    .notice-card {
      display: none; margin-bottom: 16px; padding: 12px 16px; border-radius: 12px;
      background: var(--card); border: 1px solid var(--border); box-shadow: var(--shadow);
    }
    .notice-card.show { display: block; }
    .notice-head {
      display: flex; align-items: center; justify-content: space-between; gap: 10px;
      flex-wrap: wrap; margin-bottom: 8px;
    }
    .notice-head-left { display: flex; align-items: center; gap: 8px; font-size: 12.5px; font-weight: 600; color: var(--text); }
    .notice-head-right { display: flex; align-items: center; gap: 10px; font-size: 11.5px; color: var(--muted); flex-wrap: wrap; }
    .notice-list { display: flex; flex-direction: column; gap: 6px; }
    .notice-item {
      display: flex; align-items: flex-start; gap: 8px; font-size: 12px; line-height: 1.45;
      padding: 6px 10px; border-radius: 8px; background: var(--surface);
    }
    .notice-item.early { background: var(--blue-bg); }
    .notice-item.reset { background: var(--ok-bg); }
    .notice-item.official { background: var(--warn-bg); }
    .notice-item.danger { background: var(--err-bg); border: 1px solid rgba(223, 114, 112, 0.35); }
    .notice-item.update { background: var(--blue-bg); border: 1px solid rgba(79, 127, 217, 0.25); }
    .notice-link { color: var(--accent-ai); text-decoration: none; font-weight: 500; margin-left: 6px; white-space: nowrap; }
    .notice-link:hover { text-decoration: underline; }
    .notice-body { flex: 1; min-width: 0; color: var(--text); }
    .notice-meta { font-size: 11px; color: var(--muted); font-family: ui-monospace, monospace; white-space: nowrap; flex-shrink: 0; }
    .notice-toggle {
      background: transparent; border: none; box-shadow: none; padding: 2px 6px;
      font-size: 11.5px; color: var(--accent-ai); cursor: pointer;
    }
    .notice-toggle:hover { background: var(--surface); border-color: transparent; }
  </style>
</head>
<body>
  <div class="container">
    <header>
      <div>
        <h1>AI 反代控制台</h1>
        <div class="subtitle">
          <span class="badge ok" id="hostBadge">● 24/7 常驻中枢</span>
          <span id="localRouterBadges" style="display:none;gap:6px;flex-wrap:wrap;align-items:center;"></span>
          <span class="badge ok" id="warmupBadge" title="已关闭自动心跳，仅被动监测版本更新、客户端指纹落后与账号风控">● 安全监测中（零心跳）</span>
          <span class="badge muted" id="pkStatusBadge">Passkey 检测中</span>
          <span>上次更新：<span id="ts">加载中...</span></span>
        </div>
      </div>
      <div class="actions">
        <div class="seg" id="rangeSeg">
          <button class="active" data-range="24h" onclick="setRange('24h', this)">近 24h</button>
          <button data-range="3d" onclick="setRange('3d', this)">近 3 天</button>
          <button data-range="7d" onclick="setRange('7d', this)">近 7 天</button>
          <button data-range="30d" onclick="setRange('30d', this)">近 30 天</button>
          <button data-range="today" onclick="setRange('today', this)">今日</button>
          <button data-range="custom" onclick="setRange('custom', this)">自定义</button>
        </div>
        <button onclick="bindPasskey()" id="bindPkBtn">🔑 绑定指纹</button>
        <button onclick="runPing()" id="pingBtn">实测连通</button>
        <button class="primary" onclick="loadData(true)" id="refreshBtn">刷新额度</button>
        <button onclick="toggleTheme()" title="切换浅色/深色">◐</button>
        <button onclick="logout()" id="logoutBtn" title="退出锁定">🔒</button>
      </div>
    </header>

    <div class="nav-tabs" id="mainTabs">
      <button class="active" data-tab="overview" onclick="switchTab('overview', this)">📊 总览监控</button>
      <button data-tab="keys" onclick="switchTab('keys', this)">🔑 虚拟 Key 管理</button>
      <button data-tab="ops" onclick="switchTab('ops', this)">🛠️ 运维与配置</button>
    </div>

    <div class="tab-pane active" id="tab-overview">

    <div class="custom-range-bar" id="customRangeBar">
      <div class="custom-inputs">
        <span class="small" style="font-weight:500;">自定义时段</span>
        <input type="datetime-local" id="customFrom" />
        <span class="small">至</span>
        <input type="datetime-local" id="customTo" />
        <button class="primary" style="padding:5px 12px;font-size:12px;" onclick="applyCustomRange()">查询</button>
      </div>
      <div class="quick-chips">
        <span class="small">快捷：</span>
        <button class="chip-btn" onclick="quickCustom('6h')">近 6h</button>
        <button class="chip-btn" onclick="quickCustom('12h')">近 12h</button>
        <button class="chip-btn" onclick="quickCustom('48h')">近 48h</button>
        <button class="chip-btn" onclick="quickCustom('yesterday')">昨天全天</button>
        <button class="chip-btn" onclick="quickCustom('14d')">近 14 天</button>
      </div>
    </div>

    <div class="ping-bar" id="pingBar"></div>
    <div class="notice-card" id="noticeCard"></div>

    <div class="kpi-grid">
      <div class="card">
        <div class="card-title"><span>总 Token 消耗</span><span class="badge blue" id="rangeLabel">近 24h</span></div>
        <div class="big" id="kpiTotalTokens">--</div>
        <div class="stack-bar" id="tokenStackBar"></div>
        <div class="legend" id="tokenLegend"></div>
      </div>

      <div class="card">
        <div class="card-title"><span>请求数与成功率</span><span class="badge ok" id="kpiActiveBadge">空闲</span></div>
        <div class="big" id="kpiReqs">--</div>
        <div class="q-row" style="margin-top:10px;">
          <div class="q-track" style="max-width:none;"><div class="q-fill high" id="succBar" style="width:0%"></div></div>
          <span class="q-pct high" id="kpiSuccRate">--%</span>
        </div>
        <div class="sub-metric"><span id="kpiSuccDetail">成功 -- · 失败 -- · 限流 --</span></div>
      </div>

      <div class="card">
        <div class="card-title"><span>三通道负载分布</span><span class="badge muted" id="kpiModelSummary">-- 模型</span></div>
        <div class="big" id="kpiChannelRatio">--</div>
        <div class="stack-bar" id="channelStackBar"></div>
        <div class="legend" id="channelLegend"></div>
      </div>

      <div class="card">
        <div class="card-title"><span>等效省下官方 API 费</span><span class="badge ok">估算</span></div>
        <div class="big" style="color:var(--ok-fg);" id="kpiCost">$--</div>
        <div class="sub-metric" style="margin-top:10px;">
          <span>AGY 官方计价：<b id="kpiAgyCost" style="color:var(--text)">$--</b></span>
        </div>
        <div class="sub-metric">
          <span>AI Studio 估算：<b id="kpiAiCost" style="color:var(--text)">$--</b></span>
        </div>
      </div>
    </div>

    <div class="two-col">
      <div class="card">
        <div class="card-title">
          <span style="font-size:13.5px;font-weight:600;color:var(--text);"><span id="chartTitle">Token 消耗趋势</span> <span class="small" style="font-weight:400;margin-left:6px;" id="chartHint">(近 24h · 按 1 小时)</span></span>
          <span class="chart-head-right">
            <span class="seg-mini" id="granSeg">
              <button id="granSubBtn" data-gran="sub" onclick="setGranularity('sub')">3h</button>
              <button id="granDayBtn" data-gran="day" onclick="setGranularity('day')">按天</button>
            </span>
            <span class="small"><span class="dot" style="background:var(--accent-ai)"></span>AI Studio &nbsp; <span class="dot" style="background:var(--accent-agy)"></span>AGY &nbsp; <span class="dot" style="background:var(--accent-gpt)"></span>GPT &nbsp; <span class="dot" style="background:var(--accent-fb)"></span>兜底</span>
          </span>
        </div>
        <div class="chart-shell">
          <div class="chart-yaxis" id="chartYAxis"><span>--</span><span>--</span><span>0</span></div>
          <div class="chart-scroll" id="chartScroll">
            <div class="chart-inner" id="hourlyChart"></div>
          </div>
        </div>
      </div>

      <div class="card">
        <div class="card-title">
          <span style="font-size:13.5px;font-weight:600;color:var(--text);">热门模型排行</span>
          <span class="small">全通道按总 Token</span>
        </div>
        <div class="m-list" id="topModels"></div>
      </div>
    </div>

    <div class="two-col">
      <div class="card">
        <div class="card-title">
          <span style="font-size:13.5px;font-weight:600;color:var(--text);">网关延迟与状态分布</span>
          <span class="small" id="latSampleHint">聚合网关 SQLite 采样</span>
        </div>
        <div class="stat-row">
          <div class="stat-box"><div class="k">TTFT P50</div><div class="v" id="latTtft50">--</div></div>
          <div class="stat-box"><div class="k">TTFT P95</div><div class="v" id="latTtft95">--</div></div>
          <div class="stat-box"><div class="k">耗时 P50</div><div class="v" id="latDur50">--</div></div>
          <div class="stat-box"><div class="k">耗时 P95</div><div class="v" id="latDur95">--</div></div>
        </div>
        <div class="err-chips" id="errCodeChips"><span class="small">该时段暂无异常状态码</span></div>
      </div>
      <div class="card">
        <div class="card-title">
          <span style="font-size:13.5px;font-weight:600;color:var(--text);">按虚拟 Key 用量排行</span>
          <span class="small">聚合网关统计</span>
        </div>
        <div class="m-list" id="topKeys"><div class="small" style="padding:18px 0;text-align:center;">暂无 Key 调用记录</div></div>
      </div>
    </div>

    <div class="section-title">
      <span id="poolTitle">账号池实时配额（保留红线 5%）</span>
      <span class="small">
        <span class="dot" style="background:var(--ok-bar)"></span>充裕 (&gt;50%) &nbsp;
        <span class="dot" style="background:var(--warn-bar)"></span>适中 (15~50%) &nbsp;
        <span class="dot" style="background:var(--err-bar)"></span>偏低 / 耗尽 (≤15%)
      </span>
    </div>
    <div class="card" style="padding: 10px 12px; overflow-x: auto;">
      <table>
        <thead>
          <tr>
            <th>账号</th>
            <th style="width:1%;white-space:nowrap;">档位</th>
            <th>状态</th>
            <th>AGY Claude (3p 剩余)</th>
            <th>AGY Gemini (剩余)</th>
            <th>本期用量</th>
            <th>5h 重置</th>
            <th>每周重置</th>
          </tr>
        </thead>
        <tbody id="acctBody">
          <tr><td colspan="8" class="small" style="text-align:center;padding:20px;">正在读取账号池数据...</td></tr>
        </tbody>
      </table>
    </div>

    <div class="section-title">
      <span id="gptPoolTitle">GPT / Codex 账号池实时配额</span>
      <span class="small" id="gptPoolMeta">CLIProxyAPI · 24/7 常驻</span>
    </div>
    <div class="card" style="padding: 10px 12px; overflow-x: auto;">
      <table>
        <thead>
          <tr>
            <th>账号</th>
            <th style="width:1%;white-space:nowrap;">套餐 / 到期</th>
            <th>状态</th>
            <th>GPT 5h 额度 (剩余)</th>
            <th>GPT 每周额度 (剩余)</th>
            <th>近期请求</th>
            <th>5h 重置</th>
            <th>每周重置</th>
          </tr>
        </thead>
        <tbody id="gptBody">
          <tr><td colspan="8" class="small" style="text-align:center;padding:16px;">正在读取 GPT 账号数据...</td></tr>
        </tbody>
      </table>
    </div>

    <div class="section-title">
      <span>快捷接入地址</span>
    </div>
    <div class="two-col" style="margin-bottom:0;">
      <div class="card">
        <div class="card-title"><span>公网隧道地址（任意设备免翻墙）</span><span class="badge blue">Cloudflare</span></div>
        <div id="pubCopyRows"></div>
        <div class="copy-row"><span class="mono" id="keyMask">API Key</span><button onclick="copyKey()">复制主 Key</button></div>
      </div>
      <div class="card">
        <div class="card-title"><span>本机智能路由（本机 LAN 直连 · 出门自动切公网）</span><span class="badge ok">低延迟</span></div>
        <div class="copy-row"><span class="mono">http://127.0.0.1:2049/v1</span><button onclick="copyText('http://127.0.0.1:2049/v1')">复制三池聚合口</button></div>
        <div class="copy-row"><span class="mono">http://127.0.0.1:2048/v1</span><button onclick="copyText('http://127.0.0.1:2048/v1')">复制 AI Studio</button></div>
        <div class="copy-row"><span class="mono">http://127.0.0.1:8017/v1</span><button onclick="copyText('http://127.0.0.1:8017/v1')">复制 Antigravity</button></div>
        <div class="copy-row"><span class="mono">http://127.0.0.1:8317/v1</span><button onclick="copyText('http://127.0.0.1:8317/v1')">复制 GPT / Codex</button></div>
        <div class="copy-row"><span class="small">动态并发调度 · 多 Key 限流 · SQLite 全通道记账 · 外部兜底上游</span></div>
      </div>
    </div>
    </div><!-- /tab-overview -->

    <div class="tab-pane" id="tab-keys">
      <div class="card" style="margin-bottom:16px;">
        <div class="card-title"><span style="font-size:13.5px;font-weight:600;color:var(--text);">新建虚拟 API Key（支持按应用/成员独立限流与模型白名单）</span></div>
        <div class="form-grid">
          <div class="field"><label>名称（如 Cursor / 翻译 / 朋友A）</label><input id="nkName" placeholder="Cursor IDE" /></div>
          <div class="field"><label>允许模型前缀（* 为全部，逗号分隔）</label><input id="nkModels" value="*" placeholder="gpt-*,gemini-3*" /></div>
          <div class="field"><label>每分钟限流 RPM（0 不限）</label><input id="nkRpm" type="number" value="0" min="0" /></div>
          <div class="field"><label>每日请求上限（0 不限）</label><input id="nkDailyReq" type="number" value="0" min="0" /></div>
          <div class="field"><label>每日 Token 上限（0 不限）</label><input id="nkDailyTok" type="number" value="0" min="0" /></div>
          <div class="field"><label>备注</label><input id="nkNote" placeholder="可选备注" /></div>
        </div>
        <button class="primary" onclick="createVirtualKey()">+ 生成新虚拟 Key</button>
      </div>

      <div class="card" style="padding:10px 12px;overflow-x:auto;">
        <table>
          <thead>
            <tr>
              <th>名称 / 备注</th>
              <th>Key（点击复制）</th>
              <th>状态</th>
              <th>允许模型</th>
              <th>限流策略</th>
              <th>今日用量</th>
              <th>最近使用</th>
              <th>操作</th>
            </tr>
          </thead>
          <tbody id="keysBody"><tr><td colspan="8" class="small" style="text-align:center;padding:18px;">加载中...</td></tr></tbody>
        </table>
      </div>
    </div><!-- /tab-keys -->

    <div class="tab-pane" id="tab-ops">
      <div class="two-col">
        <div class="card">
          <div class="card-title"><span style="font-size:13.5px;font-weight:600;color:var(--text);">🛡️ 安全与主动告警推送</span><span class="badge muted" id="notifyBadge">未启用</span></div>
          <div class="switch-row">
            <div>
              <div style="font-size:12.5px;font-weight:600;">Passkey 独占模式（关闭公网密码登录）</div>
              <div class="small">开启前请确保已绑定至少 1 个可用的 Touch ID / Face ID / Windows Hello</div>
            </div>
            <input type="checkbox" id="setPkOnly" style="width:18px;height:18px;cursor:pointer;" />
          </div>
          <div class="switch-row">
            <div>
              <div style="font-size:12.5px;font-weight:600;">启用主动告警推送</div>
              <div class="small">账号异常、订阅临期、内核新版、429 激增时自动推送（去重防刷屏）</div>
            </div>
            <input type="checkbox" id="setNotifyEn" style="width:18px;height:18px;cursor:pointer;" />
          </div>
          <div class="form-grid" style="margin-top:12px;">
            <div class="field"><label>Bark 推送地址（iPhone）</label><input id="setBark" placeholder="https://api.day.app/YOUR_KEY" /></div>
            <div class="field"><label>冷却去重时间（分钟）</label><input id="setCooldown" type="number" value="360" min="5" /></div>
            <div class="field"><label>Telegram Bot Token</label><input id="setTgTok" placeholder="123456:ABC..." /></div>
            <div class="field"><label>Telegram Chat ID</label><input id="setTgChat" placeholder="123456789" /></div>
            <div class="field"><label>飞书机器人 Webhook</label><input id="setFeishu" placeholder="https://open.feishu.cn/..." /></div>
            <div class="field"><label>钉钉机器人 Webhook</label><input id="setDing" placeholder="https://oapi.dingtalk.com/..." /></div>
          </div>
          <div style="display:flex;gap:8px;flex-wrap:wrap;">
            <button class="primary" onclick="saveOpsSettings()">保存安全与推送配置</button>
            <button onclick="testNotify()">🔔 发送测试推送</button>
          </div>
        </div>

        <div class="card">
          <div class="card-title"><span style="font-size:13.5px;font-weight:600;color:var(--text);">🔌 可插拔外部兜底上游</span><span class="small">主备池全 429 / 故障时自动溢流</span></div>
          <div class="form-grid">
            <div class="field"><label>名称（如 OpenRouter / DeepSeek / Ollama）</label><input id="fbName" placeholder="OpenRouter" /></div>
            <div class="field"><label>Base URL</label><input id="fbUrl" placeholder="https://openrouter.ai/api/v1" /></div>
            <div class="field"><label>API Key</label><input id="fbKey" type="password" placeholder="sk-..." /></div>
            <div class="field"><label>匹配模型前缀（* 为全部）</label><input id="fbPrefixes" value="*" placeholder="gpt-*,gemini-*" /></div>
          </div>
          <button class="primary" onclick="addFallback()" style="margin-bottom:12px;">+ 添加兜底上游</button>
          <div id="fbList" class="small">加载中...</div>
        </div>
      </div>

      <div class="section-title">
        <span>📜 网关请求与错误日志（SQLite）</span>
        <span style="display:flex;gap:8px;align-items:center;">
          <label class="small" style="display:inline-flex;align-items:center;gap:5px;cursor:pointer;">
            <input type="checkbox" id="logErrOnly" checked onchange="loadOpsLogs()" /> 仅显示异常请求
          </label>
          <button class="btn-sm" onclick="loadOpsLogs()">刷新日志</button>
        </span>
      </div>
      <div class="card" style="padding:10px 12px;overflow-x:auto;">
        <table>
          <thead>
            <tr>
              <th>时间</th>
              <th>虚拟 Key</th>
              <th>通道</th>
              <th>模型</th>
              <th>状态码</th>
              <th>TTFT / 耗时</th>
              <th>Token</th>
              <th>报错摘要</th>
            </tr>
          </thead>
          <tbody id="logsBody"><tr><td colspan="8" class="small" style="text-align:center;padding:16px;">点击刷新加载日志</td></tr></tbody>
        </table>
      </div>
    </div><!-- /tab-ops -->
  </div>
  <div class="toast" id="toast">已复制</div>
  <div class="chart-tooltip" id="chartTooltip"></div>

  <script>
    const API_BASE = location.pathname.startsWith('/_dashboard') ? '/_dashboard/proxy' : '';
    let currentRange = '24h';
    let customFromISO = '';
    let customToISO = '';
    let chartGranularity = 'auto';
    let lastDashboardData = null;
    let cachedApiKey = '';

    function switchTab(tab, btn) {
      document.querySelectorAll('#mainTabs button').forEach(b => b.classList.remove('active'));
      if (btn) btn.classList.add('active');
      document.querySelectorAll('.tab-pane').forEach(p => p.classList.remove('active'));
      const el = document.getElementById('tab-' + tab);
      if (el) el.classList.add('active');
      if (tab === 'keys') loadVirtualKeys();
      if (tab === 'ops') { loadOpsSettings(); loadFallbacks(); loadOpsLogs(); }
    }

    (function initTheme() {
      if (localStorage.getItem('proxy_dash_theme') === 'dark') {
        document.documentElement.setAttribute('data-theme', 'dark');
      }
    })();
    function toggleTheme() {
      const isDark = document.documentElement.getAttribute('data-theme') === 'dark';
      if (isDark) {
        document.documentElement.removeAttribute('data-theme');
        localStorage.setItem('proxy_dash_theme', 'light');
      } else {
        document.documentElement.setAttribute('data-theme', 'dark');
        localStorage.setItem('proxy_dash_theme', 'dark');
      }
    }
    function showToast(msg) {
      const t = document.getElementById('toast');
      t.textContent = msg;
      t.classList.add('show');
      setTimeout(() => t.classList.remove('show'), 2200);
    }
    function copyText(txt) {
      navigator.clipboard.writeText(txt).then(() => showToast('已复制: ' + txt.slice(0, 36)));
    }
    function copyKey() {
      if (cachedApiKey) copyText(cachedApiKey);
    }
    function b64uToBuf(s) {
      const pad = '='.repeat((4 - s.length % 4) % 4);
      const bin = atob(s.replace(/-/g, '+').replace(/_/g, '/') + pad);
      const bytes = new Uint8Array(bin.length);
      for (let i = 0; i < bin.length; i++) bytes[i] = bin.charCodeAt(i);
      return bytes.buffer;
    }
    function bufToB64u(buf) {
      const bytes = new Uint8Array(buf);
      let bin = '';
      for (let i = 0; i < bytes.length; i++) bin += String.fromCharCode(bytes[i]);
      return btoa(bin).replace(/\+/g, '-').replace(/\//g, '_').replace(/=+$/, '');
    }

    async function bindPasskey() {
      if (!window.PublicKeyCredential) {
        showToast('当前浏览器不支持 Passkey');
        return;
      }
      const btn = document.getElementById('bindPkBtn');
      btn.disabled = true;
      try {
        const r1 = await fetch('/auth/passkey/register/begin', { method: 'POST' });
        const d1 = await r1.json();
        if (!r1.ok) throw new Error(d1.error || '发起绑定失败');
        const pub = d1.options.publicKey;
        pub.challenge = b64uToBuf(pub.challenge);
        pub.user.id = b64uToBuf(pub.user.id);
        if (pub.excludeCredentials) {
          pub.excludeCredentials = pub.excludeCredentials.map(c => ({ ...c, id: b64uToBuf(c.id) }));
        }
        const cred = await navigator.credentials.create({ publicKey: pub });
        const payload = {
          id: cred.id,
          rawId: bufToB64u(cred.rawId),
          type: cred.type,
          response: {
            attestationObject: bufToB64u(cred.response.attestationObject),
            clientDataJSON: bufToB64u(cred.response.clientDataJSON),
          }
        };
        const label = navigator.platform || 'Apple Passkey';
        const r2 = await fetch('/auth/passkey/register/finish?challenge_id=' + encodeURIComponent(d1.challenge_id) + '&label=' + encodeURIComponent(label), {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify(payload)
        });
        const d2 = await r2.json();
        if (!r2.ok) throw new Error(d2.error || '保存 Passkey 失败');
        showToast('🎉 指纹 / Passkey 绑定成功！下次可直接按指纹登录');
        loadData(false);
      } catch (e) {
        if (e.name !== 'NotAllowedError') showToast('绑定失败: ' + e.message);
      } finally {
        btn.disabled = false;
      }
    }

    async function logout() {
      await fetch('/auth/logout', { method: 'POST' });
      location.reload();
    }

    function fmtNum(n) {
      n = Number(n || 0);
      if (n >= 1e6) return (n / 1e6).toFixed(2) + 'M';
      if (n >= 1e3) return (n / 1e3).toFixed(1) + 'K';
      return String(Math.round(n));
    }
    function fmtTime(iso) {
      if (!iso) return '-';
      try {
        const d = new Date(iso);
        return pad2(d.getMonth()+1) + '/' + pad2(d.getDate()) + ' ' + pad2(d.getHours()) + ':' + pad2(d.getMinutes());
      } catch { return iso; }
    }
    function fmtCountdown(d) {
      const diffMs = d.getTime() - Date.now();
      if (diffMs <= 60000) return '即将';
      const mins = Math.floor(diffMs / 60000);
      if (mins < 60) return mins + 'm';
      const hrs = Math.floor(mins / 60);
      if (hrs < 24) return hrs + 'h' + pad2(mins % 60) + 'm';
      const days = Math.floor(hrs / 24);
      return days + 'd' + (hrs % 24) + 'h';
    }
    function fmtResetClock(iso, isWeekly) {
      if (!iso) return '';
      const d = new Date(iso);
      if (isNaN(d.getTime())) return '';
      if (isWeekly) {
        return pad2(d.getMonth()+1) + '/' + pad2(d.getDate()) + ' ' + pad2(d.getHours()) + ':' + pad2(d.getMinutes());
      }
      const now = new Date();
      const sameDay = d.getFullYear() === now.getFullYear() && d.getMonth() === now.getMonth() && d.getDate() === now.getDate();
      const tom = new Date(now.getFullYear(), now.getMonth(), now.getDate() + 1);
      const isTom = d.getFullYear() === tom.getFullYear() && d.getMonth() === tom.getMonth() && d.getDate() === tom.getDate();
      const hm = pad2(d.getHours()) + ':' + pad2(d.getMinutes());
      if (sameDay) return hm;
      if (isTom) return '明 ' + hm;
      return pad2(d.getMonth()+1) + '/' + pad2(d.getDate()) + ' ' + hm;
    }
    function resetRow(qObj, isWeekly, prefix='Gemini') {
      if (!qObj || !qObj.reset_time) return '';
      const d = new Date(qObj.reset_time);
      if (isNaN(d.getTime())) return '';
      const frac = Number(qObj.remaining_fraction ?? 1);
      const isExhausted = frac <= 0.01;
      const isFull = frac >= 0.999;
      const cls = isExhausted ? ' urgent' : (isFull ? ' idle' : '');
      const clock = fmtResetClock(qObj.reset_time, isWeekly);
      const cd = fmtCountdown(d);
      const fullTip = prefix + (isWeekly ? ' 每周' : ' 5h') +
        '重置：' + d.toLocaleString('zh-CN') + (isFull ? '（当前满额）' : '');
      return '<div class="rst-row' + cls + '" title="' + fullTip + '">' +
        '<span class="rst-t">' + clock + '</span>' +
        '<span class="rst-cd">(' + cd + ')</span>' +
      '</div>';
    }
    function meterRow(label, frac, resetIso) {
      if (frac === null || frac === undefined) return '';
      const pct = Math.max(0, Math.min(100, Math.round(frac * 100)));
      const cls = pct > 50 ? 'high' : (pct > 15 ? 'mid' : 'low');
      const trackCls = pct === 0 ? 'q-track empty' : 'q-track';
      const fillW = pct === 0 ? 0 : Math.max(4, pct);
      const tip = resetIso ? (' title="重置时间: ' + fmtTime(resetIso) + '"') : '';
      return '<div class="q-row"' + tip + '>' +
        '<span class="q-label">' + label + '</span>' +
        '<div class="' + trackCls + '"><div class="q-fill ' + cls + '" style="width:' + fillW + '%"></div></div>' +
        '<span class="q-pct ' + cls + '">' + pct + '%</span>' +
      '</div>';
    }
    function pad2(n) { return String(n).padStart(2, '0'); }
    function toLocalInputVal(d) {
      return d.getFullYear() + '-' + pad2(d.getMonth()+1) + '-' + pad2(d.getDate()) + 'T' + pad2(d.getHours()) + ':' + pad2(d.getMinutes());
    }
    function fmtShortDateTime(d) {
      return pad2(d.getMonth()+1) + '/' + pad2(d.getDate()) + ' ' + pad2(d.getHours()) + ':' + pad2(d.getMinutes());
    }
    function buildRangeQuery() {
      if (currentRange === 'custom' && customFromISO && customToISO) {
        return 'range=custom&from=' + encodeURIComponent(customFromISO) + '&to=' + encodeURIComponent(customToISO);
      }
      if (currentRange === 'today') {
        const mid = new Date();
        mid.setHours(0, 0, 0, 0);
        return 'range=today&from=' + encodeURIComponent(mid.toISOString());
      }
      return 'range=' + encodeURIComponent(currentRange);
    }
    function rangeDisplayLabel() {
      const labels = { '24h': '近 24h', '3d': '近 3 天', '7d': '近 7 天', '30d': '近 30 天', today: '今日' };
      if (currentRange === 'custom' && customFromISO && customToISO) {
        return fmtShortDateTime(new Date(customFromISO)) + ' ~ ' + fmtShortDateTime(new Date(customToISO));
      }
      return labels[currentRange] || currentRange;
    }
    function setRange(r, btn) {
      currentRange = r;
      chartGranularity = 'auto';
      document.querySelectorAll('#rangeSeg button').forEach(b => b.classList.remove('active'));
      if (btn) btn.classList.add('active');
      const bar = document.getElementById('customRangeBar');
      if (r === 'custom') {
        bar.classList.add('show');
        const fEl = document.getElementById('customFrom');
        const tEl = document.getElementById('customTo');
        if (!fEl.value || !tEl.value) {
          const now = new Date();
          const f = new Date(now.getTime() - 24 * 3600 * 1000);
          fEl.value = toLocalInputVal(f);
          tEl.value = toLocalInputVal(now);
          customFromISO = f.toISOString();
          customToISO = now.toISOString();
        }
        document.getElementById('rangeLabel').textContent = rangeDisplayLabel();
        loadData(false);
        return;
      }
      bar.classList.remove('show');
      document.getElementById('rangeLabel').textContent = rangeDisplayLabel();
      loadData(false);
    }
    function quickCustom(preset) {
      const now = new Date();
      let f, t = now;
      if (preset === 'yesterday') {
        t = new Date(now.getFullYear(), now.getMonth(), now.getDate(), 0, 0, 0, 0);
        f = new Date(t.getTime() - 24 * 3600 * 1000);
      } else {
        const hrs = { '6h': 6, '12h': 12, '48h': 48, '14d': 14 * 24 }[preset] || 24;
        f = new Date(now.getTime() - hrs * 3600 * 1000);
      }
      document.getElementById('customFrom').value = toLocalInputVal(f);
      document.getElementById('customTo').value = toLocalInputVal(t);
      applyCustomRange();
    }
    function applyCustomRange() {
      const fVal = document.getElementById('customFrom').value;
      const tVal = document.getElementById('customTo').value;
      if (!fVal || !tVal) { showToast('请选择开始与结束时间'); return; }
      const f = new Date(fVal);
      const t = new Date(tVal);
      if (isNaN(f.getTime()) || isNaN(t.getTime()) || t <= f) {
        showToast('结束时间必须晚于开始时间');
        return;
      }
      currentRange = 'custom';
      chartGranularity = 'auto';
      customFromISO = f.toISOString();
      customToISO = t.toISOString();
      document.getElementById('rangeLabel').textContent = rangeDisplayLabel();
      loadData(false);
    }
    function setGranularity(g) {
      chartGranularity = g;
      if (lastDashboardData) renderHourlyChart(lastDashboardData);
    }

    function estimateAIStudioCost(aiUsage) {
      const models = aiUsage?.groups?.model || [];
      let est = 0;
      for (const m of models) {
        const k = (m.key || '').toLowerCase();
        const inp = (m.input_tokens || 0) / 1e6;
        const out = ((m.reply_tokens || 0) + (m.reasoning_tokens || 0)) / 1e6;
        if (k.includes('lite')) est += inp * 0.10 + out * 0.40;
        else if (k.includes('flash')) est += inp * 0.30 + out * 2.50;
        else est += inp * 1.25 + out * 10.0;
      }
      return Math.max(est, aiUsage?.cost || 0);
    }

    function renderKPIs(d) {
      const aiT = d.aistudio_usage?.totals || {};
      const agyT = d.agy_usage?.totals || {};
      const pm = d.pool_metrics || {};
      const pmGpt = pm.by_backend?.gpt || {};
      const pmFb = pm.by_backend?.fallback || {};

      const inp = (aiT.input_tokens || 0) + (agyT.input_tokens || 0) + (pmGpt.input_tokens || 0) + (pmFb.input_tokens || 0);
      const reason = (aiT.reasoning_tokens || 0) + (agyT.reasoning_tokens || 0) + (pmGpt.reasoning_tokens || 0) + (pmFb.reasoning_tokens || 0);
      const reply = (aiT.reply_tokens || 0) + (agyT.reply_tokens || 0) + (pmGpt.output_tokens || 0) + (pmFb.output_tokens || 0);
      const aiTok = aiT.total_tokens || 0;
      const agyTok = agyT.total_tokens || 0;
      const gptTok = pmGpt.total_tokens || 0;
      const fbTok = pmFb.total_tokens || 0;
      const totalTok = aiTok + agyTok + gptTok + fbTok;

      document.getElementById('kpiTotalTokens').textContent = fmtNum(totalTok);
      const denom = Math.max(1, inp + reason + reply);
      document.getElementById('tokenStackBar').innerHTML =
        '<div class="stack-seg" style="width:' + (inp/denom*100).toFixed(1) + '%;background:var(--accent-ai)"></div>' +
        '<div class="stack-seg" style="width:' + (reason/denom*100).toFixed(1) + '%;background:var(--accent-agy)"></div>' +
        '<div class="stack-seg" style="width:' + (reply/denom*100).toFixed(1) + '%;background:var(--accent-out)"></div>';
      document.getElementById('tokenLegend').innerHTML =
        '<span><span class="dot" style="background:var(--accent-ai)"></span>输入 ' + fmtNum(inp) + '</span>' +
        '<span><span class="dot" style="background:var(--accent-agy)"></span>思考 ' + fmtNum(reason) + '</span>' +
        '<span><span class="dot" style="background:var(--accent-out)"></span>输出 ' + fmtNum(reply) + '</span>';

      const gptSt = d.gpt_status || {};
      const gptReqs = Math.max(gptSt.requests || 0, pmGpt.requests || 0);
      const gptSucc = Math.max(gptSt.succeeded || 0, pmGpt.succeeded || 0);
      const gptFail = Math.max(gptSt.failed || 0, pmGpt.failed || 0);
      const reqs = (aiT.requests || 0) + (agyT.requests || 0) + gptReqs + (pmFb.requests || 0);
      const succ = (aiT.succeeded || 0) + (agyT.succeeded || 0) + gptSucc + (pmFb.succeeded || 0);
      const fail = (aiT.failed || 0) + (agyT.failed || 0) + gptFail + (pmFb.failed || 0);
      const rl = (aiT.rate_limited || 0) + (agyT.rate_limited || 0) + (pmGpt.rate_limited || 0);
      const succRate = reqs > 0 ? (succ / reqs * 100) : 100;
      const activeReq = (d.aistudio_status?.active_requests || 0) + (gptSt.in_flight || 0);
      document.getElementById('kpiReqs').textContent = reqs + ' 次';
      document.getElementById('kpiActiveBadge').textContent = activeReq > 0 ? ('进行中 ' + activeReq) : '空闲待命';
      document.getElementById('kpiActiveBadge').className = activeReq > 0 ? 'badge warn' : 'badge ok';
      const sBar = document.getElementById('succBar');
      const sPct = document.getElementById('kpiSuccRate');
      sBar.style.width = succRate.toFixed(1) + '%';
      const sCls = succRate >= 85 ? 'high' : (succRate >= 60 ? 'mid' : 'low');
      sBar.className = 'q-fill ' + sCls;
      sPct.className = 'q-pct ' + sCls;
      sPct.textContent = succRate.toFixed(0) + '%';
      document.getElementById('kpiSuccDetail').textContent = '成功 ' + succ + ' · 失败 ' + fail + ' · 限流 ' + rl + (gptReqs > 0 ? (' · GPT ' + gptReqs + '次') : '');

      const cTot = Math.max(1, aiTok + agyTok + gptTok + fbTok);
      const pAi = (aiTok / cTot * 100).toFixed(0);
      const pAgy = (agyTok / cTot * 100).toFixed(0);
      const pGpt = (gptTok / cTot * 100).toFixed(0);
      const pFb = (fbTok / cTot * 100).toFixed(0);
      document.getElementById('kpiChannelRatio').textContent = pAi + '% / ' + pAgy + '% / ' + pGpt + '%';
      document.getElementById('channelStackBar').innerHTML =
        '<div class="stack-seg" style="width:' + pAi + '%;background:var(--accent-ai)"></div>' +
        '<div class="stack-seg" style="width:' + pAgy + '%;background:var(--accent-agy)"></div>' +
        '<div class="stack-seg" style="width:' + pGpt + '%;background:var(--accent-gpt)"></div>' +
        '<div class="stack-seg" style="width:' + pFb + '%;background:var(--accent-fb)"></div>';
      document.getElementById('channelLegend').innerHTML =
        '<span><span class="dot" style="background:var(--accent-ai)"></span>AI ' + fmtNum(aiTok) + '</span>' +
        '<span><span class="dot" style="background:var(--accent-agy)"></span>AGY ' + fmtNum(agyTok) + '</span>' +
        '<span><span class="dot" style="background:var(--accent-gpt)"></span>GPT ' + (gptTok > 0 ? fmtNum(gptTok) : (gptReqs + '次')) + '</span>' +
        (fbTok > 0 ? ('<span><span class="dot" style="background:var(--accent-fb)"></span>兜底 ' + fmtNum(fbTok) + '</span>') : '');
      document.getElementById('kpiModelSummary').textContent =
        (d.aistudio_model_count || 0) + ' + ' + (d.agy_model_count || 0) + ' + ' + (d.gpt_model_count || 0) + ' 模型';

      const agyCost = Number(agyT.cost_usd || 0);
      const aiCost = estimateAIStudioCost(d.aistudio_usage);
      const gptCost = Number(pmGpt.cost_usd || 0);
      document.getElementById('kpiCost').textContent = '$' + (agyCost + aiCost + gptCost).toFixed(2);
      document.getElementById('kpiAgyCost').textContent = '$' + agyCost.toFixed(2) + (gptCost > 0 ? (' · GPT $' + gptCost.toFixed(2)) : '');
      document.getElementById('kpiAiCost').textContent = '~$' + aiCost.toFixed(2);
    }

    let chartItems = [];
    function showBarTip(idx, colEl) {
      const x = chartItems[idx];
      if (!x) return;
      const tt = document.getElementById('chartTooltip');
      const rect = colEl.getBoundingClientRect();
      const stack = colEl.querySelector('.bar-stack');
      const sRect = stack ? stack.getBoundingClientRect() : rect;
      tt.innerHTML =
        '<div class="tt-title">' + x.tipTitle + '</div>' +
        '<div class="tt-line"><span>总请求</span><b>' + x.reqs + ' 次</b></div>' +
        '<div class="tt-line"><span>总 Token</span><b>' + fmtNum(x.ai + x.agy + x.gpt + x.fb) + '</b></div>' +
        '<div class="tt-line"><span>AI Studio</span><b>' + fmtNum(x.ai) + '</b></div>' +
        '<div class="tt-line"><span>Antigravity</span><b>' + fmtNum(x.agy) + '</b></div>' +
        '<div class="tt-line"><span>GPT / Codex</span><b>' + fmtNum(x.gpt) + '</b></div>' +
        (x.fb > 0 ? ('<div class="tt-line"><span>兜底上游</span><b>' + fmtNum(x.fb) + '</b></div>') : '');
      const cx = Math.max(96, Math.min(window.innerWidth - 96, rect.left + rect.width / 2));
      const cy = Math.max(110, Math.min(sRect.top, rect.bottom - 50));
      tt.style.left = cx + 'px';
      tt.style.top = cy + 'px';
      tt.classList.add('show');
    }
    function hideBarTip() {
      document.getElementById('chartTooltip').classList.remove('show');
    }

    function renderHourlyChart(d) {
      lastDashboardData = d;
      const aiB = d.aistudio_usage?.buckets || [];
      const agyB = d.agy_usage?.buckets || [];
      const bucketSec = d.aistudio_usage?.bucket_seconds || d.agy_usage?.bucket_seconds || 3600;
      const fromDt = d.from ? new Date(d.from) : null;
      const toDt = d.to ? new Date(d.to) : null;
      const spanHours = (fromDt && toDt && toDt > fromDt) ? ((toDt - fromDt) / 3600000) : 24;

      // Smart adaptive bucketing: always keeps ~8..32 bars fitting 100% cleanly on one screen
      let canToggle = false;
      let subMode = '3h';
      let mode = '1h';

      if (bucketSec >= 86400 || spanHours > 240) {
        mode = 'day';
      } else if (spanHours <= 2 && bucketSec <= 300) {
        mode = 'fine5';
      } else if (spanHours <= 6 && bucketSec <= 900) {
        mode = 'fine15';
      } else if (spanHours <= 12 && bucketSec <= 1800) {
        mode = 'fine30';
      } else if (spanHours <= 36) {
        mode = '1h';
      } else if (spanHours <= 96) {
        canToggle = true;
        subMode = '3h';
        mode = chartGranularity === 'day' ? 'day' : '3h';
      } else {
        canToggle = true;
        subMode = '6h';
        mode = chartGranularity === 'sub' ? '6h' : 'day';
      }

      const granSeg = document.getElementById('granSeg');
      granSeg.classList.toggle('show', canToggle);
      if (canToggle) {
        const subBtn = document.getElementById('granSubBtn');
        const dayBtn = document.getElementById('granDayBtn');
        subBtn.textContent = subMode === '3h' ? '每 3h' : '每 6h';
        subBtn.classList.toggle('active', mode !== 'day');
        dayBtn.classList.toggle('active', mode === 'day');
      }

      const granTextMap = {
        day: '按天', '1h': '每 1 小时', '3h': '每 3 小时', '6h': '每 6 小时',
        fine5: '每 5 分钟', fine15: '每 15 分钟', fine30: '每 30 分钟'
      };
      document.getElementById('chartTitle').textContent = 'Token 消耗趋势';
      document.getElementById('chartHint').textContent = '(' + rangeDisplayLabel() + ' · ' + (granTextMap[mode] || mode) + ')';

      const byTs = new Map();
      const merge = (arr, field) => {
        for (const b of arr) {
          const t = b.at || b.start || '';
          if (!t) continue;
          const dt = new Date(t);
          if (isNaN(dt.getTime())) continue;
          let ts;
          if (mode === 'day') {
            ts = new Date(dt.getFullYear(), dt.getMonth(), dt.getDate()).getTime();
          } else if (mode === '1h' || mode === '3h' || mode === '6h') {
            const stepH = mode === '3h' ? 3 : (mode === '6h' ? 6 : 1);
            const bh = Math.floor(dt.getHours() / stepH) * stepH;
            ts = new Date(dt.getFullYear(), dt.getMonth(), dt.getDate(), bh).getTime();
          } else {
            const stepMin = mode === 'fine5' ? 5 : (mode === 'fine15' ? 15 : 30);
            const stepMs = stepMin * 60 * 1000;
            ts = Math.floor(dt.getTime() / stepMs) * stepMs;
          }
          if (!byTs.has(ts)) byTs.set(ts, { ts, ai: 0, agy: 0, gpt: 0, fb: 0, reqs: 0 });
          const cur = byTs.get(ts);
          if (field === 'pool_gpt') {
            cur.gpt += (b.gpt_tokens || 0);
            cur.fb += (b.fallback_tokens || 0);
            if ((b.gpt_tokens || 0) > 0 || (b.fallback_tokens || 0) > 0) cur.reqs += (b.requests || 0);
          } else {
            cur[field] += (b.total_tokens || 0);
            cur.reqs += (b.requests || 0);
          }
        }
      };
      merge(aiB, 'ai');
      merge(agyB, 'agy');
      merge(d.pool_metrics?.buckets || [], 'pool_gpt');

      const sorted = Array.from(byTs.values()).sort((a, b) => a.ts - b.ts);
      const n = sorted.length;
      const daySet = new Set(sorted.map(x => {
        const dt = new Date(x.ts);
        return dt.getFullYear() + '-' + dt.getMonth() + '-' + dt.getDate();
      }));
      const multiDay = daySet.size > 1;

      // Non-overlapping X-axis tick stride
      let labelStep = 1;
      if (mode === 'day' && n > 12) labelStep = Math.ceil(n / 8);
      else if ((mode === 'fine5' || mode === 'fine15' || mode === 'fine30') && n > 10) labelStep = Math.ceil(n / 8);
      else if (n > 28) labelStep = 2;

      let prevDateTag = '';
      chartItems = sorted.map((x, idx) => {
        const dt = new Date(x.ts);
        const dateTag = pad2(dt.getMonth()+1) + '/' + pad2(dt.getDate());
        const showTick = labelStep === 1 || idx === 0 || (idx % labelStep === 0 && (n - 1 - idx) >= Math.ceil(labelStep / 2)) || idx === n - 1;
        let label = '', dateSub = '', daySep = false, tipTitle = '';
        if (mode === 'day') {
          label = showTick ? (pad2(dt.getMonth()+1) + '-' + pad2(dt.getDate())) : '';
          tipTitle = dt.getFullYear() + '-' + pad2(dt.getMonth()+1) + '-' + pad2(dt.getDate());
        } else if (mode === '1h' || mode === '3h' || mode === '6h') {
          const stepH = mode === '3h' ? 3 : (mode === '6h' ? 6 : 1);
          const h = dt.getHours();
          const endH = (h + stepH) % 24;
          const isNewDay = idx > 0 && dateTag !== prevDateTag;
          label = (showTick || isNewDay) ? pad2(h) : '';
          if ((idx === 0 && multiDay) || isNewDay) {
            dateSub = dateTag;
            daySep = isNewDay;
          }
          tipTitle = dateTag + ' ' + pad2(h) + ':00 ~ ' + pad2(endH) + ':00';
        } else {
          const stepMin = mode === 'fine5' ? 5 : (mode === 'fine15' ? 15 : 30);
          const endDt = new Date(x.ts + stepMin * 60000);
          const hm = pad2(dt.getHours()) + ':' + pad2(dt.getMinutes());
          const isNewDay = idx > 0 && dateTag !== prevDateTag;
          label = (showTick || isNewDay) ? hm : '';
          if ((idx === 0 && multiDay) || isNewDay) {
            dateSub = dateTag;
            daySep = isNewDay;
          }
          tipTitle = dateTag + ' ' + hm + ' ~ ' + pad2(endDt.getHours()) + ':' + pad2(endDt.getMinutes());
        }
        prevDateTag = dateTag;
        return { ...x, label, dateSub, daySep, tipTitle };
      });

      const wrap = document.getElementById('hourlyChart');
      const yAxis = document.getElementById('chartYAxis');
      if (!chartItems.length) {
        yAxis.innerHTML = '<span>--</span><span>--</span><span>0</span>';
        wrap.innerHTML = '<div class="small" style="margin:auto;">该时段暂无用量数据</div>';
        return;
      }
      const maxTok = Math.max(1, ...chartItems.map(x => x.ai + x.agy + x.gpt + x.fb));
      yAxis.innerHTML = '<span>' + fmtNum(maxTok) + '</span><span>' + fmtNum(maxTok / 2) + '</span><span>0</span>';
      const grid = '<div class="chart-grid"><div class="chart-grid-line"></div><div class="chart-grid-line"></div><div class="chart-grid-line"></div></div>';
      const maxBarPx = 192;
      wrap.innerHTML = grid + chartItems.map((x, idx) => {
        const tot = x.ai + x.agy + x.gpt + x.fb;
        let stackHtml;
        if (tot <= 0) {
          stackHtml = '<div class="bar-stack empty"></div>';
        } else {
          const hTot = Math.max(4, Math.round(tot / maxTok * maxBarPx));
          const segs = [
            { cls: 'bar-ai', v: x.ai },
            { cls: 'bar-agy', v: x.agy },
            { cls: 'bar-gpt', v: x.gpt },
            { cls: 'bar-fb', v: x.fb },
          ].filter(s => s.v > 0);
          let sumH = 0;
          const parts = segs.map((s, i) => {
            const h = i === segs.length - 1 ? Math.max(2, hTot - sumH) : Math.max(2, Math.round(s.v / tot * hTot));
            sumH += h;
            return '<div class="' + s.cls + '" style="height:' + h + 'px"></div>';
          }).join('');
          stackHtml = '<div class="bar-stack" style="height:' + Math.max(hTot, sumH) + 'px">' + parts + '</div>';
        }
        return '<div class="bar-col' + (x.daySep ? ' day-sep' : '') + '" onmouseenter="showBarTip(' + idx + ', this)" onmouseleave="hideBarTip()">' +
          stackHtml +
          '<span class="bar-x">' + (x.label || '&nbsp;') + '</span>' +
          '<span class="bar-date">' + (x.dateSub || '&nbsp;') + '</span>' +
        '</div>';
      }).join('');
    }

    function renderTopModels(d) {
      const map = new Map();
      const add = (list, src) => {
        for (const m of (list || [])) {
          const id = m.key || 'unknown';
          map.set(src + ':' + id, { id, src, reqs: m.requests || 0, tok: m.total_tokens || 0 });
        }
      };
      add(d.aistudio_usage?.groups?.model, 'AI Studio');
      add(d.agy_usage?.groups?.model, 'AGY');
      for (const m of (d.pool_metrics?.by_model || [])) {
        if (m.backend === 'gpt') add([m], 'GPT');
        else if (m.backend === 'fallback') add([m], '兜底');
      }
      const arr = Array.from(map.values()).sort((a,b) => b.tok - a.tok).slice(0, 6);
      const box = document.getElementById('topModels');
      if (!arr.length) {
        box.innerHTML = '<div class="small" style="padding:24px 0;text-align:center;">该时段暂无模型调用记录</div>';
        return;
      }
      const maxTok = Math.max(1, arr[0].tok);
      box.innerHTML = arr.map(m => {
        const w = Math.max(3, Math.round(m.tok / maxTok * 100));
        const color = m.src === 'AGY' ? 'var(--accent-agy)' : (m.src === 'GPT' ? 'var(--accent-gpt)' : (m.src === '兜底' ? 'var(--accent-fb)' : 'var(--accent-ai)'));
        const bCls = m.src === 'AGY' ? 'purple' : (m.src === 'GPT' ? 'gpt' : (m.src === '兜底' ? 'warn' : 'blue'));
        return '<div class="m-item">' +
          '<div class="m-head">' +
            '<span><span class="badge ' + bCls + '" style="margin-right:6px;">' + m.src + '</span><span class="mono">' + escHtml(m.id) + '</span></span>' +
            '<span class="small">' + fmtNum(m.tok) + ' · ' + m.reqs + '次</span>' +
          '</div>' +
          '<div class="m-track"><div class="m-fill" style="width:' + w + '%;background:' + color + '"></div></div>' +
        '</div>';
      }).join('');
    }

    function fmtMs(v) {
      v = Number(v || 0);
      if (v <= 0) return '--';
      if (v >= 1000) return (v / 1000).toFixed(2) + 's';
      return Math.round(v) + 'ms';
    }
    function renderLatencyAndKeys(d) {
      const pm = d.pool_metrics || {};
      const lat = pm.latency || {};
      document.getElementById('latTtft50').textContent = fmtMs(lat.ttft_p50_ms);
      document.getElementById('latTtft95').textContent = fmtMs(lat.ttft_p95_ms);
      document.getElementById('latDur50').textContent = fmtMs(lat.dur_p50_ms);
      document.getElementById('latDur95').textContent = fmtMs(lat.dur_p95_ms);
      document.getElementById('latSampleHint').textContent = '聚合网关采样：' + (lat.sample_count || 0) + ' 次成功请求';

      const errs = pm.errors || {};
      const eEntries = Object.entries(errs).sort((a,b) => b[1] - a[1]);
      const eBox = document.getElementById('errCodeChips');
      eBox.innerHTML = eEntries.length
        ? eEntries.map(([code, cnt]) => '<span class="badge ' + (code === '429' ? 'warn' : 'err') + '">HTTP ' + escHtml(code) + ' · ' + cnt + ' 次</span>').join('')
        : '<span class="badge ok">该时段零异常状态码</span>';

      const keys = (pm.by_key || []).slice(0, 5);
      const kBox = document.getElementById('topKeys');
      if (!keys.length) {
        kBox.innerHTML = '<div class="small" style="padding:18px 0;text-align:center;">该时段暂无经过聚合网关的调用记录</div>';
        return;
      }
      const maxT = Math.max(1, ...keys.map(k => k.total_tokens || k.requests || 1));
      kBox.innerHTML = keys.map(k => {
        const val = k.total_tokens || k.requests || 0;
        const w = Math.max(4, Math.round(val / maxT * 100));
        return '<div class="m-item">' +
          '<div class="m-head">' +
            '<span><span class="badge blue" style="margin-right:6px;">Key</span><b>' + escHtml(k.key_name || k.key_id) + '</b></span>' +
            '<span class="small">' + fmtNum(k.total_tokens || 0) + ' · ' + (k.requests || 0) + '次</span>' +
          '</div>' +
          '<div class="m-track"><div class="m-fill" style="width:' + w + '%;background:var(--accent-ai)"></div></div>' +
        '</div>';
      }).join('');
    }

    function renderAccounts(d) {
      const agyAccts = d.agy_accounts || [];
      const aiAccts = d.aistudio_accounts || [];
      const aiAcctsMap = {};
      aiAccts.forEach(a => aiAcctsMap[a.id] = a);
      const agyMap = {};
      agyAccts.forEach(a => agyMap[a.id] = a);
      const aiUsageMap = {};
      (d.aistudio_usage?.groups?.account || []).forEach(g => aiUsageMap[g.key] = g);
      const agyUsageMap = {};
      (d.agy_usage?.groups?.account || []).forEach(g => agyUsageMap[g.key] = g);

      const merged = [...agyAccts];
      for (const a of aiAccts) {
        if (a.enabled && !agyMap[a.id]) {
          merged.push({ id: a.id, tier: 'g1-pro-tier', priority: a.priority || 0, _aiOnly: true });
        }
      }
      const aiEnabledCount = aiAccts.filter(a => a.enabled).length;

      const tb = document.getElementById('acctBody');
      const pt = document.getElementById('poolTitle');
      if (pt) pt.textContent = 'Google 账号池实时配额（AI Studio ' + aiEnabledCount + ' 活跃 · AGY ' + agyAccts.length + ' 绑 · 保留红线 5%）';
      if (!merged.length) {
        tb.innerHTML = '<tr><td colspan="8" class="small" style="text-align:center;padding:20px;">暂无账号数据</td></tr>';
        return;
      }
      merged.sort((a,b) => (a._aiOnly?1:0) - (b._aiOnly?1:0) || (b.priority||0) - (a.priority||0) || (a.tier==='g1-pro-tier'?-1:1));
      tb.innerHTML = merged.map(a => {
        const qmap = {};
        (a.quota || []).forEach(q => qmap[q.bucket_id] = q);
        const c5 = qmap['3p-5h'], cw = qmap['3p-weekly'];
        const g5 = qmap['gemini-5h'], gw = qmap['gemini-weekly'];

        const isWarmup = !a._aiOnly && a.tier === 'g1-pro-tier' && (a.priority || 0) === 0 && a.added_at && ((Date.now() - new Date(a.added_at).getTime()) < 72 * 3600 * 1000);
        let roleBadge = '<span class="badge muted" title="Free · 小模型备选">Free</span>';
        if (a._aiOnly) roleBadge = '<span class="badge blue" title="仅绑定 AI Studio（浏览器 Cookie 安全通道）">Pro · AI 专享</span>';
        else if ((a.priority || 0) >= 10) roleBadge = '<span class="badge purple" title="学生 Pro · P=' + a.priority + '">Student Pro</span>';
        else if (isWarmup) roleBadge = '<span class="badge warn" title="新号 72h 温养保护中">Pro · 温养</span>';
        else if (a.tier === 'g1-pro-tier') roleBadge = '<span class="badge blue" title="旗舰 Pro · P=' + (a.priority||0) + '">Pro</span>';

        const aiObj = aiAcctsMap[a.id];
        const aiState = aiObj?.state || '-';
        const aiEnabled = aiObj ? !!aiObj.enabled : false;
        let agySt = '<span class="badge muted">AGY 未绑</span>';
        if (!a._aiOnly) {
          const tokExpMs = a.token_expiry ? new Date(a.token_expiry).getTime() : 0;
          const tokStale = tokExpMs > 0 && (Date.now() - tokExpMs) > 15 * 60 * 1000;
          agySt = tokStale
            ? '<span class="badge err" title="OAuth Token 已过期未刷新 (上次配额刷新: ' + escHtml(fmtTime(a.quota_at)) + ')">AGY 失效</span>'
            : (a.state === 'ready'
              ? '<span class="badge ok">AGY ready</span>'
              : '<span class="badge warn">AGY ' + escHtml(a.state || '-') + '</span>');
        }
        const aiStCls = aiState === 'ready' ? 'ok' : (aiState === 'busy' ? 'warn' : (aiState === 'auth_required' || aiState === 'restricted' ? 'err' : 'muted'));
        const aiToggleBtn = aiObj
          ? ('<button class="btn-sm" title="点击切换该号 AI Studio 启用状态" data-id="' + escHtml(a.id) + '" onclick="toggleAIAccount(this.dataset.id,' + (!aiEnabled) + ')">' + (aiEnabled ? '停用AI' : '启用AI') + '</button>')
          : '';
        const aiSt = '<span class="badge ' + aiStCls + '">AI ' + escHtml(aiState) + '</span>' + aiToggleBtn;

        const cHtml = (c5 ? meterRow('5h', c5.remaining_fraction, c5.reset_time) : '') + (cw ? meterRow('周', cw.remaining_fraction, cw.reset_time) : '');
        const gHtml = (g5 ? meterRow('5h', g5.remaining_fraction, g5.reset_time) : '') + (gw ? meterRow('周', gw.remaining_fraction, gw.reset_time) : '');

        const au = aiUsageMap[a.id] || {};
        const gu = agyUsageMap[a.id] || {};
        const reqTot = (au.requests || 0) + (gu.requests || 0);
        const tokTot = (au.total_tokens || 0) + (gu.total_tokens || 0);
        const usageHtml = '<div class="mono">' + reqTot + ' 次 / ' + fmtNum(tokTot) + '</div>' +
          '<div class="small">AI ' + fmtNum(au.total_tokens||0) + ' · AGY ' + fmtNum(gu.total_tokens||0) + '</div>';

        const rst5h = resetRow(g5, false, 'Gemini');
        const rstWk = resetRow(gw, true, 'Gemini');
        return '<tr>' +
          '<td class="mono">' + escHtml(a.id) + '</td>' +
          '<td>' + roleBadge + '</td>' +
          '<td><div style="display:flex;gap:5px;flex-wrap:wrap;">' + agySt + aiSt + '</div></td>' +
          '<td>' + (cHtml || '<span class="small">-</span>') + '</td>' +
          '<td>' + (gHtml || '<span class="small">-</span>') + '</td>' +
          '<td>' + usageHtml + '</td>' +
          '<td>' + (rst5h || '<span class="small">-</span>') + '</td>' +
          '<td>' + (rstWk || '<span class="small">-</span>') + '</td>' +
        '</tr>';
      }).join('');
    }

    function renderGPTAccounts(d) {
      const accts = d.gpt_accounts || [];
      const st = d.gpt_status || {};
      const tb = document.getElementById('gptBody');
      const pt = document.getElementById('gptPoolTitle');
      const pm = document.getElementById('gptPoolMeta');
      if (pt) pt.textContent = 'GPT / Codex 账号池实时配额（' + accts.length + ' 号 · ' + (d.gpt_model_count || 0) + ' 模型）';
      if (pm) {
        const ver = st.current_version || 'v8.1.17';
        pm.textContent = 'CLIProxyAPI ' + ver + (st.latest_version && st.latest_version !== ver ? (' → 可升级 ' + st.latest_version) : ' · 最新') + ' · 24/7 常驻';
      }
      if (!tb) return;
      if (!accts.length) {
        tb.innerHTML = '<tr><td colspan="8" class="small" style="text-align:center;padding:16px;">暂无已绑定的 GPT / Codex 账号</td></tr>';
        return;
      }
      tb.innerHTML = accts.map(g => {
        const plan = (g.plan || 'codex').toUpperCase();
        let subHtml = '';
        if (g.subscription_until) {
          const exp = new Date(g.subscription_until);
          if (!isNaN(exp.getTime())) {
            const remDays = Math.ceil((exp.getTime() - Date.now()) / (24 * 3600 * 1000));
            const expTag = pad2(exp.getMonth()+1) + '/' + pad2(exp.getDate());
            const subCls = remDays <= 0 ? 'color:var(--err-fg);font-weight:600;' : (remDays <= 5 ? 'color:var(--warn-fg);font-weight:600;' : '');
            subHtml = '<div class="small" style="margin-top:2px;' + subCls + '">至 ' + expTag + (remDays > 0 ? (' (' + remDays + 'd)') : ' (已到期)') + '</div>';
          }
        }
        const planBadge = '<span class="badge gpt">' + escHtml(plan) + '</span>' + subHtml;

        let stBadge = '<span class="badge ok">GPT active</span>';
        if (g.disabled || g.unavailable) {
          stBadge = '<span class="badge err">GPT 停用</span>';
        } else if (g.status && g.status !== 'active') {
          stBadge = '<span class="badge warn">GPT ' + escHtml(g.status) + '</span>';
        } else if ((g.cooldown_count || 0) > 0) {
          stBadge = '<span class="badge warn">冷却中 (' + g.cooldown_count + ')</span>';
        }

        const p5Html = (g.primary_remaining !== null && g.primary_remaining !== undefined)
          ? meterRow('5h', Number(g.primary_remaining), g.primary_reset_at)
          : '<span class="small">待首次请求同步</span>';
        const wkHtml = (g.weekly_remaining !== null && g.weekly_remaining !== undefined)
          ? meterRow('周', Number(g.weekly_remaining), g.weekly_reset_at)
          : '<span class="small">-</span>';

        const succ = g.success || 0;
        const fail = g.failed || 0;
        const reqHtml = '<div class="mono">' + (succ + fail) + ' 次</div>' +
          '<div class="small">成功 ' + succ + ' · 失败 ' + fail + '</div>';

        const rst5 = g.primary_reset_at ? resetRow({ reset_time: g.primary_reset_at, remaining_fraction: g.primary_remaining ?? 1 }, false, 'GPT') : '';
        const rstW = g.weekly_reset_at ? resetRow({ reset_time: g.weekly_reset_at, remaining_fraction: g.weekly_remaining ?? 1 }, true, 'GPT') : '';
        return '<tr>' +
          '<td class="mono">' + escHtml(g.email || g.id) + '</td>' +
          '<td>' + planBadge + '</td>' +
          '<td>' + stBadge + '</td>' +
          '<td>' + p5Html + '</td>' +
          '<td>' + wkHtml + '</td>' +
          '<td>' + reqHtml + '</td>' +
          '<td>' + (rst5 || '<span class="small">-</span>') + '</td>' +
          '<td>' + (rstW || '<span class="small">-</span>') + '</td>' +
        '</tr>';
      }).join('');
    }

    let noticeExpanded = false;
    function toggleNoticeExpand() {
      noticeExpanded = !noticeExpanded;
      if (lastDashboardData) renderNotices(lastDashboardData);
    }
    function escHtml(s) {
      return String(s || '').replace(/&/g,'&amp;').replace(/</g,'&lt;').replace(/>/g,'&gt;').replace(/"/g,'&quot;').replace(/'/g,'&#39;');
    }
    function renderNotices(d) {
      const box = document.getElementById('noticeCard');
      if (!box) return;
      const accts = d.agy_accounts || [];
      const now = Date.now();

      // 1. Compute soonest upcoming Gemini 5h & weekly resets across healthy accounts
      let soon5 = null, soonW = null;
      for (const a of accts) {
        const expMs = a.token_expiry ? new Date(a.token_expiry).getTime() : 0;
        if (expMs > 0 && (now - expMs) > 15 * 60 * 1000) continue;
        for (const q of (a.quota || [])) {
          if (!q.reset_time) continue;
          const t = new Date(q.reset_time).getTime();
          if (isNaN(t) || t <= now) continue;
          if (q.bucket_id === 'gemini-5h' && (q.remaining_fraction ?? 1) < 0.99999) {
            if (!soon5 || t < soon5.t) soon5 = { t, iso: q.reset_time, id: a.id.split('@')[0], frac: q.remaining_fraction };
          }
          if (q.bucket_id === 'gemini-weekly' && (q.remaining_fraction ?? 1) < 0.99999) {
            if (!soonW || t < soonW.t) soonW = { t, iso: q.reset_time, id: a.id.split('@')[0], frac: q.remaining_fraction };
          }
        }
      }

      const items = [];
      // 2. Only surface meaningful reset announcements (official early/global resets & weekly resets),
      //    merging accounts that reset in the same 30-min wave into ONE single announcement!
      //    Routine 5h warmups stay quietly in the top green status pill.
      const evs = (d.warmup && Array.isArray(d.warmup.events)) ? d.warmup.events : [];
      const mergedWaves = [];
      for (const ev of evs) {
        if (ev.kind === 'warmup') continue;
        if (ev.kind === 'reset' && ev.bucket && ev.bucket.endsWith('-5h')) continue;
        const et = ev.at ? new Date(ev.at).getTime() : 0;
        if (et && (now - et) > 48 * 3600 * 1000) continue;
        const bKey = ev.bucket || 'quota';
        let wave = mergedWaves.find(w => w.kind === ev.kind && w.bucket === bKey && Math.abs(w.ts - et) <= 30 * 60 * 1000);
        if (!wave) {
          wave = { kind: ev.kind, bucket: bKey, ts: et, at: ev.at, accounts: new Set() };
          mergedWaves.push(wave);
        }
        wave.accounts.add(ev.account);
      }
      const bucketName = (b) => ({ 'gemini-weekly': 'Gemini 每周', 'gemini-5h': 'Gemini 5h', '3p-weekly': 'Claude(3p) 每周', '3p-5h': 'Claude(3p) 5h' }[b] || b);
      for (const w of mergedWaves) {
        const cnt = w.accounts.size;
        const scope = cnt >= Math.max(2, accts.length - 1) ? ('全部 ' + cnt + ' 个账号') : (cnt > 1 ? (cnt + ' 个账号') : Array.from(w.accounts)[0]);
        if (w.kind === 'early_reset') {
          items.push({
            cls: 'early',
            badge: '<span class="badge blue">✨ 官方全池重置</span>',
            text: '检测到官方提前重置：<b>' + escHtml(scope) + '</b> 的 ' + escHtml(bucketName(w.bucket)) + ' 额度已统一回满（100%）',
            meta: w.at ? fmtTime(w.at) : ''
          });
        } else {
          items.push({
            cls: 'reset',
            badge: '<span class="badge ok">周额已重置</span>',
            text: '<b>' + escHtml(scope) + '</b> 的 ' + escHtml(bucketName(w.bucket)) + ' 额度已重置回满',
            meta: w.at ? fmtTime(w.at) : ''
          });
        }
      }

      // 3. Security alerts, updates & official notices
      const notices = Array.isArray(d.notices) ? d.notices : [];
      let merged3p = null;
      const priorityItems = [];
      for (const n of notices) {
        const kind = n.kind || 'official';
        const safeUrl = (n.url && /^https?:\/\//i.test(String(n.url).trim())) ? String(n.url).trim() : '';
        const linkHtml = safeUrl ? ('<a class="notice-link" href="' + escHtml(safeUrl) + '" target="_blank" rel="noopener">前往处理 ↗</a>') : '';
        if (kind === 'danger') {
          priorityItems.push({
            cls: 'danger',
            badge: '<span class="badge err">🚨 ' + escHtml(n.title || '安全警报') + '</span>',
            text: escHtml(n.detail) + linkHtml,
            meta: '风控警报'
          });
          continue;
        }
        if (kind === 'update') {
          priorityItems.push({
            cls: 'update',
            badge: '<span class="badge blue">🔄 ' + escHtml(n.title || '内核更新') + '</span>',
            text: escHtml(n.detail) + linkHtml,
            meta: '建议升级'
          });
          continue;
        }
        const isVer = kind === 'version';
        if (!isVer && (n.detail || '').includes('Third-party model access will no longer be available')) {
          if (!merged3p) {
            merged3p = { models: [...(n.models || [])], detail: '11 月 30 日起当前套餐将停用第三方模型（Claude 4.6/5.5），请以官方公告为准。' };
          } else {
            merged3p.models.push(...(n.models || []));
          }
          continue;
        }
        const badge = isVer
          ? '<span class="badge muted">版本动态</span>'
          : '<span class="badge warn">' + escHtml(n.title || '官方公告') + '</span>';
        const mTag = (n.models && n.models.length)
          ? ('<span class="mono" style="margin-right:6px;">[' + escHtml(n.models.join(', ')) + ']</span>')
          : '';
        items.push({
          cls: isVer ? '' : 'official',
          badge,
          text: mTag + escHtml(n.detail) + linkHtml,
          meta: isVer ? 'AGY' : 'Google 官方'
        });
      }
      if (merged3p) {
        items.push({
          cls: 'official',
          badge: '<span class="badge warn">官方套餐公告</span>',
          text: '<span class="mono" style="margin-right:6px;">[' + escHtml(merged3p.models.join(', ')) + ']</span>' + escHtml(merged3p.detail),
          meta: 'Google 官方'
        });
      }
      const allItems = [...priorityItems, ...items];
      const wb = document.getElementById('warmupBadge');
      if (wb) {
        const hasDanger = priorityItems.some(x => x.cls === 'danger');
        const hasUpd = priorityItems.some(x => x.cls === 'update');
        if (hasDanger) {
          wb.className = 'badge err';
          wb.textContent = '🚨 安全/指纹警报 (' + priorityItems.length + ')';
        } else if (hasUpd) {
          wb.className = 'badge warn';
          wb.textContent = '🔄 有内核更新';
        } else {
          wb.className = 'badge ok';
          wb.textContent = '🛡️ 安全监测正常（零心跳）';
        }
      }

      if (!allItems.length && !soon5 && !soonW) {
        box.classList.remove('show');
        return;
      }

      const soonParts = [];
      if (soon5) soonParts.push('最快 5h 重置：<b class="mono" style="color:var(--text);">' + escHtml(soon5.id) + ' ' + fmtResetClock(soon5.iso, false) + '</b> (' + fmtCountdown(new Date(soon5.t)) + ')');
      if (soonW) soonParts.push('最快周重置：<b class="mono" style="color:var(--text);">' + escHtml(soonW.id) + ' ' + fmtResetClock(soonW.iso, true) + '</b> (' + fmtCountdown(new Date(soonW.t)) + ')');

      const maxShow = noticeExpanded ? allItems.length : Math.max(3, priorityItems.length);
      const shown = allItems.slice(0, maxShow);
      const toggleBtn = allItems.length > maxShow || noticeExpanded
        ? '<button class="notice-toggle" onclick="toggleNoticeExpand()">' + (noticeExpanded ? '收起' : ('展开全部 (' + allItems.length + ')')) + '</button>'
        : '';

      box.innerHTML =
        '<div class="notice-head">' +
          '<div class="notice-head-left"><span>🛡️ 安全监测 · 重置与官方公告</span>' + toggleBtn + '</div>' +
          '<div class="notice-head-right">' + (soonParts.length ? soonParts.join(' &nbsp;·&nbsp; ') : '零心跳安全模式') + '</div>' +
        '</div>' +
        (shown.length ? ('<div class="notice-list">' + shown.map(it =>
          '<div class="notice-item ' + it.cls + '">' +
            it.badge +
            '<div class="notice-body">' + it.text + '</div>' +
            '<span class="notice-meta">' + escHtml(it.meta) + '</span>' +
          '</div>'
        ).join('') + '</div>') : '');
      box.classList.add('show');
    }

    function renderPublicURLs(pub) {
      const box = document.getElementById('pubCopyRows');
      if (!box || !pub) return;
      const rows = [
        { label: '复制三池聚合口', url: pub.pool },
        { label: '复制 AI Studio', url: pub.aistudio },
        { label: '复制 Antigravity', url: pub.agy },
        { label: '复制 GPT / Codex', url: pub.gpt },
      ].filter(r => r.url);
      box.innerHTML = rows.map(r =>
        '<div class="copy-row"><span class="mono">' + escHtml(r.url) + '</span><button data-val="' + escHtml(r.url) + '" onclick="copyText(this.dataset.val)">' + r.label + '</button></div>'
      ).join('');
    }
    function renderLocalRouterBadges(router) {
      const wrap = document.getElementById('localRouterBadges');
      const host = document.getElementById('hostBadge');
      if (!wrap) return;
      if (!router) {
        wrap.style.display = 'none';
        if (host) host.style.display = 'inline-flex';
        return;
      }
      if (host) host.style.display = 'none';
      const pill = (name, mode, rtt) => {
        if (mode === 'lan-direct') return '<span class="badge ok">● ' + name + ' 内网直连 ' + rtt + 'ms</span>';
        return '<span class="badge blue">● ' + name + ' 公网隧道</span>';
      };
      wrap.style.display = 'inline-flex';
      wrap.innerHTML =
        pill('AI Studio', router.aistudio_mode, router.aistudio_rtt_ms) +
        pill('AGY', router.antigravity_mode, router.antigravity_rtt) +
        pill('GPT', router.gpt_mode, router.gpt_rtt);
    }

    async function toggleAIAccount(id, enabled) {
      if (!confirm('确认将 ' + id + ' 的 AI Studio 通道设为 ' + (enabled ? '启用' : '停用') + ' 吗？')) return;
      try {
        const res = await fetch(API_BASE + '/api/ops/aistudio/toggle', {
          method: 'POST', headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ id, enabled })
        });
        const d = await res.json();
        if (!res.ok) throw new Error(d.error || '操作失败');
        showToast('已更新 ' + id);
        loadData(false);
      } catch (e) { showToast('失败: ' + e.message); }
    }

    window._keysMap = Object.create(null);
    async function loadVirtualKeys() {
      const tb = document.getElementById('keysBody');
      if (!tb) return;
      try {
        const res = await fetch(API_BASE + '/api/ops/keys');
        const d = await res.json();
        const list = d.keys || [];
        window._keysMap = Object.create(null);
        list.forEach(k => { window._keysMap[k.id] = k; });
        if (!list.length) { tb.innerHTML = '<tr><td colspan="8" class="small" style="text-align:center;padding:18px;">暂无虚拟 Key</td></tr>'; return; }
        tb.innerHTML = list.map(k => {
          const masked = k.key.length > 14 ? (k.key.slice(0, 10) + '...' + k.key.slice(-4)) : k.key;
          const lims = [
            k.rpm_limit ? (k.rpm_limit + '/min') : '',
            k.daily_req_limit ? (k.daily_req_limit + '次/日') : '',
            k.daily_token_limit ? (fmtNum(k.daily_token_limit) + ' tok/日') : ''
          ].filter(Boolean).join(' · ') || '不限';
          return '<tr>' +
            '<td><b>' + escHtml(k.name) + '</b><div class="small">' + escHtml(k.note || k.id) + '</div></td>' +
            '<td><span class="mono" style="cursor:pointer;" data-val="' + escHtml(k.key) + '" onclick="copyText(this.dataset.val)" title="点击复制完整 Key">' + escHtml(masked) + ' 📋</span></td>' +
            '<td><span class="badge ' + (k.enabled ? 'ok' : 'err') + '">' + (k.enabled ? '启用' : '已禁用') + '</span></td>' +
            '<td class="mono">' + escHtml(k.allowed_models || '*') + '</td>' +
            '<td class="small">' + escHtml(lims) + '</td>' +
            '<td class="mono">' + (k.today_reqs || 0) + ' 次 / ' + fmtNum(k.today_tokens || 0) + '</td>' +
            '<td class="small">' + (k.last_used_at ? fmtTime(k.last_used_at) : '-') + '</td>' +
            '<td style="display:flex;gap:5px;">' +
              '<button class="btn-sm" data-id="' + escHtml(k.id) + '" onclick="toggleVirtualKeyById(this.dataset.id)">' + (k.enabled ? '禁用' : '启用') + '</button>' +
              '<button class="btn-sm btn-danger" data-id="' + escHtml(k.id) + '" data-name="' + escHtml(k.name) + '" onclick="deleteVirtualKey(this.dataset.id,this.dataset.name)">吊销</button>' +
            '</td></tr>';
        }).join('');
      } catch (e) { tb.innerHTML = '<tr><td colspan="8" class="small">加载失败: ' + escHtml(e.message) + '</td></tr>'; }
    }
    async function createVirtualKey() {
      const payload = {
        name: document.getElementById('nkName').value.trim(),
        allowed_models: document.getElementById('nkModels').value.trim() || '*',
        rpm_limit: Number(document.getElementById('nkRpm').value || 0),
        daily_req_limit: Number(document.getElementById('nkDailyReq').value || 0),
        daily_token_limit: Number(document.getElementById('nkDailyTok').value || 0),
        note: document.getElementById('nkNote').value.trim(),
        enabled: true
      };
      if (!payload.name) { showToast('请输入 Key 名称'); return; }
      try {
        const res = await fetch(API_BASE + '/api/ops/keys', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(payload) });
        const d = await res.json();
        if (!res.ok) throw new Error(d.error || '创建失败');
        document.getElementById('nkName').value = '';
        document.getElementById('nkNote').value = '';
        if (d.key?.key) copyText(d.key.key);
        showToast('新 Key 已生成并复制');
        loadVirtualKeys();
      } catch (e) { showToast('创建失败: ' + e.message); }
    }
    function toggleVirtualKeyById(id) {
      const k = window._keysMap && window._keysMap[id];
      if (k) toggleVirtualKey({ ...k });
    }
    async function toggleVirtualKey(k) {
      k.enabled = !k.enabled;
      const res = await fetch(API_BASE + '/api/ops/keys', { method: 'PUT', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(k) });
      if (res.ok) { showToast('已更新 Key 状态'); loadVirtualKeys(); }
    }
    async function deleteVirtualKey(id, name) {
      if (!confirm('确认永久吊销 Key「' + name + '」？吊销后使用该 Key 的客户端会立即 401。')) return;
      const res = await fetch(API_BASE + '/api/ops/keys?id=' + encodeURIComponent(id), { method: 'DELETE' });
      if (res.ok) { showToast('已吊销 Key'); loadVirtualKeys(); }
    }

    async function loadOpsSettings() {
      try {
        const d = await (await fetch(API_BASE + '/api/ops/settings')).json();
        document.getElementById('setPkOnly').checked = !!d.passkey_only;
        const n = d.notify || {};
        document.getElementById('setNotifyEn').checked = !!n.enabled;
        document.getElementById('setCooldown').value = n.cooldown_minutes || 360;
        document.getElementById('setBark').value = n.bark_url || '';
        document.getElementById('setTgTok').value = n.telegram_token || '';
        document.getElementById('setTgChat').value = n.telegram_chat_id || '';
        document.getElementById('setFeishu').value = n.feishu_webhook || '';
        document.getElementById('setDing').value = n.dingtalk_webhook || '';
        const nb = document.getElementById('notifyBadge');
        nb.className = n.enabled ? 'badge ok' : 'badge muted';
        nb.textContent = n.enabled ? '推送已开启' : '未启用';
      } catch {}
    }
    async function saveOpsSettings() {
      const payload = {
        passkey_only: document.getElementById('setPkOnly').checked,
        notify: {
          enabled: document.getElementById('setNotifyEn').checked,
          cooldown_minutes: Number(document.getElementById('setCooldown').value || 360),
          bark_url: document.getElementById('setBark').value.trim(),
          telegram_token: document.getElementById('setTgTok').value.trim(),
          telegram_chat_id: document.getElementById('setTgChat').value.trim(),
          feishu_webhook: document.getElementById('setFeishu').value.trim(),
          dingtalk_webhook: document.getElementById('setDing').value.trim(),
        }
      };
      const res = await fetch(API_BASE + '/api/ops/settings', { method: 'PUT', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(payload) });
      const d = await res.json();
      if (!res.ok) { showToast(d.error || '保存失败'); return; }
      showToast('配置已保存');
      loadOpsSettings();
    }
    async function testNotify() {
      const res = await fetch(API_BASE + '/api/ops/notify/test', { method: 'POST' });
      const d = await res.json();
      if (!res.ok) { showToast(d.error || '测试失败'); return; }
      showToast('测试结果: ' + JSON.stringify(d.results));
    }

    window._fbMap = Object.create(null);
    async function loadFallbacks() {
      const box = document.getElementById('fbList');
      if (!box) return;
      try {
        const d = await (await fetch(API_BASE + '/api/ops/fallbacks')).json();
        const list = d.fallbacks || [];
        window._fbMap = Object.create(null);
        list.forEach(fb => { window._fbMap[fb.id] = fb; });
        if (!list.length) { box.innerHTML = '<div class="small">暂未配置兜底上游（上方表单可随时添加 OpenRouter / DeepSeek / Ollama）</div>'; return; }
        box.innerHTML = list.map(fb =>
          '<div class="copy-row">' +
            '<div><span class="badge ' + (fb.enabled ? 'ok' : 'muted') + '" style="margin-right:6px;">' + (fb.enabled ? '启用' : '停用') + '</span>' +
            '<b>' + escHtml(fb.name) + '</b> <span class="mono small">' + escHtml(fb.base_url) + '</span>' +
            '<div class="small">匹配: ' + escHtml(fb.model_prefixes || '*') + ' · Key: ' + escHtml(fb.api_key || '无') + '</div></div>' +
            '<div style="display:flex;gap:5px;">' +
              '<button class="btn-sm" data-id="' + escHtml(fb.id) + '" onclick="toggleFallbackById(this.dataset.id)">' + (fb.enabled ? '停用' : '启用') + '</button>' +
              '<button class="btn-sm btn-danger" data-id="' + escHtml(fb.id) + '" onclick="deleteFallback(this.dataset.id)">删除</button>' +
            '</div></div>'
        ).join('');
      } catch (e) { box.textContent = '加载失败: ' + e.message; }
    }
    async function addFallback() {
      const payload = {
        name: document.getElementById('fbName').value.trim(),
        base_url: document.getElementById('fbUrl').value.trim(),
        api_key: document.getElementById('fbKey').value.trim(),
        model_prefixes: document.getElementById('fbPrefixes').value.trim() || '*',
        enabled: true, priority: 10
      };
      if (!payload.name || !payload.base_url) { showToast('请填写名称与 Base URL'); return; }
      const res = await fetch(API_BASE + '/api/ops/fallbacks', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(payload) });
      if (res.ok) {
        document.getElementById('fbName').value = '';
        document.getElementById('fbUrl').value = '';
        document.getElementById('fbKey').value = '';
        showToast('已添加兜底上游');
        loadFallbacks();
      }
    }
    function toggleFallbackById(id) {
      const fb = window._fbMap && window._fbMap[id];
      if (fb) toggleFallback({ ...fb });
    }
    async function toggleFallback(fb) {
      fb.enabled = !fb.enabled;
      fb.api_key = ''; // preserve stored key
      const res = await fetch(API_BASE + '/api/ops/fallbacks', { method: 'PUT', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(fb) });
      if (res.ok) { showToast('已更新'); loadFallbacks(); }
    }
    async function deleteFallback(id) {
      if (!confirm('确认删除该兜底上游？')) return;
      const res = await fetch(API_BASE + '/api/ops/fallbacks?id=' + encodeURIComponent(id), { method: 'DELETE' });
      if (res.ok) { showToast('已删除'); loadFallbacks(); }
    }

    async function loadOpsLogs() {
      const tb = document.getElementById('logsBody');
      if (!tb) return;
      const errOnly = document.getElementById('logErrOnly')?.checked ? '1' : '0';
      try {
        const d = await (await fetch(API_BASE + '/api/ops/logs?limit=50&errors_only=' + errOnly)).json();
        const list = d.logs || [];
        if (!list.length) { tb.innerHTML = '<tr><td colspan="8" class="small" style="text-align:center;padding:16px;">暂无日志记录</td></tr>'; return; }
        tb.innerHTML = list.map(l => {
          const stCls = l.status >= 200 && l.status < 300 ? 'ok' : (l.status === 429 ? 'warn' : 'err');
          return '<tr>' +
            '<td class="mono small">' + fmtTime(new Date(l.ts).toISOString()) + '</td>' +
            '<td class="small">' + escHtml(l.key_name || l.key_id || '-') + '</td>' +
            '<td><span class="badge muted">' + escHtml(l.backend) + (l.failover ? ' ↪' : '') + '</span></td>' +
            '<td class="mono">' + escHtml(l.model || '-') + '</td>' +
            '<td><span class="badge ' + stCls + '">' + l.status + '</span></td>' +
            '<td class="mono small">' + fmtMs(l.ttft_ms) + ' / ' + fmtMs(l.duration_ms) + '</td>' +
            '<td class="mono small">' + fmtNum(l.total_tokens || 0) + '</td>' +
            '<td class="small" style="max-width:260px;overflow:hidden;text-overflow:ellipsis;white-space:nowrap;" title="' + escHtml(l.error_snippet || '') + '">' + escHtml(l.error_snippet || '-') + '</td>' +
          '</tr>';
        }).join('');
      } catch (e) { tb.innerHTML = '<tr><td colspan="8" class="small">加载失败: ' + escHtml(e.message) + '</td></tr>'; }
    }

    async function loadData(refresh=false) {
      const btn = document.getElementById('refreshBtn');
      btn.disabled = true; btn.textContent = '刷新中...';
      try {
        const resp = await fetch(API_BASE + '/api/dashboard?' + buildRangeQuery() + (refresh ? '&refresh=1' : ''));
        if (resp.status === 401) { location.reload(); return; }
        const d = await resp.json();
        document.getElementById('ts').textContent = d.timestamp || '';
        renderLocalRouterBadges(d.router);
        renderPublicURLs(d.public_urls);
        const pk = d.passkey_count || 0;
        const pkBadge = document.getElementById('pkStatusBadge');
        if (d.local_proxy) {
          document.getElementById('bindPkBtn').style.display = 'none';
          document.getElementById('logoutBtn').style.display = 'none';
          pkBadge.style.display = 'none';
        } else if (pk > 0) {
          pkBadge.className = 'badge ok';
          pkBadge.textContent = '🔑 ' + pk + ' Passkey' + (d.passkey_only ? ' (独占)' : '');
        } else {
          pkBadge.className = 'badge warn';
          pkBadge.textContent = '尚未绑定 Passkey（点右上角绑定指纹）';
        }
        if (d.api_key) {
          cachedApiKey = d.api_key;
          document.getElementById('keyMask').textContent = d.api_key.slice(0, 16) + '...' + d.api_key.slice(-4);
        }
        renderNotices(d);
        renderKPIs(d);
        renderHourlyChart(d);
        renderTopModels(d);
        renderLatencyAndKeys(d);
        renderAccounts(d);
        renderGPTAccounts(d);
        if (refresh) showToast('已刷新最新配额与统计');
      } catch (e) {
        showToast('读取失败: ' + e.message);
      } finally {
        btn.disabled = false; btn.textContent = '刷新额度';
      }
    }

    async function runPing() {
      const btn = document.getElementById('pingBtn');
      const bar = document.getElementById('pingBar');
      btn.disabled = true; btn.textContent = '实测中...';
      bar.classList.add('show');
      bar.innerHTML = '<span class="small">正在向手机三通道（AI Studio / Antigravity / GPT）发送实测请求...</span>';
      try {
        const resp = await fetch(API_BASE + '/api/dashboard?' + buildRangeQuery() + '&ping=1');
        if (resp.status === 401) { location.reload(); return; }
        const d = await resp.json();
        const p = d.ping || {};
        const aiMsg = p.aistudio?.status === 200
          ? 'AI Studio 正常：HTTP 200 · <b>' + Number(p.aistudio.ms) + 'ms</b>'
          : 'AI Studio 异常：' + escHtml(JSON.stringify(p.aistudio));
        const agyMsg = p.antigravity?.status === 200
          ? 'Antigravity 正常：HTTP 200 · <b>' + Number(p.antigravity.ms) + 'ms</b>'
          : 'Antigravity 异常：' + escHtml(JSON.stringify(p.antigravity));
        const gptMsg = p.gpt?.status === 200
          ? 'GPT / Codex 正常：HTTP 200 · <b>' + Number(p.gpt.ms) + 'ms</b>'
          : 'GPT / Codex 异常：' + escHtml(JSON.stringify(p.gpt));
        bar.innerHTML = '<span>' + aiMsg + '</span><span>' + agyMsg + '</span><span>' + gptMsg + '</span>';
      } catch (e) {
        bar.innerHTML = '<span>实测出错: ' + escHtml(e.message) + '</span>';
      } finally {
        btn.disabled = false; btn.textContent = '实测连通';
      }
    }

    loadData(false);
    setInterval(() => loadData(false), 30000);
  </script>
</body>
</html>`
