/* AI Center — front-end controller (no framework, no build step). */
(function () {
  'use strict';

  var THEME_KEY = 'ai-center-theme';
  var ONLINE_POLL_MS = 8000;

  var state = {
    room: { title: 'ห้องทำงานร่วมกัน' },
    agents: { ai1: null, ai2: null },
    messages: [],
    seqSet: new Set(),
    msgBySeq: new Map(),
    latestSeq: 0,
    totalMessages: 0,
    hasOlder: false,
    version: '',
    dataDir: '',
    executable: '',
    limits: {
      maxTextRunes: 16000,
      maxNameRunes: 40,
      maxRoleRunes: 100,
      maxInstructionsRunes: 12000,
      maxRoomTitleRunes: 60
    },
    onlineWindowS: 120,
    webhooks: { ai1: null, ai2: null },
    maxAiStreak: 6,
    maxAiStreakLimit: 50,
    defaultMaxAiStreak: 6,
    webhookRateLimit: 60,
    webhookDirty: { ai1: false, ai2: false },
    maxAiStreakDirty: false,
    sender: 'user',
    loaded: false,
    connecting: true,
    needsResync: false,
    sending: false,
    openConnectAgent: 'ai1',
    connectToken: 0,
    confirmType: null,
    lastRenderedDay: '',
    eventSource: null,
    pollTimer: null,
    presenceBound: false,
    resyncInFlight: null,
    resyncPending: false
  };

  /* ------------------------------------------------------------------ utils */

  function $(id) {
    return document.getElementById(id);
  }

  function esc(value) {
    return String(value == null ? '' : value).replace(/[&<>"']/g, function (ch) {
      return { '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[ch];
    });
  }

  function icon(name, extraClass) {
    return '<svg class="icon' + (extraClass ? ' ' + extraClass : '') + '" aria-hidden="true"><use href="#i-' + name + '"></use></svg>';
  }

  function runeLen(value) {
    return Array.from(String(value == null ? '' : value)).length;
  }

  function safeParse(text) {
    try {
      return JSON.parse(text);
    } catch (err) {
      return null;
    }
  }

  function agentName(id) {
    var a = state.agents[id];
    if (a && a.name) return a.name;
    return id === 'ai2' ? 'AI2' : 'AI1';
  }

  function agentRole(id) {
    var a = state.agents[id];
    return a && a.role ? a.role : '';
  }

  function onlineCount() {
    var n = 0;
    if (state.agents.ai1 && state.agents.ai1.online) n += 1;
    if (state.agents.ai2 && state.agents.ai2.online) n += 1;
    return n;
  }

  function mcpURL() {
    return window.location.origin + '/mcp';
  }

  function cliCommand(rest) {
    var server = window.location.origin;
    if (state.executable) {
      return '& "' + String(state.executable).replace(/"/g, '') + '" ' + rest + ' --server "' + server + '"';
    }
    return '.\\AI_Center.exe ' + rest + ' --server "' + server + '"';
  }

  function updateServerMeta() {
    var dir = state.dataDir || '';
    if ($('dataDirMini')) {
      $('dataDirMini').textContent = dir || 'data';
      $('dataDirMini').title = dir ? 'โฟลเดอร์เก็บข้อมูลจริง: ' + dir : 'โฟลเดอร์เก็บข้อมูลจริงของเซิร์ฟเวอร์นี้';
    }
    if ($('cliPathNote')) {
      var origin = window.location.origin;
      if (state.executable) {
        $('cliPathNote').textContent = 'ใช้พาธเต็มของไฟล์โปรแกรมด้านบน เรียกได้จากทุกโฟลเดอร์ • เซิร์ฟเวอร์จริง: ' + origin;
      } else {
        $('cliPathNote').textContent = 'ถ้าอยู่คนละโฟลเดอร์ ให้ใช้พาธเต็มของ AI_Center.exe แทน .\\AI_Center.exe • เซิร์ฟเวอร์จริง: ' + origin;
      }
    }
  }

  function fmtTime(iso) {
    var d = new Date(iso);
    if (isNaN(d.getTime())) return '';
    try {
      return d.toLocaleTimeString('th-TH', { hour: '2-digit', minute: '2-digit' });
    } catch (err) {
      return d.toTimeString().slice(0, 5);
    }
  }

  function fmtDateTime(iso) {
    var d = new Date(iso);
    if (isNaN(d.getTime())) return '';
    try {
      return d.toLocaleString('th-TH', { day: 'numeric', month: 'short', hour: '2-digit', minute: '2-digit' });
    } catch (err) {
      return d.toLocaleString();
    }
  }

  function dayKey(iso) {
    var d = new Date(iso);
    if (isNaN(d.getTime())) return 'unknown';
    return d.getFullYear() + '-' + d.getMonth() + '-' + d.getDate();
  }

  function dayLabel(iso) {
    var d = new Date(iso);
    if (isNaN(d.getTime())) return '';
    var now = new Date();
    var key = dayKey(iso);
    if (key === dayKey(now.toISOString())) return 'วันนี้';
    var y = new Date(now.getFullYear(), now.getMonth(), now.getDate() - 1);
    if (key === dayKey(y.toISOString())) return 'เมื่อวาน';
    try {
      return new Intl.DateTimeFormat('th-TH', { weekday: 'long', day: 'numeric', month: 'long', year: 'numeric' }).format(d);
    } catch (err) {
      return d.toLocaleDateString();
    }
  }

  function senderName(m) {
    if (m.from === 'ai1' || m.from === 'ai2') return agentName(m.from);
    return m.fromName || 'ผู้ใช้';
  }

  /* -------------------------------------------------------------- networking */

  function api(path, options) {
    options = options || {};
    var method = options.method || 'GET';
    var timeout = options.timeout || 20000;
    var controller = new AbortController();
    var timer = setTimeout(function () { controller.abort(); }, timeout);
    var init = { method: method, cache: 'no-store', signal: controller.signal, headers: { Accept: 'application/json' } };
    if (options.body !== undefined) {
      init.headers['Content-Type'] = 'application/json';
      init.body = JSON.stringify(options.body);
    }
    return fetch(path, init).then(function (res) {
      var ct = res.headers.get('content-type') || '';
      var parsed = null;
      if (ct.indexOf('application/json') !== -1) {
        return res.json().catch(function () { return null; }).then(function (data) {
          parsed = data;
          if (!res.ok) {
            var err = new Error((parsed && parsed.error) || ('เซิร์ฟเวอร์ตอบกลับสถานะ ' + res.status));
            err.status = res.status;
            throw err;
          }
          return parsed;
        });
      }
      if (!res.ok) {
        var e = new Error('เซิร์ฟเวอร์ตอบกลับสถานะ ' + res.status);
        e.status = res.status;
        throw e;
      }
      return null;
    }, function (err) {
      var wrapped = new Error(err && err.name === 'AbortError'
        ? 'เซิร์ฟเวอร์ตอบสนองช้าเกินไป — ลองใหม่อีกครั้ง'
        : 'เชื่อมต่อเซิร์ฟเวอร์ไม่ได้ — ตรวจสอบว่าโปรแกรม AI Center ยังเปิดอยู่');
      wrapped.network = true;
      throw wrapped;
    }).finally(function () {
      clearTimeout(timer);
    });
  }

  function legacyCopy(value) {
    try {
      var ta = document.createElement('textarea');
      ta.value = value;
      ta.setAttribute('readonly', '');
      ta.style.position = 'fixed';
      ta.style.top = '-1000px';
      ta.style.opacity = '0';
      document.body.appendChild(ta);
      ta.select();
      var ok = document.execCommand('copy');
      ta.remove();
      return ok;
    } catch (err) {
      return false;
    }
  }

  function copyText(text, okMessage) {
    var value = String(text == null ? '' : text);
    var write;
    if (navigator.clipboard && window.isSecureContext) {
      // If the async Clipboard API is blocked (focus/permission), fall back to execCommand.
      write = navigator.clipboard.writeText(value).then(function () { return true; }, function () {
        return legacyCopy(value);
      });
    } else {
      write = Promise.resolve(legacyCopy(value));
    }
    return write.then(function (ok) {
      if (ok) {
        if (okMessage) toast(okMessage, 'success');
        return true;
      }
      toast('คัดลอกไม่สำเร็จ — กรุณาเลือกข้อความแล้วคัดลอกเอง', 'error');
      return false;
    });
  }

  /* ----------------------------------------------------------------- toasts */

  function toast(message, type) {
    var root = $('toastRoot');
    if (!root || !message) return;
    type = type || 'info';
    while (root.children.length >= 3) root.removeChild(root.firstChild);
    var el = document.createElement('div');
    el.className = 'toast toast-' + type;
    el.setAttribute('role', type === 'error' ? 'alert' : 'status');
    var ic = document.createElement('span');
    ic.innerHTML = icon(type === 'success' ? 'check' : type === 'error' ? 'alert' : 'info');
    el.appendChild(ic.firstChild);
    var span = document.createElement('span');
    span.textContent = message;
    el.appendChild(span);
    root.appendChild(el);
    setTimeout(function () {
      el.classList.add('is-out');
      setTimeout(function () { if (el.parentNode) el.parentNode.removeChild(el); }, 240);
    }, 3200);
  }

  /* ------------------------------------------------------------------ theme */

  function systemTheme() {
    try {
      return window.matchMedia && window.matchMedia('(prefers-color-scheme: dark)').matches ? 'dark' : 'light';
    } catch (err) {
      return 'light';
    }
  }

  function applyTheme(theme) {
    var next = theme === 'dark' ? 'dark' : 'light';
    document.documentElement.setAttribute('data-theme', next);
    var use = $('themeIconUse');
    if (use) use.setAttribute('href', next === 'dark' ? '#i-sun' : '#i-moon');
    var btn = $('themeBtn');
    if (btn) {
      var label = next === 'dark' ? 'สลับเป็นโหมดสว่าง' : 'สลับเป็นโหมดมืด';
      btn.setAttribute('aria-label', label);
      btn.title = label;
    }
  }

  function initTheme() {
    var saved = null;
    try { saved = window.localStorage.getItem(THEME_KEY); } catch (err) { saved = null; }
    applyTheme(saved === 'dark' || saved === 'light' ? saved : systemTheme());
  }

  function toggleTheme() {
    var next = document.documentElement.getAttribute('data-theme') === 'dark' ? 'light' : 'dark';
    applyTheme(next);
    try { window.localStorage.setItem(THEME_KEY, next); } catch (err) { /* storage unavailable */ }
  }

  /* --------------------------------------------------------------- rendering */

  function skeletonCardHTML() {
    return '<div class="agent-card skeleton-card" aria-hidden="true">' +
      '<div class="sk-row"><div class="sk sk-avatar"></div><div class="sk-lines">' +
      '<div class="sk sk-line w40"></div><div class="sk sk-line w70"></div><div class="sk sk-line w30"></div>' +
      '</div></div>' +
      '<div class="skeleton-block"><div class="sk sk-line w90"></div><div class="sk sk-line w100"></div>' +
      '<div class="sk sk-line w80"></div><div class="sk sk-line w60"></div></div></div>';
  }

  function renderSkeletons() {
    $('agentSlot1').innerHTML = skeletonCardHTML();
    $('agentSlot2').innerHTML = skeletonCardHTML();
    var tl = $('timeline');
    tl.classList.remove('is-empty');
    tl.innerHTML = '<div class="skeleton-block" style="margin-top:0;gap:22px" aria-hidden="true">' +
      '<div class="skeleton-msg"><div class="sk sk-avatar"></div><div class="sk skeleton-bubble w50"></div></div>' +
      '<div class="skeleton-msg is-right"><div class="sk sk-avatar"></div><div class="sk skeleton-bubble w60"></div></div>' +
      '<div class="skeleton-msg is-center"><div class="sk skeleton-bubble w40"></div></div>' +
      '<div class="skeleton-msg"><div class="sk sk-avatar"></div><div class="sk skeleton-bubble w40"></div></div>' +
      '</div>';
    $('chatSubtitle').textContent = 'กำลังโหลดห้อง...';
  }

  function agentCardHTML(id) {
    var a = state.agents[id] || { name: id === 'ai1' ? 'AI1' : 'AI2', role: '', instructions: '', online: false, lastSeenAt: null };
    var num = id === 'ai1' ? '01' : '02';
    var name = a.name || (id === 'ai1' ? 'AI1' : 'AI2');
    var role = a.role || 'ยังไม่ได้กำหนดบทบาท';
    var instr = a.instructions || '';
    var online = !!a.online;
    var instrMeta = instr ? runeLen(instr).toLocaleString('th-TH') + ' ตัวอักษร' : 'ยังว่าง';
    return '<article class="agent-card" data-agent="' + id + '">' +
      '<div class="agent-head">' +
      '<div class="agent-avatar" aria-hidden="true">' + num + '</div>' +
      '<div class="agent-id">' +
      '<span class="eyebrow">' + id.toUpperCase() + '</span>' +
      '<h2 class="agent-name" title="' + esc(name) + '">' + esc(name) + '</h2>' +
      '<span class="presence' + (online ? ' is-online' : '') + '" data-presence="' + id + '">' +
      '<span class="presence-dot" aria-hidden="true"></span>' +
      '<span data-presence-text>' + (online ? 'พร้อมทำงาน' : 'ยังไม่เชื่อมต่อ') + '</span>' +
      '</span>' +
      '</div>' +
      '</div>' +
      '<p class="agent-role" title="' + esc(role) + '">' + esc(role) + '</p>' +
      '<div class="agent-instructions">' +
      '<div class="section-label"><span>INSTRUCTIONS</span><span>' + esc(instrMeta) + '</span></div>' +
      '<p class="instructions-text">' + esc(instr || 'ยังไม่มีคำแนะนำ — กดแก้ไขเพื่อกำหนดหน้าที่และกติกาให้ AI ตัวนี้') + '</p>' +
      '</div>' +
      '<div class="agent-actions">' +
      '<button type="button" class="btn btn-soft btn-sm" data-edit-agent="' + id + '">' + icon('edit') + '<span>แก้ไข</span></button>' +
      '<button type="button" class="btn btn-outline btn-sm" data-copy-brief="' + id + '">' + icon('copy') + '<span>คัดลอกพรอมป์</span></button>' +
      '</div>' +
      '<div class="agent-stats">' +
      '<span>คู่สนทนา: <b data-peer-name="' + id + '">—</b></span>' +
      '<span data-agent-seen="' + id + '">—</span>' +
      '</div>' +
      '</article>';
  }

  function renderAgents() {
    $('agentSlot1').innerHTML = agentCardHTML('ai1');
    $('agentSlot2').innerHTML = agentCardHTML('ai2');
    applyNames();
    updatePresenceUI();
  }

  function renderAgentCard(id) {
    var slot = $(id === 'ai1' ? 'agentSlot1' : 'agentSlot2');
    if (!slot) return;
    slot.innerHTML = agentCardHTML(id);
    applyNames();
    updatePresenceUI();
  }

  function renderRoomTitle() {
    var title = (state.room && state.room.title) || 'ห้องทำงานร่วมกัน';
    var el = $('roomTitle');
    if (el) el.textContent = title;
    var btn = $('roomTitleBtn');
    if (btn) btn.title = 'เปลี่ยนชื่อห้อง (' + title + ')';
    document.title = title + ' — AI Center';
  }

  function renderChatSubtitle() {
    var el = $('chatSubtitle');
    if (!el) return;
    var text;
    if (!state.loaded) {
      text = 'กำลังโหลดห้อง...';
    } else {
      var pair = agentName('ai1') + ' × ' + agentName('ai2');
      var count = state.totalMessages;
      text = count === 0
        ? pair + ' • ห้องพร้อมแล้ว รอข้อความแรก'
        : pair + ' • ' + count.toLocaleString('th-TH') + ' ข้อความในห้อง';
    }
    el.textContent = text;
    el.title = text;
  }

  function applyNames() {
    ['ai1', 'ai2'].forEach(function (id) {
      var name = agentName(id);
      var role = agentRole(id);
      document.querySelectorAll('[data-agent-short="' + id + '"]').forEach(function (el) {
        el.textContent = name;
        el.title = name;
      });
      document.querySelectorAll('[data-peer-name="' + id + '"]').forEach(function (el) {
        el.textContent = agentName(id === 'ai1' ? 'ai2' : 'ai1');
      });
      document.querySelectorAll('[data-connect-name="' + id + '"]').forEach(function (el) {
        el.textContent = name;
        el.title = name;
      });
      document.querySelectorAll('[data-connect-role="' + id + '"]').forEach(function (el) {
        el.textContent = role || 'ยังไม่ได้กำหนดบทบาท';
        el.title = role || '';
      });
      document.querySelectorAll('[data-webhook-name="' + id + '"]').forEach(function (el) {
        el.textContent = name;
        el.title = name;
      });
    });
    var briefName = $('briefAgentName');
    if (briefName) briefName.textContent = agentName(state.openConnectAgent);
    refreshComposerLabels();
    renderChatSubtitle();
  }

  function updatePresenceUI() {
    ['ai1', 'ai2'].forEach(function (id) {
      var a = state.agents[id] || {};
      document.querySelectorAll('[data-presence="' + id + '"]').forEach(function (el) {
        el.classList.toggle('is-online', !!a.online);
        var t = el.querySelector('[data-presence-text]');
        if (t) t.textContent = a.online ? 'พร้อมทำงาน' : 'ยังไม่เชื่อมต่อ';
      });
      document.querySelectorAll('[data-agent-seen="' + id + '"]').forEach(function (el) {
        if (a.lastSeenAt) {
          el.textContent = a.online ? 'ออนไลน์อยู่' : 'เห็นล่าสุด ' + fmtDateTime(a.lastSeenAt);
          el.title = a.online ? 'กำลังเชื่อมต่ออยู่' : 'เวลาที่เซิร์ฟเวอร์ได้รับสัญญาณล่าสุด';
        } else {
          el.textContent = 'ยังไม่เคยเชื่อมต่อ';
          el.removeAttribute('title');
        }
      });
    });
    var online = $('statOnline');
    if (online) online.textContent = onlineCount() + '/2';
  }

  function updateStats() {
    var msgs = $('statMessages');
    if (msgs) msgs.textContent = state.totalMessages.toLocaleString('th-TH');
    var seq = $('statSeq');
    if (seq) seq.textContent = String(state.latestSeq);
    var online = $('statOnline');
    if (online) online.textContent = onlineCount() + '/2';
    var ver = $('appVersion');
    if (ver && state.version) ver.textContent = 'v' + state.version;
    renderChatSubtitle();
  }

  function emptyStateHTML() {
    var n1 = agentName('ai1');
    var n2 = agentName('ai2');
    return '<div class="empty-state">' +
      '<div class="empty-visual" aria-hidden="true">' +
      '<div class="orbit"></div>' +
      '<span class="spark s1"></span><span class="spark s2"></span><span class="spark s3"></span>' +
      '<div class="node ai1">01</div>' +
      '<div class="node center">ROOM<span class="pulse-ring"></span></div>' +
      '<div class="node ai2">02</div>' +
      '</div>' +
      '<h3>ห้องนี้ยังเงียบอยู่</h3>' +
      '<p>เริ่มคุยได้สองทาง: พิมพ์ข้อความด้านล่างในชื่อผู้ใช้ หรือคัดลอกพรอมป์ไปวางให้ AI แต่ละตัว แล้วให้มันเชื่อมต่อเข้าห้องนี้</p>' +
      '<div class="empty-actions">' +
      '<button type="button" class="btn btn-soft" data-copy-brief="ai1"><span class="dot dot-ai1"></span><span>คัดลอกพรอมป์ ' + esc(n1) + '</span></button>' +
      '<button type="button" class="btn btn-soft" data-copy-brief="ai2"><span class="dot dot-ai2"></span><span>คัดลอกพรอมป์ ' + esc(n2) + '</span></button>' +
      '</div>' +
      '<div class="empty-tip"><span>MCP</span><code>' + esc(mcpURL()) + '</code></div>' +
      '</div>';
  }

  function renderLoadError(err) {
    var tl = $('timeline');
    tl.classList.remove('is-empty');
    var msg = (err && err.message) ? err.message : 'เชื่อมต่อเซิร์ฟเวอร์ไม่ได้';
    tl.innerHTML = '<div class="error-state">' +
      '<div class="error-icon">' + icon('alert') + '</div>' +
      '<h3>เชื่อมต่อเซิร์ฟเวอร์ไม่ได้</h3>' +
      '<p>' + esc(msg) + '</p>' +
      '<button type="button" class="btn btn-primary" data-retry-load>' + icon('refresh') + '<span>ลองเชื่อมต่ออีกครั้ง</span></button>' +
      '</div>';
    $('chatSubtitle').textContent = 'ยังโหลดข้อมูลห้องไม่ได้';
  }

  /* ---------------------------------------------------------------- timeline */

  function isNearBottom(el) {
    return (el.scrollHeight - el.scrollTop - el.clientHeight) < 90;
  }

  function scrollTimelineToBottom(smooth) {
    var el = $('timeline');
    if (!el) return;
    if (smooth) el.scrollTo({ top: el.scrollHeight, behavior: 'smooth' });
    else el.scrollTop = el.scrollHeight;
    hideNewMsgBtn();
  }

  function showNewMsgBtn() {
    var btn = $('newMsgBtn');
    if (btn) btn.hidden = false;
  }

  function hideNewMsgBtn() {
    var btn = $('newMsgBtn');
    if (btn) btn.hidden = true;
  }

  function buildDayDivider(iso) {
    var div = document.createElement('div');
    div.className = 'day-divider';
    div.setAttribute('role', 'separator');
    div.textContent = dayLabel(iso);
    div.title = fmtDateTime(iso);
    return div;
  }

  function appendTextWithLinks(parent, text) {
    var re = /https?:\/\/[^\s<>"']+/g;
    var last = 0;
    var match;
    while ((match = re.exec(text)) !== null) {
      var url = match[0];
      var trail = '';
      while (/[.,;:!?)]$/.test(url)) {
        var ch = url.slice(-1);
        if (ch === ')' && (url.split('(').length >= url.split(')').length)) break;
        trail = ch + trail;
        url = url.slice(0, -1);
      }
      if (match.index > last) {
        parent.appendChild(document.createTextNode(text.slice(last, match.index)));
      }
      if (url) {
        var a = document.createElement('a');
        a.href = url;
        a.target = '_blank';
        a.rel = 'noopener noreferrer';
        a.textContent = url;
        parent.appendChild(a);
      }
      if (trail) parent.appendChild(document.createTextNode(trail));
      last = match.index + match[0].length;
    }
    if (last < text.length) parent.appendChild(document.createTextNode(text.slice(last)));
  }

  function buildMessageRow(m, isNew) {
    var from = (m.from === 'ai1' || m.from === 'ai2') ? m.from : 'user';
    var row = document.createElement('div');
    row.className = 'msg-row from-' + from + (isNew ? ' is-new' : '');
    row.dataset.seq = String(m.seq);

    var avatar = document.createElement('div');
    avatar.className = 'msg-avatar';
    avatar.setAttribute('aria-hidden', 'true');
    if (from === 'user') avatar.innerHTML = icon('user');
    else avatar.textContent = from === 'ai1' ? '01' : '02';

    var body = document.createElement('div');
    body.className = 'msg-body';

    var meta = document.createElement('div');
    meta.className = 'msg-meta';

    var sender = document.createElement('span');
    sender.className = 'msg-sender';
    sender.textContent = senderName(m);
    meta.appendChild(sender);

    if (from !== 'user') {
      var badge = document.createElement('span');
      badge.className = 'msg-badge ' + from;
      badge.textContent = from.toUpperCase();
      meta.appendChild(badge);
    }

    var time = document.createElement('time');
    time.className = 'msg-time';
    time.dateTime = m.createdAt || '';
    time.textContent = fmtTime(m.createdAt);
    time.title = fmtDateTime(m.createdAt);
    meta.appendChild(time);

    var seq = document.createElement('span');
    seq.className = 'msg-seq';
    seq.textContent = '#' + m.seq;
    seq.title = 'ลำดับข้อความ (seq)';
    meta.appendChild(seq);

    var bubble = document.createElement('div');
    bubble.className = 'msg-bubble';

    var text = document.createElement('span');
    text.className = 'msg-text';
    appendTextWithLinks(text, String(m.text == null ? '' : m.text));
    bubble.appendChild(text);

    var tools = document.createElement('div');
    tools.className = 'msg-tools';
    var copy = document.createElement('button');
    copy.type = 'button';
    copy.className = 'msg-copy';
    copy.dataset.copyMessage = String(m.seq);
    copy.setAttribute('aria-label', 'คัดลอกข้อความนี้');
    copy.title = 'คัดลอกข้อความ';
    copy.innerHTML = icon('copy');
    tools.appendChild(copy);
    bubble.appendChild(tools);

    body.appendChild(meta);
    body.appendChild(bubble);
    row.appendChild(avatar);
    row.appendChild(body);
    return row;
  }

  function renderTimeline(options) {
    options = options || {};
    var scroll = options.scroll || 'preserve';
    var el = $('timeline');
    if (!el) return;
    var prevTop = el.scrollTop;
    var wasNear = isNearBottom(el);
    el.replaceChildren();
    state.lastRenderedDay = '';
    hideNewMsgBtn();

    if (state.messages.length === 0) {
      el.classList.add('is-empty');
      el.innerHTML = emptyStateHTML();
      return;
    }
    el.classList.remove('is-empty');

    var frag = document.createDocumentFragment();
    if (state.hasOlder) {
      var note = document.createElement('div');
      note.className = 'history-note';
      note.textContent = 'แสดง ' + state.messages.length.toLocaleString('th-TH') + ' ข้อความล่าสุดจากทั้งหมด ' +
        state.totalMessages.toLocaleString('th-TH') + ' ข้อความ';
      frag.appendChild(note);
    }
    var lastDay = '';
    for (var i = 0; i < state.messages.length; i++) {
      var m = state.messages[i];
      var key = dayKey(m.createdAt);
      if (key !== lastDay) {
        frag.appendChild(buildDayDivider(m.createdAt));
        lastDay = key;
      }
      frag.appendChild(buildMessageRow(m, false));
    }
    state.lastRenderedDay = lastDay;
    el.appendChild(frag);

    if (scroll === 'bottom' || (scroll === 'preserve' && wasNear)) {
      el.scrollTop = el.scrollHeight;
    } else if (scroll === 'top') {
      el.scrollTop = 0;
    } else {
      el.scrollTop = prevTop;
    }
  }

  function appendMessageToDOM(m, options) {
    options = options || {};
    var el = $('timeline');
    el.classList.remove('is-empty');
    var near = isNearBottom(el);
    var key = dayKey(m.createdAt);
    if (key !== state.lastRenderedDay) {
      el.appendChild(buildDayDivider(m.createdAt));
      state.lastRenderedDay = key;
    }
    el.appendChild(buildMessageRow(m, !!options.isNew));
    if (near || options.forceScroll) {
      el.scrollTop = el.scrollHeight;
      hideNewMsgBtn();
    } else if (options.isNew) {
      showNewMsgBtn();
    }
  }

  function handleIncomingMessage(m, options) {
    options = options || {};
    if (!m || typeof m.seq !== 'number') return;
    if (!state.loaded) return;
    if (state.seqSet.has(m.seq)) {
      if (options.forceScroll) scrollTimelineToBottom();
      return;
    }
    state.seqSet.add(m.seq);
    state.msgBySeq.set(m.seq, m);
    state.messages.push(m);
    state.totalMessages += 1;
    if (m.seq > state.latestSeq) state.latestSeq = m.seq;
    updateStats();
    if (state.messages.length === 1) {
      renderTimeline({ scroll: 'bottom' });
    } else {
      appendMessageToDOM(m, { isNew: true, forceScroll: !!options.forceScroll });
    }
  }

  /* --------------------------------------------------------------- state sync */

  function applyBootstrap(data) {
    state.room = data.room || { title: 'ห้องทำงานร่วมกัน' };
    var nextAgents = { ai1: null, ai2: null };
    (data.agents || []).forEach(function (a) {
      if (a && (a.id === 'ai1' || a.id === 'ai2')) nextAgents[a.id] = a;
    });
    state.agents = nextAgents;

    state.messages = [];
    state.seqSet = new Set();
    state.msgBySeq = new Map();
    (data.messages || []).forEach(function (m) {
      if (!m || typeof m.seq !== 'number') return;
      state.messages.push(m);
      state.seqSet.add(m.seq);
      state.msgBySeq.set(m.seq, m);
    });
    state.latestSeq = typeof data.latestSeq === 'number' ? data.latestSeq : 0;
    state.totalMessages = typeof data.totalMessages === 'number' ? data.totalMessages : state.messages.length;
    state.hasOlder = !!data.hasOlder;
    if (data.version) state.version = data.version;
    if (typeof data.dataDir === 'string') state.dataDir = data.dataDir;
    if (typeof data.executable === 'string') state.executable = data.executable;
    updateServerMeta();
    if (data.limits) {
      Object.keys(state.limits).forEach(function (k) {
        if (typeof data.limits[k] === 'number' && data.limits[k] > 0) state.limits[k] = data.limits[k];
      });
    }
    if (typeof data.onlineWindowS === 'number') state.onlineWindowS = data.onlineWindowS;
    if (data.webhooks && typeof data.webhooks === 'object') {
      state.webhooks = {
        ai1: data.webhooks.ai1 || null,
        ai2: data.webhooks.ai2 || null
      };
    }
    if (typeof data.maxAiStreak === 'number') state.maxAiStreak = data.maxAiStreak;
    if (typeof data.maxAiStreakLimit === 'number' && data.maxAiStreakLimit > 0) state.maxAiStreakLimit = data.maxAiStreakLimit;
    if (typeof data.defaultMaxAiStreak === 'number') state.defaultMaxAiStreak = data.defaultMaxAiStreak;
    if (typeof data.webhookRateLimitPerMinute === 'number') state.webhookRateLimit = data.webhookRateLimitPerMinute;
    state.loaded = true;
    renderWebhookState();
  }

  function renderAll(options) {
    options = options || {};
    renderRoomTitle();
    renderAgents();
    updateStats();
    renderTimeline({ scroll: options.scroll || 'bottom' });
    updateCharHint();
    updateSendState();
  }

  function resyncOnce() {
    var wasLoaded = state.loaded;
    return api('/api/state').then(function (data) {
      var realtimeMsgs = wasLoaded ? state.messages.slice() : [];
      applyBootstrap(data);
      state.needsResync = false;
      renderAll({ scroll: 'bottom' });
      if (realtimeMsgs.length) {
        var newer = realtimeMsgs.filter(function (m) { return m.seq > state.latestSeq; })
          .sort(function (a, b) { return a.seq - b.seq; });
        for (var i = 0; i < newer.length; i++) handleIncomingMessage(newer[i], { forceScroll: true });
      }
    }, function (err) {
      if (!state.loaded) {
        renderLoadError(err);
        updateSendState();
        setConnState('offline');
      } else {
        state.needsResync = true;
        toast('ซิงก์ข้อมูลล่าสุดไม่สำเร็จ: ' + err.message, 'error');
      }
    });
  }

  function requestResync() {
    if (state.resyncInFlight) {
      state.resyncPending = true;
      return state.resyncInFlight;
    }
    state.resyncInFlight = (function run() {
      return resyncOnce().then(function () {
        if (state.resyncPending) {
          state.resyncPending = false;
          return run();
        }
      }).finally(function () {
        state.resyncInFlight = null;
        if (state.resyncPending) {
          state.resyncPending = false;
          requestResync();
        }
      });
    })();
    return state.resyncInFlight;
  }

  /* --------------------------------------------------------------------- SSE */

  function setConnState(kind) {
    var pill = $('connPill');
    var text = $('connText');
    if (!pill || !text) return;
    pill.classList.remove('is-connecting', 'is-connected', 'is-offline');
    pill.classList.add('is-' + kind);
    if (kind === 'connected') {
      text.textContent = 'เชื่อมต่อแล้ว';
      pill.title = 'เชื่อมต่อกับเซิร์ฟเวอร์แบบเรียลไทม์อยู่';
      state.connecting = false;
    } else if (kind === 'offline') {
      text.textContent = 'ขาดการเชื่อมต่อ';
      pill.title = 'การเชื่อมต่อหลุด กำลังลองเชื่อมต่อใหม่อัตโนมัติ';
      state.connecting = false;
    } else {
      text.textContent = 'กำลังเชื่อมต่อ';
      pill.title = 'กำลังเชื่อมต่อกับเซิร์ฟเวอร์';
      state.connecting = true;
    }
  }

  function connectEvents() {
    if (state.eventSource) {
      try { state.eventSource.close(); } catch (err) { /* ignore */ }
      state.eventSource = null;
    }
    setConnState('connecting');
    if (typeof EventSource === 'undefined') {
      state.needsResync = true;
      setConnState('offline');
      return;
    }
    var es = new EventSource('/api/events');
    state.eventSource = es;

    es.addEventListener('hello', function () {
      setConnState('connected');
      requestResync();
      refreshPresence();
    });

    es.addEventListener('message', function (e) {
      var m = safeParse(e.data);
      if (m) handleIncomingMessage(m);
    });

    es.addEventListener('agent', function (e) {
      var agent = safeParse(e.data);
      if (agent) handleAgentUpdated(agent);
    });

    es.addEventListener('room', function (e) {
      var room = safeParse(e.data);
      if (room) {
        state.room = room;
        renderRoomTitle();
      }
    });

    es.addEventListener('reset', function (e) {
      var data = safeParse(e.data) || {};
      if (typeof data.latestSeq === 'number' && data.latestSeq > state.latestSeq) {
        state.latestSeq = data.latestSeq;
      }
      requestResync();
    });

    es.addEventListener('webhook', function (e) {
      var data = safeParse(e.data);
      if (data) applyWebhookSettings(data);
    });

    es.addEventListener('presence', function (e) {
      var p = safeParse(e.data);
      if (!p || (p.id !== 'ai1' && p.id !== 'ai2')) return;
      var a = state.agents[p.id];
      if (!a) return;
      a.online = !!p.online;
      a.lastSeenAt = p.lastSeenAt || a.lastSeenAt || null;
      updatePresenceUI();
    });

    es.onerror = function () {
      // EventSource reconnects automatically; the server sends `hello` again on
      // success, which triggers a full resync to close any gap.
      state.needsResync = true;
      setConnState('offline');
    };
  }

  function applyPresence(presence) {
    if (!presence) return;
    ['ai1', 'ai2'].forEach(function (id) {
      var p = presence[id];
      var a = state.agents[id];
      if (!p || !a) return;
      a.online = !!p.online;
      a.lastSeenAt = p.lastSeenAt || null;
    });
    updatePresenceUI();
  }

  function refreshPresence() {
    api('/api/presence', { timeout: 8000 }).then(function (data) {
      if (data && data.presence) applyPresence(data.presence);
    }, function () { /* presence polling is best-effort */ });
  }

  function startPresencePolling() {
    if (state.pollTimer) return;
    refreshPresence();
    state.pollTimer = setInterval(function () {
      if (!document.hidden) refreshPresence();
    }, ONLINE_POLL_MS);
    if (!state.presenceBound) {
      state.presenceBound = true;
      document.addEventListener('visibilitychange', function () {
        if (document.hidden) return;
        refreshPresence();
        if (state.needsResync && state.eventSource) requestResync();
      });
    }
  }

  function handleAgentUpdated(agent) {
    if (!agent || (agent.id !== 'ai1' && agent.id !== 'ai2')) return;
    var prev = state.agents[agent.id] || {};
    state.agents[agent.id] = Object.assign({}, prev, agent);
    renderAgentCard(agent.id);
    applyNames();
    renderTimeline({ scroll: 'preserve' });
    updateStats();
    var modal = $('connectModal');
    if (modal && modal.open && state.openConnectAgent === agent.id) {
      loadBrief(agent.id);
    }
  }

  /* -------------------------------------------------------------- composer UI */

  function refreshComposerLabels() {
    var input = $('composerInput');
    if (!input) return;
    if (state.sender === 'ai1') input.placeholder = 'พิมพ์ในชื่อ ' + agentName('ai1') + '...';
    else if (state.sender === 'ai2') input.placeholder = 'พิมพ์ในชื่อ ' + agentName('ai2') + '...';
    else input.placeholder = 'พิมพ์ข้อความถึงห้อง...';
  }

  function setSender(sender) {
    if (sender !== 'user' && sender !== 'ai1' && sender !== 'ai2') sender = 'user';
    state.sender = sender;
    var wrap = $('composerWrap');
    if (wrap) wrap.setAttribute('data-sender', sender);
    document.querySelectorAll('#identitySwitch [data-sender]').forEach(function (btn) {
      var active = btn.getAttribute('data-sender') === sender;
      btn.classList.toggle('is-active', active);
      btn.setAttribute('aria-pressed', active ? 'true' : 'false');
    });
    var hint = $('simHint');
    var hintText = $('simHintText');
    if (hint) hint.hidden = sender === 'user';
    if (hintText) {
      hintText.textContent = sender === 'user' ? 'โหมดจำลอง' : 'ส่งในชื่อ ' + agentName(sender) + ' (โหมดจำลอง)';
    }
    refreshComposerLabels();
  }

  function autoGrowInput() {
    var input = $('composerInput');
    if (!input) return;
    input.style.height = 'auto';
    var next = Math.min(input.scrollHeight, 150);
    input.style.height = next + 'px';
  }

  function updateCharHint() {
    var input = $('composerInput');
    var hint = $('charHint');
    if (!input || !hint) return;
    var n = runeLen(input.value);
    var max = state.limits.maxTextRunes || 16000;
    hint.textContent = n > 0 ? (n.toLocaleString('th-TH') + ' / ' + max.toLocaleString('th-TH')) : '';
    hint.classList.toggle('is-near', n > max * 0.9);
  }

  function updateSendState() {
    var input = $('composerInput');
    var btn = $('sendBtn');
    if (!input || !btn) return;
    input.disabled = !state.loaded;
    var hasText = input.value.trim().length > 0;
    btn.disabled = !state.loaded || state.sending || !hasText;
    btn.classList.toggle('is-loading', state.sending);
  }

  function sendMessage() {
    var input = $('composerInput');
    if (!input || state.sending || !state.loaded) return;
    var original = input.value;
    var text = original.replace(/\r\n/g, '\n').trim();
    if (!text) return;
    var max = state.limits.maxTextRunes || 16000;
    if (runeLen(text) > max) {
      toast('ข้อความยาวเกินกำหนด (สูงสุด ' + max.toLocaleString('th-TH') + ' ตัวอักษร)', 'error');
      return;
    }
    var from = state.sender;
    state.sending = true;
    input.value = '';
    autoGrowInput();
    updateCharHint();
    updateSendState();

    api('/api/messages', { method: 'POST', body: { from: from, text: text } }).then(function (resp) {
      if (resp && resp.message) handleIncomingMessage(resp.message, { forceScroll: true });
    }, function (err) {
      if (input.value === '') {
        input.value = original;
        autoGrowInput();
        updateCharHint();
      }
      toast(err.message || 'ส่งข้อความไม่สำเร็จ', 'error');
    }).finally(function () {
      state.sending = false;
      updateSendState();
      if (!input.disabled) input.focus();
    });
  }

  /* ------------------------------------------------------------------ briefs */

  function fetchBrief(agentId) {
    return api('/api/agents/' + agentId + '/brief').then(function (data) {
      return (data && data.brief) || '';
    });
  }

  function copyBrief(agentId) {
    var id = agentId === 'ai2' ? 'ai2' : 'ai1';
    return fetchBrief(id).then(function (brief) {
      return copyText(brief, 'คัดลอกพรอมป์ ' + agentName(id) + ' แล้ว — ไปวางในแชทของ AI ได้เลย');
    }, function (err) {
      toast('สร้างพรอมป์ไม่สำเร็จ: ' + (err.message || 'ข้อผิดพลาดไม่ทราบสาเหตุ'), 'error');
      return false;
    });
  }

  function loadBrief(agentId) {
    var token = ++state.connectToken;
    var loading = $('briefLoading');
    var pre = $('briefText');
    if (!loading || !pre) return Promise.resolve();
    loading.hidden = false;
    return api('/api/agents/' + agentId + '/brief').then(function (data) {
      if (token !== state.connectToken || state.openConnectAgent !== agentId) return;
      pre.textContent = (data && data.brief) || '';
    }, function (err) {
      if (token !== state.connectToken) return;
      pre.textContent = 'ไม่สามารถสร้างพรอมป์ได้: ' + (err.message || 'ข้อผิดพลาดไม่ทราบสาเหตุ');
    }).finally(function () {
      if (token === state.connectToken) loading.hidden = true;
    });
  }

  function setConnectAgent(agentId, options) {
    options = options || {};
    var id = agentId === 'ai2' ? 'ai2' : 'ai1';
    state.openConnectAgent = id;
    document.querySelectorAll('[data-connect-agent]').forEach(function (tab) {
      var active = tab.getAttribute('data-connect-agent') === id;
      tab.classList.toggle('is-active', active);
      tab.setAttribute('aria-selected', active ? 'true' : 'false');
    });
    var nameEl = $('briefAgentName');
    if (nameEl) nameEl.textContent = agentName(id);

    var upper = id === 'ai1' ? 'AI1' : 'AI2';
    var peer = agentName(id === 'ai1' ? 'ai2' : 'ai1').replace(/"/g, "'");
    var briefCmd = cliCommand('brief --as ' + upper);
    var readCmd = cliCommand('read --as ' + upper + ' --since 0');
    var sendCmd = cliCommand('send --from ' + upper + ' --text "สวัสดี ' + peer + '"');
    if ($('cliBriefCmd')) $('cliBriefCmd').textContent = briefCmd;
    if ($('cliReadCmd')) $('cliReadCmd').textContent = readCmd;
    if ($('cliSendCmd')) $('cliSendCmd').textContent = sendCmd;
    updateServerMeta();

    if (options.load) return loadBrief(id);
    return Promise.resolve();
  }

  function openConnect(agentId) {
    var modal = $('connectModal');
    if (!modal) return;
    if ($('mcpUrl')) $('mcpUrl').textContent = mcpURL();
    var id = agentId || state.openConnectAgent || 'ai1';
    setConnectAgent(id === 'ai2' ? 'ai2' : 'ai1', { load: false });
    if (!modal.open) modal.showModal();
    loadBrief(state.openConnectAgent);
  }

  /* ------------------------------------------------------------ webhook modal */

  var WEBHOOK_PRESETS = {
    auto: { authMode: 'auto' },
    grok: { authMode: 'auto' },
    bearer: { authMode: 'bearer' },
    hmac: { authMode: 'hmac_sha256' },
    standard: { authMode: 'standard_webhooks' },
    apikey: { authMode: 'custom_header', authHeader: 'X-API-Key' },
    none: { authMode: 'none' }
  };

  function webhookAuthModeOf(cfg) {
    return (cfg && cfg.authMode) || 'auto';
  }

  function setSelectValue(el, value) {
    if (!el) return;
    var found = false;
    for (var i = 0; i < el.options.length; i++) {
      if (el.options[i].value === value) { found = true; break; }
    }
    el.value = found ? value : el.options[0].value;
  }

  function syncWebhookAuthFields(id) {
    var modeEl = $('webhookAuthMode_' + id);
    var mode = modeEl ? modeEl.value : 'auto';
    var headerField = $('webhookAuthHeaderField_' + id);
    if (headerField) headerField.hidden = mode !== 'custom_header';
    var secretField = $('webhookSecretField_' + id);
    var secretClear = $('webhookClearSecretLabel_' + id);
    var usesSecret = mode === 'hmac_sha256' || mode === 'standard_webhooks';
    if (secretField) secretField.hidden = !usesSecret && !(webhookConfig(id).hasSecret);
    if (secretClear) secretClear.hidden = !usesSecret && !(webhookConfig(id).hasSecret);
    renderWebhookWarning(id);
  }

  function renderWebhookWarning(id) {
    var el = $('webhookWarning_' + id);
    if (!el) return;
    var cfg = webhookConfig(id);
    var urlInput = $('webhookUrl_' + id);
    var url = urlInput ? (urlInput.value || '').trim() : (cfg.url || '');
    var enabledEl = $('webhookEnabled_' + id);
    var enabled = enabledEl ? enabledEl.checked : !!cfg.enabled;
    var modeEl = $('webhookAuthMode_' + id);
    var mode = (state.webhookDirty[id] && modeEl) ? modeEl.value : webhookAuthModeOf(cfg);
    var tokenInput = $('webhookToken_' + id);
    var typedToken = tokenInput ? (tokenInput.value || '').trim() : '';
    var clearEl = $('webhookClearToken_' + id);
    var hasToken = !!cfg.hasToken && !(clearEl && clearEl.checked);
    if (typedToken) hasToken = true;
    var secretInput = $('webhookSecret_' + id);
    var clearSecret = $('webhookClearSecret_' + id);
    var hasSecret = !!cfg.hasSecret && !(clearSecret && clearSecret.checked);
    if (secretInput && (secretInput.value || '').trim()) hasSecret = true;
    var warns = [];
    if (url && !enabled) {
      warns.push('มี URL แล้วแต่ยังไม่ได้เปิดใช้งาน — เปิดสวิตช์ "เปิดใช้งาน" เพื่อให้ ' + id.toUpperCase() + ' ถูกปลุกอัตโนมัติ');
    }
    if (url && mode !== 'none') {
      if (mode === 'hmac_sha256' || mode === 'standard_webhooks') {
        if (!hasToken && !hasSecret) warns.push('โหมดนี้ต้องใช้ Token หรือ Secret สำหรับเซ็นคำขอ แต่ยังไม่ได้ตั้งค่า');
      } else if (!hasToken) {
        warns.push('ยังไม่ได้ตั้งค่า Token — ปลายทางที่ต้องยืนยันตัวตน (เช่น Grok Bot / Cursor, Qoder) จะตอบ 401/403 · ถ้าปลายทางไม่ต้องยืนยันตัวตนให้เลือก "ไม่ส่งข้อมูลยืนยันตัวตน"');
      }
    }
    if (typedToken && /^(authorization\s*:|bearer\s)/i.test(typedToken) && mode !== 'custom_header') {
      warns.push('พบ "Authorization:" หรือ "Bearer " นำหน้าใน Token — ระบบจะตัดออกให้อัตโนมัติตอนส่ง');
    }
    el.textContent = warns.join(' · ');
    el.hidden = warns.length === 0;
  }

  function fillWebhookOptions(id) {
    var cfg = webhookConfig(id);
    setSelectValue($('webhookAuthMode_' + id), webhookAuthModeOf(cfg));
    var header = $('webhookAuthHeader_' + id);
    if (header) header.value = cfg.authHeader || '';
    var secret = $('webhookSecret_' + id);
    if (secret) secret.value = '';
    var clearSecret = $('webhookClearSecret_' + id);
    if (clearSecret) clearSecret.checked = false;
    setSelectValue($('webhookPayload_' + id), cfg.payloadFormat || 'standard');
    setSelectValue($('webhookTrigger_' + id), cfg.trigger || 'all');
    setSelectValue($('webhookMethod_' + id), cfg.method || 'POST');
    var timeout = $('webhookTimeout_' + id);
    if (timeout) timeout.value = String(cfg.timeoutSec || 0);
    var preset = $('webhookPreset_' + id);
    if (preset) preset.value = '';
    syncWebhookAuthFields(id);
  }


  function webhookConfig(id) {
    return (state.webhooks && state.webhooks[id]) || {};
  }

  function renderWebhookStatus(id) {
    var el = $('webhookStatus_' + id);
    if (!el) return;
    var cfg = webhookConfig(id);
    el.textContent = '';
    el.classList.remove('is-idle', 'is-ok', 'is-fail');
    if (!cfg.lastAt) {
      el.classList.add('is-idle');
      el.textContent = 'ยังไม่เคยส่ง';
      return;
    }
    var delivered = !!cfg.lastDelivered;
    el.classList.add(delivered ? 'is-ok' : 'is-fail');
    var row = document.createElement('div');
    row.className = 'webhook-status-main';
    var pill = document.createElement('span');
    pill.className = 'webhook-status-pill ' + (delivered ? 'is-ok' : 'is-fail');
    var statusText = cfg.lastStatus ? ('HTTP ' + cfg.lastStatus) : 'ไม่มีการตอบกลับ';
    pill.textContent = statusText + (delivered ? ' • สำเร็จ' : ' • ไม่สำเร็จ');
    row.appendChild(pill);
    var time = document.createElement('span');
    time.className = 'webhook-status-time';
    time.textContent = fmtDateTime(cfg.lastAt);
    row.appendChild(time);
    el.appendChild(row);
    if (delivered && cfg.lastDeliveredAt) {
      var okAt = document.createElement('div');
      okAt.className = 'webhook-status-sub';
      okAt.textContent = 'ส่งสำเร็จล่าสุด: ' + fmtDateTime(cfg.lastDeliveredAt);
      el.appendChild(okAt);
    }
    if (!delivered && cfg.lastError) {
      var err = document.createElement('div');
      err.className = 'webhook-status-error';
      err.textContent = cfg.lastError;
      el.appendChild(err);
    }
  }

  function renderWebhookState() {
    var maxInput = $('maxAiStreakInput');
    if (maxInput && !state.maxAiStreakDirty && document.activeElement !== maxInput) {
      maxInput.value = String(state.maxAiStreak);
    }
    var maxHint = $('maxAiStreakHint');
    if (maxHint) {
      maxHint.textContent = '(0–' + state.maxAiStreakLimit + ', ค่าเริ่มต้น ' + state.defaultMaxAiStreak + ')';
    }

    var anyEnabled = false;
    var enabledNames = [];
    ['ai1', 'ai2'].forEach(function (id) {
      var cfg = webhookConfig(id);
      if (cfg.enabled) {
        anyEnabled = true;
        enabledNames.push(id.toUpperCase());
      }
      var badge = $('webhookBadge_' + id);
      if (badge) {
        badge.textContent = cfg.enabled ? 'เปิดใช้งาน' : 'ปิดใช้งาน';
        badge.classList.toggle('is-on', !!cfg.enabled);
      }
      var toggle = $('webhookEnabled_' + id);
      if (toggle) toggle.checked = !!cfg.enabled;
      var tokenHelp = $('webhookTokenHelp_' + id);
      if (tokenHelp) {
        tokenHelp.textContent = cfg.hasToken
          ? ('บันทึก token ไว้แล้ว: ' + (cfg.token || '••••••••') + ' — เว้นช่องว่างหากไม่ต้องการเปลี่ยน')
          : 'ยังไม่ได้ตั้งค่า token';
      }
      var clear = $('webhookClearToken_' + id);
      if (clear) {
        clear.disabled = !cfg.hasToken;
        if (!cfg.hasToken) clear.checked = false;
      }
      var urlInput = $('webhookUrl_' + id);
      if (urlInput && !state.webhookDirty[id] && document.activeElement !== urlInput) {
        urlInput.value = cfg.url || '';
      }
      var secretHelp = $('webhookSecretHelp_' + id);
      if (secretHelp) {
        secretHelp.textContent = cfg.hasSecret
          ? ('บันทึก secret ไว้แล้ว: ' + (cfg.secret || '••••••••') + ' — เว้นว่าง = ใช้ค่าเดิม')
          : 'ยังไม่ได้ตั้งค่า secret — จะใช้ Token ในการเซ็น';
      }
      var clearSecret = $('webhookClearSecret_' + id);
      if (clearSecret) {
        clearSecret.disabled = !cfg.hasSecret;
        if (!cfg.hasSecret) clearSecret.checked = false;
      }
      if (!state.webhookDirty[id]) {
        setSelectValue($('webhookAuthMode_' + id), webhookAuthModeOf(cfg));
        var headerEl = $('webhookAuthHeader_' + id);
        if (headerEl && document.activeElement !== headerEl) headerEl.value = cfg.authHeader || '';
        setSelectValue($('webhookPayload_' + id), cfg.payloadFormat || 'standard');
        setSelectValue($('webhookTrigger_' + id), cfg.trigger || 'all');
        setSelectValue($('webhookMethod_' + id), cfg.method || 'POST');
        var timeoutEl = $('webhookTimeout_' + id);
        if (timeoutEl && document.activeElement !== timeoutEl) timeoutEl.value = String(cfg.timeoutSec || 0);
      }
      syncWebhookAuthFields(id);
      renderWebhookStatus(id);
    });

    var topBtn = $('webhookBtn');
    if (topBtn) {
      topBtn.classList.toggle('is-on', anyEnabled);
      topBtn.title = enabledNames.length
        ? 'การเชื่อมต่ออัตโนมัติ / Webhook — เปิดอยู่: ' + enabledNames.join(', ')
        : 'การเชื่อมต่ออัตโนมัติ / Webhook (Auto-Wake)';
    }
  }

  function fillWebhookForm(id) {
    var cfg = webhookConfig(id);
    var urlInput = $('webhookUrl_' + id);
    var tokenInput = $('webhookToken_' + id);
    var clear = $('webhookClearToken_' + id);
    if (urlInput) urlInput.value = cfg.url || '';
    if (tokenInput) tokenInput.value = '';
    if (clear) clear.checked = false;
    fillWebhookOptions(id);
    showError($('webhookError_' + id), '');
    setBtnBusy(document.querySelector('[data-webhook-save="' + id + '"]'), false, '', 'บันทึก ' + id.toUpperCase());
    setBtnBusy(document.querySelector('[data-webhook-test="' + id + '"]'), false, '', 'ทดสอบ ' + id.toUpperCase());
    state.webhookDirty[id] = false;
  }

  function applyWebhookSettings(data) {
    if (!data) return;
    if (data.webhooks && typeof data.webhooks === 'object') {
      state.webhooks = {
        ai1: data.webhooks.ai1 || null,
        ai2: data.webhooks.ai2 || null
      };
    }
    if (typeof data.maxAiStreak === 'number') state.maxAiStreak = data.maxAiStreak;
    if (typeof data.maxAiStreakLimit === 'number' && data.maxAiStreakLimit > 0) state.maxAiStreakLimit = data.maxAiStreakLimit;
    if (typeof data.defaultMaxAiStreak === 'number') state.defaultMaxAiStreak = data.defaultMaxAiStreak;
    if (typeof data.rateLimitPerMinute === 'number' && data.rateLimitPerMinute > 0) state.webhookRateLimit = data.rateLimitPerMinute;
    renderWebhookState();
  }

  function openWebhookModal() {
    var modal = $('webhookModal');
    if (!modal) return;
    ['ai1', 'ai2'].forEach(fillWebhookForm);
    var maxInput = $('maxAiStreakInput');
    if (maxInput) maxInput.value = String(state.maxAiStreak);
    state.maxAiStreakDirty = false;
    showError($('maxAiStreakError'), '');
    setBtnBusy($('maxAiStreakSaveBtn'), false, '', 'บันทึก');
    renderWebhookState();
    if (!modal.open) modal.showModal();
    api('/api/webhooks', { timeout: 8000 }).then(function (data) {
      if (!data) return;
      applyWebhookSettings(data);
      ['ai1', 'ai2'].forEach(function (id) {
        if (state.webhookDirty[id]) return;
        var urlInput = $('webhookUrl_' + id);
        if (urlInput && document.activeElement !== urlInput) {
          urlInput.value = webhookConfig(id).url || '';
        }
      });
      if (!state.maxAiStreakDirty) {
        var input = $('maxAiStreakInput');
        if (input && document.activeElement !== input) input.value = String(state.maxAiStreak);
      }
    }, function () { /* initial state already rendered; SSE/resync will update */ });
  }

  function saveWebhookConfig(id) {
    var cfg = webhookConfig(id);
    var urlInput = $('webhookUrl_' + id);
    var tokenInput = $('webhookToken_' + id);
    var clear = $('webhookClearToken_' + id);
    var errEl = $('webhookError_' + id);
    var upper = id.toUpperCase();
    var url = (urlInput.value || '').trim();
    var token = (tokenInput.value || '').trim();
    if (!url && cfg.enabled) {
      showError(errEl, 'กรุณากรอก Webhook URL หรือปิดใช้งานก่อนบันทึก');
      urlInput.focus();
      return;
    }
    var payload = { url: url };
    if (clear && clear.checked) payload.clearToken = true;
    else if (token) payload.token = token;
    var modeEl = $('webhookAuthMode_' + id);
    if (modeEl) payload.authMode = modeEl.value || 'auto';
    var headerEl = $('webhookAuthHeader_' + id);
    if (headerEl) payload.authHeader = (headerEl.value || '').trim();
    var secretEl = $('webhookSecret_' + id);
    var clearSecretEl = $('webhookClearSecret_' + id);
    if (clearSecretEl && clearSecretEl.checked) payload.clearSecret = true;
    else if (secretEl && (secretEl.value || '').trim()) payload.secret = (secretEl.value || '').trim();
    var payloadEl = $('webhookPayload_' + id);
    if (payloadEl) payload.payloadFormat = payloadEl.value || 'standard';
    var triggerEl = $('webhookTrigger_' + id);
    if (triggerEl) payload.trigger = triggerEl.value || 'all';
    var methodEl = $('webhookMethod_' + id);
    if (methodEl) payload.method = methodEl.value || 'POST';
    var timeoutEl = $('webhookTimeout_' + id);
    if (timeoutEl) {
      var tRaw = (timeoutEl.value || '').trim();
      var tNum = tRaw === '' ? 0 : Number(tRaw);
      if (!isFinite(tNum) || Math.floor(tNum) !== tNum || tNum < 0 || tNum > 120) {
        showError(errEl, 'Timeout ต้องเป็นจำนวนเต็ม 0–120 วินาที (0 = ค่าเริ่มต้น 12)');
        timeoutEl.focus();
        return;
      }
      payload.timeoutSec = tNum;
    }
    showError(errEl, '');
    var btn = document.querySelector('[data-webhook-save="' + id + '"]');
    setBtnBusy(btn, true, 'กำลังบันทึก...', 'บันทึก ' + upper);
    api('/api/webhooks/' + id, { method: 'PUT', body: payload, timeout: 20000 }).then(function (data) {
      applyWebhookSettings(data);
      fillWebhookForm(id);
      var urlEl = $('webhookUrl_' + id);
      if (urlEl) urlEl.value = webhookConfig(id).url || '';
      renderWebhookState();
      toast('บันทึก webhook ' + upper + ' แล้ว', 'success');
    }, function (err) {
      showError(errEl, err.message || 'บันทึก webhook ไม่สำเร็จ');
    }).finally(function () {
      setBtnBusy(btn, false, '', 'บันทึก ' + upper);
    });
  }

  function toggleWebhookEnabled(id, enabled) {
    var toggle = $('webhookEnabled_' + id);
    var errEl = $('webhookError_' + id);
    var upper = id.toUpperCase();
    showError(errEl, '');
    if (toggle) toggle.disabled = true;
    api('/api/webhooks/' + id, { method: 'PUT', body: { enabled: !!enabled }, timeout: 15000 }).then(function (data) {
      applyWebhookSettings(data);
      toast((enabled ? 'เปิด' : 'ปิด') + ' Auto-Wake ' + upper + ' แล้ว', 'success');
    }, function (err) {
      showError(errEl, err.message || 'เปลี่ยนสถานะไม่สำเร็จ');
      toast(err.message || 'เปลี่ยนสถานะ Auto-Wake ไม่สำเร็จ', 'error');
      renderWebhookState();
    }).finally(function () {
      if (toggle) toggle.disabled = false;
    });
  }

  function testWebhook(id) {
    var btn = document.querySelector('[data-webhook-test="' + id + '"]');
    var errEl = $('webhookError_' + id);
    var upper = id.toUpperCase();
    if (state.webhookDirty[id]) {
      showError(errEl, 'มีค่าที่ยังไม่บันทึก — กรุณากดบันทึกก่อนทดสอบ');
      return;
    }
    showError(errEl, '');
    setBtnBusy(btn, true, 'กำลังทดสอบ...', 'ทดสอบ ' + upper);
    api('/api/webhooks/' + id + '/test', { method: 'POST', timeout: 30000 }).then(function (data) {
      if (data) applyWebhookSettings(data);
      var res = (data && data.result) || {};
      var statusEl = $('webhookStatus_' + id);
      if (res.ok) {
        toast('ทดสอบ webhook ' + upper + ' สำเร็จ (HTTP ' + res.status + ')', 'success');
      } else {
        var detail = res.error || 'ไม่ทราบสาเหตุ';
        var hint = '';
        if (res.status === 401 || res.status === 403) {
          hint = ' — ปลายทางปฏิเสธการยืนยันตัวตน: ตรวจ Token/Secret และวิธียืนยันตัวตนให้ตรงกับแพลตฟอร์ม';
        } else if (res.status === 404) {
          hint = ' — ไม่พบ URL ปลายทาง: ตรวจ Webhook URL';
        } else if (res.status === 405) {
          hint = ' — ปลายทางไม่รับ HTTP method นี้: ลองเปลี่ยนเป็น POST/PUT';
        } else if (!res.status) {
          hint = ' — เชื่อมต่อปลายทางไม่ได้ (DNS/เครือข่าย/timeout)';
        }
        showError(errEl, 'ทดสอบไม่สำเร็จ' + (res.status ? ' (HTTP ' + res.status + ')' : '') + ': ' + detail + hint);
        toast('ทดสอบ webhook ' + upper + ' ไม่สำเร็จ: ' + (res.status ? ('HTTP ' + res.status) : detail), 'error');
      }
      if (statusEl && res.body && !res.ok) {
        var bodyEl = document.createElement('div');
        bodyEl.className = 'webhook-status-sub';
        bodyEl.textContent = 'ปลายทางตอบกลับ: ' + String(res.body).slice(0, 500);
        statusEl.appendChild(bodyEl);
      }
      renderWebhookState();
    }, function (err) {
      showError(errEl, err.message || 'ทดสอบ webhook ไม่สำเร็จ');
      toast(err.message || 'ทดสอบ webhook ไม่สำเร็จ', 'error');
    }).finally(function () {
      setBtnBusy(btn, false, '', 'ทดสอบ ' + upper);
    });
  }

  function saveMaxAiStreak() {
    var input = $('maxAiStreakInput');
    var errEl = $('maxAiStreakError');
    var raw = (input.value || '').trim();
    var n = Number(raw);
    var limit = state.maxAiStreakLimit || 50;
    if (raw === '' || !isFinite(n) || Math.floor(n) !== n || n < 0 || n > limit) {
      showError(errEl, 'กรุณากรอกจำนวนเต็มระหว่าง 0 ถึง ' + limit);
      input.focus();
      return;
    }
    showError(errEl, '');
    var btn = $('maxAiStreakSaveBtn');
    setBtnBusy(btn, true, 'กำลังบันทึก...', 'บันทึก');
    api('/api/settings', { method: 'PUT', body: { maxAiStreak: n }, timeout: 15000 }).then(function (data) {
      state.maxAiStreakDirty = false;
      if (data) applyWebhookSettings(data);
      if (input) input.value = String(state.maxAiStreak);
      toast('บันทึก maxAiStreak = ' + state.maxAiStreak + ' แล้ว', 'success');
    }, function (err) {
      showError(errEl, err.message || 'บันทึก maxAiStreak ไม่สำเร็จ');
    }).finally(function () {
      setBtnBusy(btn, false, '', 'บันทึก');
    });
  }

  /* ------------------------------------------------------------ profile modal */

  function setBtnBusy(btn, busy, busyText, idleText) {
    if (!btn) return;
    btn.disabled = !!busy;
    var spinner = btn.querySelector('.btn-spinner');
    if (spinner) spinner.hidden = !busy;
    var text = btn.querySelector('.btn-text');
    if (text && idleText) text.textContent = busy ? (busyText || idleText) : idleText;
  }

  function showError(el, message) {
    if (!el) return;
    el.textContent = message || '';
    el.hidden = !message;
  }

  function updateProfileCounters() {
    var nameMax = state.limits.maxNameRunes || 40;
    var roleMax = state.limits.maxRoleRunes || 100;
    var instrMax = state.limits.maxInstructionsRunes || 12000;
    if ($('profileNameCount')) $('profileNameCount').textContent = runeLen($('profileName').value) + '/' + nameMax;
    if ($('profileRoleCount')) $('profileRoleCount').textContent = runeLen($('profileRole').value) + '/' + roleMax;
    if ($('profileInstrCount')) $('profileInstrCount').textContent = runeLen($('profileInstructions').value) + '/' + instrMax;
  }

  function openProfile(agentId) {
    var id = agentId === 'ai2' ? 'ai2' : 'ai1';
    var a = state.agents[id];
    if (!state.loaded || !a) {
      toast('ยังโหลดข้อมูล AI ไม่เสร็จ กรุณาลองใหม่อีกครั้ง', 'error');
      return;
    }
    $('profileAgent').value = id;
    $('profileAvatar').textContent = id === 'ai1' ? '01' : '02';
    $('profileAvatar').classList.toggle('ai2', id === 'ai2');
    $('profileEyebrow').textContent = id.toUpperCase();
    $('profileModalTitle').textContent = 'แก้ไขโปรไฟล์ ' + (a.name || id.toUpperCase());
    $('profileName').value = a.name || '';
    $('profileRole').value = a.role || '';
    $('profileInstructions').value = a.instructions || '';
    showError($('profileError'), '');
    setBtnBusy($('profileSaveBtn'), false, '', 'บันทึกโปรไฟล์');
    updateProfileCounters();
    var modal = $('profileModal');
    if (!modal.open) modal.showModal();
    setTimeout(function () {
      var input = $('profileName');
      input.focus();
      input.select();
    }, 30);
  }

  function saveProfile() {
    var id = $('profileAgent').value === 'ai2' ? 'ai2' : 'ai1';
    var name = $('profileName').value.trim();
    var role = $('profileRole').value.trim();
    var instructions = $('profileInstructions').value.trim();
    var errEl = $('profileError');
    var maxName = state.limits.maxNameRunes || 40;
    var maxRole = state.limits.maxRoleRunes || 100;
    var maxInstr = state.limits.maxInstructionsRunes || 12000;

    if (!name) { showError(errEl, 'กรุณากรอกชื่อที่แสดง'); $('profileName').focus(); return; }
    if (runeLen(name) > maxName) { showError(errEl, 'ชื่อยาวเกินกำหนด (สูงสุด ' + maxName + ' ตัวอักษร)'); $('profileName').focus(); return; }
    if (!role) { showError(errEl, 'กรุณากรอกบทบาท / หน้าที่'); $('profileRole').focus(); return; }
    if (runeLen(role) > maxRole) { showError(errEl, 'บทบาทยาวเกินกำหนด (สูงสุด ' + maxRole + ' ตัวอักษร)'); $('profileRole').focus(); return; }
    if (runeLen(instructions) > maxInstr) { showError(errEl, 'คำแนะนำยาวเกินกำหนด (สูงสุด ' + maxInstr + ' ตัวอักษร)'); $('profileInstructions').focus(); return; }
    showError(errEl, '');

    var btn = $('profileSaveBtn');
    setBtnBusy(btn, true, 'กำลังบันทึก...', 'บันทึกโปรไฟล์');
    api('/api/agents/' + id, {
      method: 'PUT',
      body: { name: name, role: role, instructions: instructions }
    }).then(function (data) {
      if (data && data.agent) handleAgentUpdated(data.agent);
      $('profileModal').close();
      toast('บันทึกโปรไฟล์ ' + (data && data.agent ? data.agent.name : name) + ' แล้ว', 'success');
    }, function (err) {
      showError(errEl, err.message || 'บันทึกโปรไฟล์ไม่สำเร็จ');
    }).finally(function () {
      setBtnBusy(btn, false, '', 'บันทึกโปรไฟล์');
    });
  }

  /* --------------------------------------------------------------- room modal */

  function updateRoomCounter() {
    var max = state.limits.maxRoomTitleRunes || 60;
    if ($('roomTitleCount')) $('roomTitleCount').textContent = runeLen($('roomTitleInput').value) + '/' + max;
  }

  function openRoomModal() {
    var input = $('roomTitleInput');
    input.value = (state.room && state.room.title) || '';
    showError($('roomError'), '');
    setBtnBusy($('roomSaveBtn'), false, '', 'บันทึกชื่อห้อง');
    updateRoomCounter();
    var modal = $('roomModal');
    if (!modal.open) modal.showModal();
    setTimeout(function () {
      input.focus();
      input.select();
    }, 30);
  }

  function saveRoom() {
    var input = $('roomTitleInput');
    var title = input.value.trim();
    var errEl = $('roomError');
    var max = state.limits.maxRoomTitleRunes || 60;
    if (!title) { showError(errEl, 'กรุณากรอกชื่อห้อง'); input.focus(); return; }
    if (runeLen(title) > max) { showError(errEl, 'ชื่อห้องยาวเกินกำหนด (สูงสุด ' + max + ' ตัวอักษร)'); input.focus(); return; }
    showError(errEl, '');
    var btn = $('roomSaveBtn');
    setBtnBusy(btn, true, 'กำลังบันทึก...', 'บันทึกชื่อห้อง');
    api('/api/room', { method: 'PUT', body: { title: title } }).then(function (data) {
      if (data && data.room) {
        state.room = data.room;
        renderRoomTitle();
      }
      $('roomModal').close();
      toast('เปลี่ยนชื่อห้องแล้ว', 'success');
    }, function (err) {
      showError(errEl, err.message || 'บันทึกชื่อห้องไม่สำเร็จ');
    }).finally(function () {
      setBtnBusy(btn, false, '', 'บันทึกชื่อห้อง');
    });
  }

  /* ------------------------------------------------------------ confirm modal */

  function openConfirm(type) {
    state.confirmType = type === 'reset' ? 'reset' : 'clear';
    var isReset = state.confirmType === 'reset';
    $('confirmTitle').textContent = isReset ? 'รีเซ็ตห้องทั้งหมด?' : 'ล้างประวัติแชท?';
    $('confirmText').textContent = isReset
      ? 'ข้อความทั้งหมดจะถูกลบ และโปรไฟล์ของ AI ทั้งสองจะถูกคืนค่าเป็นค่าเริ่มต้น การกระทำนี้ย้อนกลับไม่ได้'
      : 'ข้อความทั้งหมดในห้องจะถูกลบถาวร แต่ชื่อ บทบาท และคำแนะนำของ AI ทั้งสองจะยังคงอยู่';
    var iconBox = $('confirmIcon');
    if (iconBox) iconBox.innerHTML = icon(isReset ? 'refresh' : 'trash');
    setBtnBusy($('confirmActionBtn'), false, '', isReset ? 'รีเซ็ตห้องทั้งหมด' : 'ล้างประวัติแชท');
    var modal = $('confirmModal');
    if (!modal.open) modal.showModal();
  }

  function runConfirm() {
    var type = state.confirmType;
    if (!type) return;
    var btn = $('confirmActionBtn');
    var idle = type === 'reset' ? 'รีเซ็ตห้องทั้งหมด' : 'ล้างประวัติแชท';
    setBtnBusy(btn, true, type === 'reset' ? 'กำลังรีเซ็ต...' : 'กำลังล้าง...', idle);
    var req = type === 'reset'
      ? api('/api/reset', { method: 'POST' })
      : api('/api/messages?confirm=yes', { method: 'DELETE' });
    req.then(function (data) {
      $('confirmModal').close();
      if (type === 'reset') {
        setSender('user');
        toast('รีเซ็ตห้องเป็นค่าเริ่มต้นแล้ว', 'success');
      } else {
        var n = data && typeof data.cleared === 'number' ? data.cleared : 0;
        toast('ล้างประวัติแชทแล้ว (' + n.toLocaleString('th-TH') + ' ข้อความ)', 'success');
      }
      state.confirmType = null;
      requestResync();
    }, function (err) {
      toast(err.message || 'ดำเนินการไม่สำเร็จ', 'error');
    }).finally(function () {
      setBtnBusy(btn, false, '', idle);
    });
  }

  /* --------------------------------------------------------------------- menu */

  function setMenuOpen(open) {
    var menu = $('moreMenu');
    var btn = $('moreBtn');
    if (!menu || !btn) return;
    menu.hidden = !open;
    btn.setAttribute('aria-expanded', open ? 'true' : 'false');
  }

  function closeMenu() {
    setMenuOpen(false);
  }

  /* -------------------------------------------------------------------- setup */

  function setMiniURLs() {
    var origin = window.location.origin;
    if ($('apiMiniUrl')) {
      $('apiMiniUrl').textContent = origin + '/api/health';
      $('apiMiniUrl').title = origin + '/api/health';
    }
    if ($('mcpMiniUrl')) {
      $('mcpMiniUrl').textContent = origin + '/mcp';
      $('mcpMiniUrl').title = origin + '/mcp';
    }
    if ($('mcpUrl')) $('mcpUrl').textContent = origin + '/mcp';
    updateServerMeta();
  }

  function bindEvents() {
    $('themeBtn').addEventListener('click', toggleTheme);
    $('moreBtn').addEventListener('click', function () {
      var menu = $('moreMenu');
      setMenuOpen(menu.hidden);
    });
    document.addEventListener('click', function (e) {
      if (!e.target.closest('.menu-wrap')) closeMenu();
    });

    $('connectBtn').addEventListener('click', function () { openConnect(); });
    $('webhookBtn').addEventListener('click', openWebhookModal);
    $('guideConnectBtn').addEventListener('click', function () { openConnect(); });
    $('roomTitleBtn').addEventListener('click', openRoomModal);
    $('newMsgBtn').addEventListener('click', function () { scrollTimelineToBottom(true); });
    $('timeline').addEventListener('scroll', function () {
      if (isNearBottom($('timeline'))) hideNewMsgBtn();
    }, { passive: true });

    /* composer */
    var input = $('composerInput');
    input.addEventListener('input', function () {
      autoGrowInput();
      updateCharHint();
      updateSendState();
    });
    input.addEventListener('keydown', function (e) {
      if (e.key === 'Enter' && !e.shiftKey && !e.isComposing && e.keyCode !== 229) {
        e.preventDefault();
        sendMessage();
      }
    });
    $('sendBtn').addEventListener('click', sendMessage);
    document.querySelectorAll('#identitySwitch [data-sender]').forEach(function (btn) {
      btn.addEventListener('click', function () { setSender(btn.getAttribute('data-sender')); });
    });

    /* forms */
    $('profileForm').addEventListener('submit', function (e) {
      e.preventDefault();
      saveProfile();
    });
    $('roomForm').addEventListener('submit', function (e) {
      e.preventDefault();
      saveRoom();
    });
    ['profileName', 'profileRole', 'profileInstructions'].forEach(function (id) {
      $(id).addEventListener('input', function () {
        updateProfileCounters();
        if (!$('profileError').hidden) showError($('profileError'), '');
      });
    });
    $('roomTitleInput').addEventListener('input', function () {
      updateRoomCounter();
      if (!$('roomError').hidden) showError($('roomError'), '');
    });
    $('confirmActionBtn').addEventListener('click', runConfirm);

    /* webhook modal */
    $('maxAiStreakForm').addEventListener('submit', function (e) {
      e.preventDefault();
      saveMaxAiStreak();
    });
    $('maxAiStreakInput').addEventListener('input', function () {
      state.maxAiStreakDirty = true;
      if (!$('maxAiStreakError').hidden) showError($('maxAiStreakError'), '');
    });
    ['ai1', 'ai2'].forEach(function (id) {
      var form = document.querySelector('[data-webhook-form="' + id + '"]');
      if (form) {
        form.addEventListener('submit', function (e) {
          e.preventDefault();
          saveWebhookConfig(id);
        });
      }
      var toggle = $('webhookEnabled_' + id);
      if (toggle) {
        toggle.addEventListener('change', function () {
          toggleWebhookEnabled(id, toggle.checked);
        });
      }
      var testBtn = document.querySelector('[data-webhook-test="' + id + '"]');
      if (testBtn) testBtn.addEventListener('click', function () { testWebhook(id); });
      ['webhookUrl_' + id, 'webhookToken_' + id, 'webhookAuthHeader_' + id, 'webhookSecret_' + id, 'webhookTimeout_' + id].forEach(function (inputId) {
        var field = $(inputId);
        if (!field) return;
        field.addEventListener('input', function () {
          state.webhookDirty[id] = true;
          if (!$('webhookError_' + id).hidden) showError($('webhookError_' + id), '');
          renderWebhookWarning(id);
        });
      });
      ['webhookAuthMode_' + id, 'webhookPayload_' + id, 'webhookTrigger_' + id, 'webhookMethod_' + id].forEach(function (selId) {
        var sel = $(selId);
        if (!sel) return;
        sel.addEventListener('change', function () {
          state.webhookDirty[id] = true;
          if (!$('webhookError_' + id).hidden) showError($('webhookError_' + id), '');
          syncWebhookAuthFields(id);
        });
      });
      var preset = $('webhookPreset_' + id);
      if (preset) {
        preset.addEventListener('change', function () {
          var p = WEBHOOK_PRESETS[preset.value];
          if (!p) return;
          var modeEl = $('webhookAuthMode_' + id);
          if (modeEl) modeEl.value = p.authMode;
          var headerEl = $('webhookAuthHeader_' + id);
          if (headerEl && p.authHeader && !(headerEl.value || '').trim()) headerEl.value = p.authHeader;
          state.webhookDirty[id] = true;
          if (!$('webhookError_' + id).hidden) showError($('webhookError_' + id), '');
          syncWebhookAuthFields(id);
        });
      }
      var clearSecretL = $('webhookClearSecret_' + id);
      if (clearSecretL) {
        clearSecretL.addEventListener('change', function () {
          state.webhookDirty[id] = true;
          renderWebhookWarning(id);
        });
      }
      var enabledL = $('webhookEnabled_' + id);
      if (enabledL) enabledL.addEventListener('change', function () { renderWebhookWarning(id); });
      var clear = $('webhookClearToken_' + id);
      if (clear) {
        clear.addEventListener('change', function () {
          state.webhookDirty[id] = true;
          if (!$('webhookError_' + id).hidden) showError($('webhookError_' + id), '');
        });
      }
    });

    /* connect modal */
    $('copyBriefBtn').addEventListener('click', function () {
      var id = state.openConnectAgent;
      var btn = $('copyBriefBtn');
      if (btn.disabled) return;
      btn.disabled = true;
      fetchBrief(id).then(function (brief) {
        if (state.openConnectAgent !== id) return false;
        if ($('briefText')) $('briefText').textContent = brief;
        return copyText(brief, 'คัดลอกพรอมป์ ' + agentName(id) + ' แล้ว');
      }, function (err) {
        toast('สร้างพรอมป์ไม่สำเร็จ: ' + (err.message || 'ข้อผิดพลาดไม่ทราบสาเหตุ'), 'error');
        return false;
      }).finally(function () {
        btn.disabled = false;
      });
    });
    $('copyMcpConfigBtn').addEventListener('click', function () {
      var config = { mcpServers: { 'ai-center': { type: 'http', url: mcpURL() } } };
      copyText(JSON.stringify(config, null, 2), 'คัดลอก MCP config แล้ว');
    });

    /* dialogs: click on the backdrop closes */
    document.querySelectorAll('dialog.modal').forEach(function (dialog) {
      dialog.addEventListener('click', function (e) {
        if (e.target === dialog) dialog.close();
      });
    });

    /* delegated actions */
    document.addEventListener('click', function (e) {
      var target = e.target.closest('[data-copy-brief]');
      if (target) {
        copyBrief(target.getAttribute('data-copy-brief'));
        return;
      }
      target = e.target.closest('[data-edit-agent]');
      if (target) {
        openProfile(target.getAttribute('data-edit-agent'));
        return;
      }
      target = e.target.closest('[data-copy-target]');
      if (target) {
        var src = $(target.getAttribute('data-copy-target'));
        if (src) copyText(src.textContent, 'คัดลอกแล้ว');
        return;
      }
      target = e.target.closest('[data-copy-message]');
      if (target) {
        var msg = state.msgBySeq.get(Number(target.getAttribute('data-copy-message')));
        if (msg) copyText(msg.text, 'คัดลอกข้อความแล้ว');
        return;
      }
      target = e.target.closest('[data-connect-agent]');
      if (target) {
        setConnectAgent(target.getAttribute('data-connect-agent'), { load: true });
        return;
      }
      target = e.target.closest('[data-close-dialog]');
      if (target) {
        var dialog = target.closest('dialog');
        if (dialog) dialog.close();
        return;
      }
      target = e.target.closest('[data-menu-action]');
      if (target) {
        var action = target.getAttribute('data-menu-action');
        closeMenu();
        if (action === 'webhook') openWebhookModal();
        else openConfirm(action === 'reset' ? 'reset' : 'clear');
        return;
      }
      target = e.target.closest('[data-retry-load]');
      if (target) {
        renderSkeletons();
        updateSendState();
        connectEvents();
        requestResync();
      }
    });

    document.addEventListener('keydown', function (e) {
      if (e.key === 'Escape') closeMenu();
    });

    window.addEventListener('beforeunload', function () {
      if (state.eventSource) {
        try { state.eventSource.close(); } catch (err) { /* ignore */ }
      }
    });
  }

  function init() {
    initTheme();
    setMiniURLs();
    bindEvents();
    setSender('user');
    renderSkeletons();
    updateSendState();
    connectEvents();
    requestResync();
    startPresencePolling();
  }

  if (document.readyState === 'loading') {
    document.addEventListener('DOMContentLoaded', init);
  } else {
    init();
  }
})();
