"use strict";

const token = document.querySelector('meta[name="demo-manager-token"]').content;
const el = id => document.getElementById(id);
const app = {
  view: "library", config: null, items: [], selected: "", page: 0, loadSeq: 0,
  job: null, refreshTimer: null, notifiedJob: "", installMode: "all",
  replayPlan: null, replayPlanPath: "", replayPlanError: "", planSeq: 0,
  recStatus: null, recStatusError: "",
  viewInitialized: false,
  demoViews: {
    library: { items: null, selected: "", page: 0, query: "", filter: "all", stale: false },
    game: { items: null, selected: "", page: 0, query: "", filter: "all", stale: false }
  },
  voicesLoaded: false, installedLoaded: false,
  voicesRendered: false, installedRendered: false,
  voiceSeq: 0, installedSeq: 0,
  voiceLibraryItems: [], voiceExports: [], voiceLibrarySelected: "",
  voicePlan: null, voicePlanError: "", voicePlanSeq: 0
};
const motionReduced = window.matchMedia("(prefers-reduced-motion: reduce)");
const startup = { started: performance.now(), dismissed: false };
const pageSize = 20;
const titles = { library: "Demo 素材库", game: "游戏中的 Demo", installed: "已安装的 Bot Replay", voice: "语音与音轨", settings: "目录与设置" };
const jobTitles = { scan: "检查语音", analyze: "解析 Demo", "voice-decode": "仅解码语音 WAV", "entity-audit": "核验武器实体转移", "replay-install": "安装 Bot Replay 回放", "voice-install": "生成并安装游戏语音", "voice-adopt": "纳入管理已有游戏语音", "voice-uninstall": "卸载游戏语音", "replay-adopt": "管理已有回放", "replay-uninstall": "卸载回放", "legacy-uninstall": "移除旧版 Demo", import: "保存到素材库", "batch-scan": "批量检查语音" };

function escapeHTML(value) {
  return String(value == null ? "" : value).replace(/[&<>"']/g, ch => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" }[ch]));
}
function shortBytes(value) {
  const size = Number(value || 0);
  return size > 1024 * 1024 * 1024 ? (size / (1024 ** 3)).toFixed(2) + " GB" : (size / (1024 ** 2)).toFixed(1) + " MB";
}
function badgeForVoice(value) {
  const label = String(value || "未检查");
  const style = label.startsWith("有语音") ? "yes" : label.startsWith("无语音") ? "no" : label.startsWith("检查失败") ? "fail" : "warn";
  return '<span class="badge ' + style + '">' + escapeHTML(label) + "</span>";
}
async function api(path, method = "GET", body = undefined) {
  const options = { method, headers: { "X-Demo-Token": token } };
  if (body !== undefined) {
    options.headers["Content-Type"] = "application/json";
    options.body = JSON.stringify(body);
  }
  let response;
  try { response = await fetch(path, options); }
  catch (e) { throw new Error("连接本地管理服务失败：" + e.message); }
  let data;
  try { data = await response.json(); }
  catch { throw new Error("本地服务返回了无法解析的数据"); }
  if (!response.ok) throw new Error(data.error || ("HTTP " + response.status));
  return data;
}
async function revealInExplorer(button) {
  const request = {
    kind: button.dataset.explorerKind,
    scope: button.dataset.scope || "",
    path: button.dataset.path || "",
    mode: button.dataset.mode || ""
  };
  button.disabled = true;
  try {
    await api("/api/explorer", "POST", request);
  } catch (error) {
    toast("资源管理器无法打开：" + error.message, true);
  } finally {
    button.disabled = false;
    if (button.hasAttribute("data-root-input")) updateFolderButtons();
  }
}
function updateFolderButtons() {
  const roots = { game: "game_dir", library: "library_dir", output: "output_dir" };
  document.querySelectorAll("[data-root-input]").forEach(button => {
    const input = el(button.dataset.rootInput);
    const saved = app.config?.[roots[button.dataset.explorerKind]] || "";
    button.disabled = !saved || input.value.trim().toLowerCase() !== saved.toLowerCase();
    button.title = button.disabled ? "请先保存此目录，再打开资源管理器" : "打开已保存的目录";
  });
}
function toast(message, error = false) {
  const elem = document.createElement("div");
  elem.className = "toast" + (error ? " error" : "");
  elem.textContent = message;
  el("toastStack").appendChild(elem);
  setTimeout(() => {
    if (motionReduced.matches) { elem.remove(); return; }
    elem.classList.add("leaving");
    setTimeout(() => elem.remove(), 260);
  }, error ? 11000 : 5000);
}
function dismissSplash() {
  if (startup.dismissed) return;
  startup.dismissed = true;
  const overlay = el("startupSplash");
  if (!overlay) return;
  if (overlay.contains(document.activeElement)) {
    el("topSettings").focus({ preventScroll: true });
  }
  overlay.classList.add("is-leaving");
  overlay.setAttribute("aria-hidden", "true");
  // Remove the fixed element after its exit. It must never trap a user.
  setTimeout(() => overlay.remove(), motionReduced.matches ? 0 : 610);
}
function showWorkspace() {
  if (startup.dismissed) return;
  el("splashStatus").textContent = "工作空间已就绪";
  // A brief branded entrance; reduced-motion and Escape bypass the hold.
  const remaining = motionReduced.matches ? 0 :
    Math.max(0, 1450 - (performance.now() - startup.started));
  setTimeout(dismissSplash, remaining);
}
function setView(name) {
  if (!titles[name] || (app.viewInitialized && app.view === name)) return;
  if (app.viewInitialized && (app.view === "library" || app.view === "game")) {
    const previous = app.demoViews[app.view];
    previous.selected = app.selected;
    previous.page = app.page;
    previous.query = el("searchInput").value;
    previous.filter = el("voiceFilter").value;
    // Any in-flight scan belongs to the page we are leaving.
    app.loadSeq++;
  }
  app.view = name;
  app.viewInitialized = true;
  app.planSeq++;
  app.replayPlan = null;
  app.replayPlanPath = "";
  app.replayPlanError = "";
  app.recStatus = null;
  app.recStatusError = "";
  el("breadTitle").textContent = titles[name];
  document.querySelectorAll("[data-view]").forEach(button => {
    const active = button.dataset.view === name;
    button.classList.toggle("active", active);
    if (active) button.setAttribute("aria-current", "page");
    else button.removeAttribute("aria-current");
  });
  el("demoView").classList.toggle("hidden", name !== "library" && name !== "game");
  el("installedView").classList.toggle("hidden", name !== "installed");
  el("voiceView").classList.toggle("hidden", name !== "voice");
  el("settingsView").classList.toggle("hidden", name !== "settings");
  const topFolder = el("topOpenDir");
  const rootKind = name === "library" ? "library" : name === "game" || name === "installed" ?
    "game" : name === "voice" ? "output" : "";
  topFolder.dataset.explorerKind = rootKind;
  topFolder.disabled = !rootKind || !(app.config?.[rootKind === "game" ? "game_dir" :
    rootKind === "library" ? "library_dir" : "output_dir"]);
  if (name === "library" || name === "game") {
    const library = name === "library";
    el("demoEyebrow").textContent = library ? "01 / LIBRARY · YOUR DEMOS" : "02 / GAME · INSTALLED DEMOS";
    el("demoTitle").textContent = titles[name];
    el("demoSubtitle").textContent = library ?
      "集中管理比赛录像，检测语音并安装 full / pregame 回放。" :
      "浏览游戏目录中的 Demo，可将需要的录像复制进素材库。";
    const directory = library ? app.config?.library_dir : app.config?.game_dir;
    el("topPath").textContent = directory || "尚未配置目录";
    el("topPath").title = directory || "";
    const cached = app.demoViews[name];
    app.items = cached.items || [];
    app.selected = cached.selected;
    app.page = cached.page;
    el("searchInput").value = cached.query;
    el("voiceFilter").value = cached.filter;
    if (cached.items !== null) renderDemos();
    if (cached.items === null || cached.stale) loadDemos(true);
  } else if (name === "installed") {
    el("topPath").textContent = app.config?.game_dir || "尚未选择游戏目录";
    if (!app.installedLoaded) loadInstalled();
  } else if (name === "voice") {
    el("topPath").textContent = app.config?.output_dir || "";
    if (!app.voicesLoaded) loadVoices();
  } else {
    el("topPath").textContent = "设置仅保存在本地";
    fillSettings();
  }
}
function fillSettings() {
  const cfg = app.config || {};
  const mapping = { gameDir: "game_dir", libraryDir: "library_dir", outputDir: "output_dir", replayMode: "replay_mode", voiceMode: "voice_mode", voiceExtractor: "voice_extractor" };
  Object.entries(mapping).forEach(([id, key]) => el(id).value = cfg[key] || "");
  updateFolderButtons();
}
async function loadState() {
  const data = await api("/api/state");
  app.config = data.config;
  fillSettings();
}
async function loadDemos(keepSelection = false) {
  const view = app.view;
  if (view !== "game" && view !== "library") return;
  const seq = ++app.loadSeq;
  const cache = app.demoViews[view];
  // Only show the loading placeholder for a page that has never loaded.
  // Returning to a visited page or refreshing it must not wipe its rows.
  if (cache.items === null) {
    el("demoRows").innerHTML = '<tr class="informational"><td colspan="4" class="loading-cell is-loading">正在扫描目录列表…</td></tr>';
  }
  try {
    const result = await api("/api/demos?scope=" + view);
    if (seq !== app.loadSeq || app.view !== view) return;
    app.items = result.items || [];
    cache.items = app.items;
    cache.stale = false;
    if (!keepSelection || !app.items.find(item => item.path === app.selected)) app.selected = "";
    if (!result.configured) {
      el("demoRows").innerHTML = '<tr class="informational"><td colspan="4" class="loading-cell">尚未设置目录。点击右上角“设置目录”开始使用。</td></tr>';
    }
    if (view === "library") el("libNavCount").textContent = app.items.length;
    else el("gameNavCount").textContent = app.items.length;
    renderDemos();
  } catch (e) {
    if (seq !== app.loadSeq || app.view !== view) return;
    if (cache.items === null) {
      app.items = [];
      renderDemos();
    }
    toast("读取列表失败：" + e.message, true);
  }
}
function filteredItems() {
  const query = el("searchInput").value.trim().toLowerCase();
  const filter = el("voiceFilter").value;
  return app.items.map((item, index) => ({ item, index })).filter(({ item }) => {
    const matched = !query || (item.relative || "").toLowerCase().includes(query);
    const voice = item.voice_status || "";
    const matchedVoice = filter === "all" ||
      filter === "has" && voice.startsWith("有语音") ||
      filter === "none" && voice.startsWith("无语音") ||
      filter === "unknown" && voice.startsWith("未检查") ||
      filter === "failed" && voice.startsWith("检查失败");
    return matched && matchedVoice;
  });
}
function updateMetric(id, value) {
  const target = el(id);
  if (target.textContent === String(value)) return;
  target.textContent = value;
}
function renderDemos() {
  updateMetric("statFiles", app.items.length);
  updateMetric("statVoice", app.items.filter(i => i.voice_status?.startsWith("有语音")).length);
  updateMetric("statUnknown", app.items.filter(i => i.voice_status?.startsWith("未检查")).length);
  const filtered = filteredItems();
  const pages = Math.max(1, Math.ceil(filtered.length / pageSize));
  app.page = Math.max(0, Math.min(app.page, pages - 1));
  const selectedPage = filtered.slice(app.page * pageSize, (app.page + 1) * pageSize);
  el("listCount").textContent = "共 " + filtered.length + " 个文件";
  el("pageInfo").textContent = "第 " + (app.page + 1) + " / " + pages + " 页";
  el("prevPage").disabled = app.page <= 0;
  el("nextPage").disabled = app.page >= pages - 1;
  if (!filtered.length) {
    el("demoRows").innerHTML = '<tr class="informational"><td colspan="4" class="loading-cell">' +
      (app.items.length ? "没有匹配条件的 Demo。试试清除搜索条件。" : "当前没有可显示的 Demo。请先设置目录或放入 .dem 文件。") + "</td></tr>";
  } else {
    el("demoRows").innerHTML = selectedPage.map(({ item, index }) => {
      const folder = item.relative.slice(0, Math.max(0, item.relative.length - item.name.length)).replace(/[\\/]$/, "");
      const output = item.export_status ? '<span class="badge extra">同名输出 · ' + Number(item.export_wav || 0) + ' WAV</span>' : '<span class="small-muted">未发现</span>';
      return '<tr tabindex="0" role="row" aria-label="查看 ' + escapeHTML(item.name) +
        '" aria-selected="' + (item.path === app.selected) +
        '" data-index="' + index + '" class="' + (item.path === app.selected ? "selected" : "") + '">' +
        '<td><div class="demo-filename">' + escapeHTML(item.name) + '</div><div class="demo-subpath" title="' + escapeHTML(folder) + '">' + escapeHTML(folder || "根目录") + '</div></td>' +
        '<td>' + shortBytes(item.size) + '</td><td>' + badgeForVoice(item.voice_status) + '</td><td>' + output + '</td></tr>';
    }).join("");
  }
  renderDetails();
}
function detailPair(label, value) { return '<div class="detail-row"><span>' + escapeHTML(label) + '</span><strong>' + escapeHTML(value) + '</strong></div>'; }

function selectedReplayModes(plan) {
  return (plan?.modes || []).filter(entry => app.installMode === "all" || app.installMode === entry.mode);
}
function recProtectionButtons(scope, path, mode, total, protectedCount) {
  const known = total >= 0 && protectedCount >= 0;
  const common = ' data-rec-scope="' + scope + '" data-rec-path="' +
    escapeHTML(path) + '" data-rec-mode="' + escapeHTML(mode || "") + '"';
  return '<div class="rec-protection-actions">' +
    '<button type="button" class="btn btn-subtle btn-small"' + common +
    ' data-rec-readonly="true"' + (known && (total === protectedCount || total === 0) ? ' disabled' : '') +
    '>设为只读</button>' +
    '<button type="button" class="btn btn-subtle btn-small"' + common +
    ' data-rec-readonly="false"' + (known && protectedCount === 0 ? ' disabled' : '') +
    '>恢复可写</button></div>';
}
function installedRecControls(path) {
  return '<div class="rec-installed-controls">' +
    '<div class="rec-file-status">REC 属性：尚未检查</div>' +
    '<button type="button" class="btn btn-subtle btn-small" data-rec-inspect="installed" data-rec-path="' +
    escapeHTML(path) + '">检查 REC 状态</button>' +
    recProtectionButtons("installed", path, "", -1, -1) + '</div>';
}
function updateInstalledRecStatus(button, state) {
  const card = button.closest(".voice-card");
  if (!card) return;
  const summary = state.groups?.[0];
  if (!summary) return;
  const label = card.querySelector(".rec-file-status");
  if (label) label.textContent = "REC 只读：" + summary.read_only + " / " + summary.total + " 个";
  card.querySelectorAll("[data-rec-readonly]").forEach(control => {
    control.disabled = control.dataset.recReadonly === "true" ?
      summary.total === 0 || summary.read_only === summary.total : summary.read_only === 0;
  });
}
async function inspectRecProtection(button) {
  if (app.recBusy) return;
  const path = button.dataset.recPath;
  button.disabled = true;
  try {
    const result = await api("/api/rec-protection?scope=installed&path=" + encodeURIComponent(path));
    updateInstalledRecStatus(button, result);
  } catch (error) {
    toast("检查 REC 属性失败：" + error.message, true);
  } finally {
    if (button.isConnected) button.disabled = false;
  }
}
async function changeRecProtection(button) {
  if (app.recBusy || app.job?.state === "running") {
    toast("当前已有文件操作，请完成后再修改 REC 属性", true);
    return;
  }
  const req = {
    scope: button.dataset.recScope,
    path: button.dataset.recPath || "",
    mode: button.dataset.recMode || "",
    read_only: button.dataset.recReadonly === "true"
  };
  if (req.scope === "all-parsed" && !window.confirm(
    "确定要将整个解析输出目录内 full / pregame 的所有 REC " +
    (req.read_only ? "设为只读" : "恢复可写") + "吗？\n只修改 .rec 属性，不会修改 Demo、JSON 或 WAV。")) return;
  const card = button.closest(".voice-card");
  app.recBusy = true;
  button.disabled = true;
  let completed = false;
  try {
    const result = await api("/api/rec-protection", "POST", req);
    completed = true;
    toast((req.read_only ? "REC 已设为只读" : "REC 已恢复可写") +
      "：" + result.changed + " / " + result.total + " 个文件更新");
    if (req.scope === "parsed" && app.view === "library" && app.selected === req.path) {
      const state = await api("/api/rec-protection?scope=parsed&mode=all&path=" + encodeURIComponent(req.path));
      app.recStatus = state;
      app.recStatusError = "";
      renderReplayPlan();
    } else if (req.scope === "installed" && card) {
      const state = await api("/api/rec-protection?scope=installed&path=" + encodeURIComponent(req.path));
      if (card.isConnected) updateInstalledRecStatus(button, state);
    }
  } catch (error) {
    toast("REC 属性操作失败：" + error.message, true);
  } finally {
    app.recBusy = false;
    if (button.isConnected && (req.scope === "all-parsed" || !completed)) button.disabled = false;
  }
}
// Keep the voice buttons visible even when this Demo has only an index.
// Disabled buttons always explain the prerequisite instead of disappearing.
function voiceModeControls(row, source, surface = "library") {
  const mode = row.mode;
  const game = row.voice || { status: "missing" };
  const busy = app.job?.state === "running";
  const attribute = surface === "voice" ? "data-voice-action" : "data-action";
  const labels = {
    missing: "未安装游戏语音", ready: "已找到可播放音频",
    partial: "部分音频缺失", invalid: "游戏声音文件不完整"
  };
  let whyInstall = "";
  if (game.status !== "missing") whyInstall = "游戏声音目录已存在；不能直接覆盖";
  else if (source.status === "no-packets") whyInstall = "这份 Demo 没有录到语音包";
  else if (source.status !== "wav-ready" || source.export_mode !== "split-full") whyInstall =
    "需要先生成 split-full 分人 WAV；index 不包含可播放音频";
  else if (!row.output_ready) whyInstall = "请先解析本模式的 REC 和 rounds.json";
  const canInstall = !whyInstall && !busy;
  const canUninstall = !!game.managed && !busy;
  const uninstallReason = game.managed ?
    "卸载前会核对原始文件哈希，修改过的内容不会删除" :
    game.status === "missing" ? "尚未安装任何游戏语音" :
    "这是以前手动安装或不完整的声音；需要先验证并纳入管理，才能安全卸载";
  return '<div class="voice-mode-controls">' +
    '<div class="voice-mode-heading"><strong>' + escapeHTML(mode) +
    ' 游戏语音</strong><span class="badge ' + (game.status === "ready" ? "yes" : "warn") +
    '">' + escapeHTML(labels[game.status] || "待检查") + '</span></div>' +
    '<div class="voice-mode-detail">已找到 ' + Number(game.clips || 0) +
    ' 个音频片段' + (game.missing ? '，缺少 ' + Number(game.missing) + ' 个' : '') +
    ' · ' + (game.managed ? "受管理" : "未纳入管理") + '</div>' +
    '<div class="voice-mode-buttons">' +
    '<button type="button" class="btn btn-subtle btn-small" ' + attribute +
    '="voice-install" data-mode="' + escapeHTML(mode) + '"' +
    (canInstall ? "" : ' disabled title="' + escapeHTML(whyInstall || "有任务正在运行") + '"') +
    '>安装 ' + escapeHTML(mode) + ' 语音</button>' +
    '<button type="button" class="btn btn-subtle btn-small" ' + attribute +
    '="voice-uninstall" data-mode="' + escapeHTML(mode) + '"' +
    (canUninstall ? "" : ' disabled title="' + escapeHTML(uninstallReason) + '"') +
    '>卸载 ' + escapeHTML(mode) + ' 语音</button>' +
    (game.status === "ready" && !game.managed ?
      '<button type="button" class="btn btn-subtle btn-small" ' + attribute +
      '="voice-adopt" data-mode="' + escapeHTML(mode) + '"' +
      (busy ? " disabled" : "") + '>验证旧语音并纳入管理</button>' : '') +
    '</div><p class="voice-action-explanation">' +
    escapeHTML(whyInstall || (canInstall ? "可从已解码 WAV 生成游戏逐句声音，安装后重新载图生效。" : "") ) +
    (whyInstall ? "。 " : "") + escapeHTML(uninstallReason) + '</p></div>';
}
function voiceDecodeControls(source, rows, surface = "library") {
  const ready = source.status === "wav-ready" && source.export_mode === "split-full";
  const canDecode = !ready && !!source.decoder_ready && rows.some(row => row.output_ready) &&
    app.job?.state !== "running";
  const attribute = surface === "voice" ? "data-voice-action" : "data-action";
  const reason = ready ? "已经有分人 WAV，可以直接安装语音" :
    !rows.some(row => row.output_ready) ? "需要先解析 full 或 pregame 的 REC/rounds.json" :
    !source.decoder_ready ? "缺少 csgove.exe；请点击上方解码器设置，配置可运行的 Windows 解码器后保存" :
    "将独立解码分人 WAV，不会重写已有 REC";
  return '<div class="voice-decode-step"><button type="button" class="btn btn-subtle btn-small" ' +
    attribute + '="voice-decode"' + (canDecode ? "" : ' disabled title="' + escapeHTML(reason) + '"') +
    '>1. ' + (ready ? "分人 WAV 已就绪" : "仅解码分人 WAV（不改 REC）") +
    '</button><span>' + escapeHTML(reason) + '</span>' +
    (!source.decoder_ready ? '<button type="button" class="btn btn-subtle btn-small" ' + attribute + '="voice-settings">前往解码器设置</button>' : '') + '</div>';
}
function renderReplayPlan() {
  const host = el("replayPlan");
  if (!host || app.view !== "library") return;
  const button = el("detailsPanel").querySelector('button[data-action="replay-install"]');
  if (app.replayPlanError) {
    host.innerHTML = '<div class="install-alert">无法预览安装目标：' + escapeHTML(app.replayPlanError) + '</div>';
    if (button) button.disabled = true;
    return;
  }
  const plan = app.replayPlan;
  if (!plan || app.replayPlanPath !== app.selected) {
    host.innerHTML = '<div class="install-loading"><span class="install-spinner" aria-hidden="true"></span>正在读取 Demo 地图和安装状态…</div>';
    if (button) button.disabled = true;
    return;
  }
  const rows = selectedReplayModes(plan);
  const hasMissing = rows.some(row => row.status === "missing");
  const blocked = rows.some(row => row.status === "blocked");
  const hasExisting = rows.some(row => row.status === "existing" || row.status === "managed");
  const labels = {
    missing: "尚未安装",
    managed: "已安装 · 受管理",
    existing: "已存在 · 未管理",
    blocked: "安装位置异常"
  };
  const voice = plan.voice || {};
  const voiceLabels = {
    missing: "尚未解析语音",
    index: "只有索引 · 不含可播放音频",
    "no-packets": "没有语音包",
    "wav-ready": "已解码 WAV · 未生成游戏逐句音频",
    invalid: "语音数据不完整"
  };
  const gameVoiceLabels = {
    missing: "游戏语音未安装", invalid: "游戏语音文件不完整",
    partial: "游戏语音部分就绪", ready: "游戏语音文件已就绪"
  };
  host.innerHTML =
    '<div class="install-head"><span class="details-eyebrow">BOT REPLAY / DEPLOYMENT PREVIEW</span>' +
    '<strong>' + escapeHTML(plan.map) + '</strong></div>' +
    '<div class="install-identity"><span>地图 <strong>' + escapeHTML(plan.map) +
    '</strong></span><span>预设 <strong>' + escapeHTML(plan.demo) + '</strong></span></div>' +
    '<div class="install-voice-summary"><strong>语音解析与游戏播放</strong>' +
    '<p>当前解析设置：' + escapeHTML(voice.configured_mode || "off") +
    ' · 此 Demo：' + escapeHTML(voiceLabels[voice.status] || "未确定") +
    ' · 语音包 ' + Number(voice.packets || 0) + ' · WAV ' + Number(voice.wav_files || 0) + '</p>' +
    '<p>' + escapeHTML(voice.message || "") + '</p>' +
    (!voice.decoder_ready && voice.status === "index" ?
      '<p>当前未检测到 csgove.exe，无法从索引生成 WAV。请在设置中配置解码器，之后可直接点击“仅解码分人 WAV”。</p>' : '') +
    '<p><strong>重要：</strong>下方“安装到 Bot Replay”仅安装 REC 和游戏配套 JSON，不会安装 WAV、语音索引或游戏语音片段。</p></div>' +
    voiceDecodeControls(voice, rows) +
    (rows.some(row => row.output_ready) ?
      '<button type="button" class="btn btn-subtle btn-small folder-link" data-action="entity-audit">⌕ 核验武器实体转移（不修改 REC）</button>' : '') +
    rows.map(row =>
      '<div class="install-mode-row"><div><strong>' + escapeHTML(row.mode) +
      '</strong><span>' + (row.output_ready ? "已有解析目录 · 安装时校验" : "没有解析结果时自动解析") +
      '</span></div><span class="badge ' + (row.status === "missing" ? "no" : "warn") +
      '">' + labels[row.status] + '</span></div>' +
      '<div class="install-destination" title="' + escapeHTML(row.destination) + '">' +
      escapeHTML(row.destination) + '</div>' +
      voiceModeControls(row, voice) +
      (row.output_ready ?
        '<button type="button" class="btn btn-subtle btn-small folder-link" data-explorer-kind="parsed" data-scope="library" data-path="' +
        escapeHTML(app.selected) + '" data-mode="' + escapeHTML(row.mode) + '">▤ 查看本地解析文件</button>' +
        (app.recStatus?.groups?.find(x => x.mode === row.mode)?.exists ?
          (() => {
            const status = app.recStatus.groups.find(x => x.mode === row.mode);
            return '<div class="rec-file-status">REC 只读：' + status.read_only + ' / ' +
              status.total + ' 个</div>' +
              recProtectionButtons("parsed", app.selected, row.mode, status.total, status.read_only);
          })() :
          '<div class="rec-file-status">' + escapeHTML(app.recStatusError ||
            "正在检查 REC 只读状态…") + '</div>') : '')
    ).join("") +
    (app.installMode === "all" && rows.some(row => row.output_ready) ?
      '<div class="rec-all-actions"><span>当前 Demo 的 full + pregame</span>' +
      recProtectionButtons("parsed", app.selected, "all", -1, -1) + '</div>' : '') +
    (hasExisting ? '<p class="install-notice">已存在的模式会保留原文件，不会被新解析覆盖。需要更新旧预设时请先到安装管理页面处理。</p>' : '') +
    (blocked ? '<p class="install-alert">目标被文件或链接占用，不能安全安装。</p>' : '') +
    (hasExisting ? '<button type="button" class="btn btn-subtle btn-small install-manage" data-action="replay-manage">查看已安装的回放</button>' : '');
  if (button) {
    button.disabled = blocked || app.job?.state === "running";
    button.textContent = !hasMissing && hasExisting ? "查看已有回放" : hasExisting ? "仅安装缺少的 REC" : "▣ 安装 REC（不含语音）";
  }
}
async function loadReplayPlan(path) {
  if (!path || app.view !== "library") return;
  const seq = ++app.planSeq;
  app.replayPlanPath = path;
  app.replayPlan = null;
  app.replayPlanError = "";
  app.recStatus = null;
  app.recStatusError = "";
  renderReplayPlan();
  const current = () => seq === app.planSeq && app.view === "library" && app.selected === path;
  const preview = api("/api/replay-plan?mode=all&path=" + encodeURIComponent(path))
    .then(plan => { if (current()) { app.replayPlan = plan; renderReplayPlan(); } })
    .catch(error => { if (current()) { app.replayPlanError = error.message; renderReplayPlan(); } });
  const protection = api("/api/rec-protection?scope=parsed&mode=all&path=" + encodeURIComponent(path))
    .then(state => { if (current()) { app.recStatus = state; renderReplayPlan(); } })
    .catch(error => { if (current()) { app.recStatusError = error.message; renderReplayPlan(); } });
  await Promise.allSettled([preview, protection]);
}
function renderDetails() {
  const item = app.items.find(i => i.path === app.selected);
  const changed = app.lastDetailsPath !== (item?.path || "");
  app.lastDetailsPath = item?.path || "";
  if (!item) {
    el("detailsPanel").innerHTML = '<div class="details-placeholder"><div class="placeholder-icon">▤</div><strong>选择一份 Demo</strong><p>点击左侧任一文件，查看语音信息并快捷操作。</p></div>';
    return;
  }
  const scope = app.view;
  const game = scope === "game";
  const secondary = game ?
    '<button class="btn btn-ghost" data-action="import">复制到素材库</button>' :
    '<label class="form-label install-label" for="installMode">安装到 bot_replay 的回放模式</label>' +
    '<select id="installMode" class="full-select install-select">' +
    '<option value="all">full + pregame（全部）</option><option value="full">仅 full（完整回合）</option><option value="pregame">仅 pregame（开局）</option></select>' +
    '<div id="replayPlan" class="install-preview" aria-live="polite"></div>' +
    '<button class="btn btn-ghost" data-action="replay-install">▣ 安装到 Bot Replay</button>';
  el("detailsPanel").innerHTML =
    '<div class="details-eyebrow">SELECTED DEMO</div>' +
    '<div class="details-title">' + escapeHTML(item.name) + '</div><div class="details-subtitle" title="' + escapeHTML(item.path) + '">' + escapeHTML(item.path) + '</div>' +
    detailPair("文件大小", shortBytes(item.size)) + detailPair("修改时间", item.modified) +
    detailPair("语音状态", item.voice_status) + (item.scanned_map ? detailPair("检测到的地图", item.scanned_map) : "") +
    detailPair("已导出的 WAV", item.export_wav ? item.export_wav + " 个（同名结果）" : "无") +
    (item.voice_error ? '<p class="input-hint error-hint">检测失败：' + escapeHTML(item.voice_error) + '</p>' : "") +
    '<div class="detail-actions">' +
    '<button class="btn btn-primary" data-action="analyze">▶ 一键解析 Demo</button>' +
    '<div class="btn-secondary-row"><button class="btn btn-subtle" data-action="scan">♫ 检查语音</button><button class="btn btn-subtle" data-action="copy">复制路径</button></div>' +
    '<button type="button" class="btn btn-subtle" data-explorer-kind="demo" data-scope="' + escapeHTML(scope) +
    '" data-path="' + escapeHTML(item.path) + '">▤ 在资源管理器中定位 Demo</button>' + secondary +
    '</div>';
  el("detailsPanel").querySelectorAll("[data-action]").forEach(b => {
    if (b.dataset.action !== "copy" && b.dataset.action !== "replay-manage") b.disabled = app.job?.state === "running";
  });
  const select = el("installMode");
  if (select) {
    select.value = app.installMode;
    select.addEventListener("change", () => { app.installMode = select.value; renderReplayPlan(); });
  }
  if (select && (changed || app.replayPlanPath !== item.path)) loadReplayPlan(item.path);
  else if (select) renderReplayPlan();
}
async function copySelectedPath() {
  const item = app.items.find(i => i.path === app.selected);
  if (!item) return;
  try { await navigator.clipboard.writeText(item.path); toast("Demo 路径已复制"); }
  catch { toast("无法使用剪贴板，请手动复制右侧完整路径", true); }
}
const confirmations = {
  analyze: "现在解析这份 Demo？大型录像可能需要较长时间，且会写入解析输出目录。",
  "replay-install": "将缺少的 REC 和配套 JSON 安装到 bot_replay？\n此操作不安装语音索引、WAV 或游戏语音。已有模式不会覆盖。",
  "replay-adopt": "将这个游戏中已有的回放纳入管理？工具会验证格式并记录所有文件的哈希。此时不会移动或删除回放。",
  "replay-uninstall": "确认卸载该模式的 Bot Replay 回放？文件有修改或出现额外文件时会拒绝删除。",
  "legacy-uninstall": "移除旧版工具复制进游戏的 .dem？原始素材库文件将保留。",
  import: "把这份游戏 Demo 复制到素材库？游戏原文件会保留，已有同名文件不会被覆盖。",
  "batch-scan": "批量扫描尚未检查的 Demo？会完整读取每一份文件，素材较多时可能需要很久。"
};
async function doAction(operation, requestedMode = "") {
  if (operation === "copy") return copySelectedPath();
  if (operation === "replay-manage") { setView("installed"); return; }
  if (operation === "voice-settings") { setView("settings"); return; }
  if (app.job?.state === "running") { toast("请先完成当前任务", true); return; }
  const item = app.view === "voice" ?
    app.voiceLibraryItems.find(i => i.path === app.voiceLibrarySelected) :
    app.items.find(i => i.path === app.selected);
  if (operation !== "batch-scan" && !item) return;
  try {
    if (operation === "replay-install") {
      const plan = await api("/api/replay-plan?mode=" + encodeURIComponent(app.installMode) +
        "&path=" + encodeURIComponent(item.path));
      const missing = plan.modes.filter(row => row.status === "missing");
      const existing = plan.modes.filter(row => row.status === "existing" || row.status === "managed");
      if (plan.modes.some(row => row.status === "blocked")) {
        toast("安装目录存在异常文件或链接，已阻止安装。请到游戏目录检查。", true);
        return;
      }
      if (missing.length === 0) {
        toast("该模式已经存在，未覆盖原文件。请在安装管理页面验证并纳入管理后卸载，才能重新安装。");
        setView("installed");
        return;
      }
      const confirmation = "地图：" + plan.map + "\n预设：" + plan.demo +
        "\n将安装：" + missing.map(row => row.mode).join(" + ") +
        "\n已存在并跳过：" + (existing.map(row => row.mode).join(" + ") || "无") +
        "\n\n目标：csgo/addons/sourcemod/data/botmimic/<模式>/" + plan.map +
        "/" + plan.demo + "\n\n确定继续？";
      if (!window.confirm(confirmation)) return;
    } else if (operation === "voice-decode") {
      if (!window.confirm("仅使用已有回合信息解析语音，并通过 csgove.exe 解码分人 WAV。\n不会重新生成或覆盖 full/pregame REC；原语音索引会在解码成功后被更新，失败会保留旧结果。确定继续？")) return;
    } else if (operation === "entity-audit") {
      if (!window.confirm("独立扫描 Demo 的武器实体掉落与拾取关系，将证据写入 entity-audit。\n不会重建 REC、改变真实库存、安装游戏资源或强制任何人拾枪。确定继续？")) return;
    } else if (operation === "voice-install") {
      if (!["full", "pregame"].includes(requestedMode)) {
        toast("请先选择 full 或 pregame 的语音预设", true); return;
      }
      if (!window.confirm("将从已经解码的分人 WAV 中提取逐句 MP3，并安装到游戏 sound/botrec/" +
        requestedMode + "/ 地图及预设目录。\n不覆盖已有语音；默认不强制其他玩家下载，因此他们没有相应音频文件时听不到。\n该任务可能生成数千段音频，确定继续？")) return;
    } else if (operation === "voice-adopt") {
      if (!["full", "pregame"].includes(requestedMode)) return;
      if (!window.confirm("将当前游戏里手动安装的 " + requestedMode +
        " 游戏语音验证后纳入 Demo Studio 管理。\n只增加一个哈希清单，不改动现有 MP3/WAV；以后可从这里安全卸载。确定继续？")) return;
    } else if (operation === "voice-uninstall") {
      if (!["full", "pregame"].includes(requestedMode)) return;
      if (!window.confirm("只会卸载由 Demo Studio 生成、哈希仍匹配的 " + requestedMode +
        " 游戏语音。\n不会删除原始 Demo、REC、WAV 或其他人的自定义声音，确定继续？")) return;
    } else if (confirmations[operation] && !window.confirm(confirmations[operation])) {
      return;
    }
    const mode = operation === "replay-install" ? app.installMode :
      operation === "voice-install" || operation === "voice-adopt" || operation === "voice-uninstall" ? requestedMode : "";
    const started = await api("/api/jobs", "POST", { operation, scope: app.view === "voice" ? "library" : app.view, path: item?.path || "", mode });
    app.job = started;
    app.notifiedJob = "";
    renderTask();
    if (app.view === "voice") renderVoiceManager();
    else renderDetails();
    startPolling();
  } catch (e) {
    toast("操作无法开始：" + e.message, true);
  }
}
function renderTask() {
  const job = app.job;
  const panel = el("taskPanel");
  panel.classList.toggle("hidden", !job);
  if (!job) return;
  const running = job.state === "running";
  panel.classList.toggle("running", running);
  panel.classList.toggle("done", job.state === "done");
  panel.classList.toggle("failed", job.state === "error");
  panel.setAttribute("aria-busy", String(running));
  el("taskIcon").textContent = running ? "◌" : job.state === "done" ? "✓" : "!";
  el("taskTitle").textContent = (jobTitles[job.operation] || "操作") + (running ? " · 进行中" : job.state === "done" ? " · 已完成" : " · 失败");
  el("taskText").textContent = job.error || job.message || "正在处理";
  el("taskProgress").style.width = running ? (job.total ? Math.max(7, Math.round(job.current / job.total * 100)) + "%" : "37%") : "100%";
  panel.querySelector(".progress-track").classList.toggle("indeterminate", running && !job.total);
  el("dismissTask").classList.toggle("hidden", running);
  el("batchScan").disabled = running;
}
function startPolling() {
  if (app.refreshTimer) clearInterval(app.refreshTimer);
  app.refreshTimer = setInterval(pollJob, 1100);
}
async function pollJob() {
  try {
    const result = await api("/api/job");
    const previous = app.job;
    app.job = result.job;
    renderTask();
    if (!result.job || result.job.state === "running") return;
    if (app.refreshTimer) clearInterval(app.refreshTimer);
    app.refreshTimer = null;
    if (app.notifiedJob !== result.job.id) {
      app.notifiedJob = result.job.id;
      toast(result.job.error || result.job.message, result.job.state === "error");
      // A completed task can affect every tab. Mark hidden tabs as stale and
      // leave their current content intact until the user opens them again.
      app.demoViews.library.stale = true;
      app.demoViews.game.stale = true;
      app.installedLoaded = false;
      app.voicesLoaded = false;
      if (app.view === "library" || app.view === "game") {
        app.replayPlan = null;
        app.replayPlanPath = "";
        await loadDemos(true);
      }
      else if (app.view === "installed") await loadInstalled();
      else if (app.view === "voice") await loadVoices();
      else await loadState();
    }
    if (previous?.state === "running") renderDetails();
  } catch (e) {
    if (app.refreshTimer) clearInterval(app.refreshTimer);
    app.refreshTimer = null;
    toast("获取任务状态失败：" + e.message, true);
  }
}
function renderVoiceDemoSelector() {
  const picker = el("voiceDemoSelect");
  const term = el("voiceDemoSearch").value.trim().toLowerCase();
  const candidates = app.voiceLibraryItems.filter(item =>
    !term || (item.relative + " " + item.name).toLowerCase().includes(term));
  const selected = app.voiceLibraryItems.find(item => item.path === app.voiceLibrarySelected);
  const visible = candidates.slice(0, 300);
  if (selected && !visible.some(item => item.path === selected.path)) visible.unshift(selected);
  picker.innerHTML = '<option value="">请选择 Demo</option>' +
    visible.map(item =>
      '<option value="' + escapeHTML(item.path) + '">' + escapeHTML(item.relative || item.name) +
      '</option>').join("");
  picker.value = app.voiceLibrarySelected;
  picker.disabled = app.voiceLibraryItems.length === 0;
}
function renderVoiceManager() {
  const host = el("voiceManagePlan");
  if (!app.voiceLibrarySelected) {
    host.innerHTML = '<p class="input-hint">素材库还没有可供管理的 Demo，请先配置素材库目录并导入录像。</p>';
    return;
  }
  if (app.voicePlanError) {
    host.innerHTML = '<p class="install-alert">语音安装状态检查失败：' +
      escapeHTML(app.voicePlanError) + '</p>';
    return;
  }
  if (!app.voicePlan) {
    host.innerHTML = '<div class="install-loading"><span class="install-spinner" aria-hidden="true"></span>正在检查语音索引、分人 WAV 和游戏语音…</div>';
    return;
  }
  const plan = app.voicePlan;
  const voice = plan.voice || {};
  const labels = {
    missing: "没有语音解析结果", index: "仅索引（不能游戏播放）",
    "no-packets": "这份 Demo 未录到语音包", "wav-ready": "已经解码 WAV",
    invalid: "语音文件无效或不完整"
  };
  host.innerHTML =
    '<div class="voice-manager-summary"><strong>地图：' + escapeHTML(plan.map) +
    ' · ' + escapeHTML(plan.demo) + '</strong><span class="badge ' +
    (voice.status === "wav-ready" ? "yes" : "warn") + '">' +
    escapeHTML(labels[voice.status] || "未确认") + '</span></div>' +
    '<p class="voice-manager-context">语音包 ' + Number(voice.packets || 0) +
    ' · 分人 WAV ' + Number(voice.wav_files || 0) +
    ' · 解码器 ' + (voice.decoder_ready ? "已配置" : "未配置") + '</p>' +
    voiceDecodeControls(voice, plan.modes || [], "voice") +
    (plan.modes || []).map(row => voiceModeControls(row, voice, "voice")).join("") +
    '<p class="input-hint">游戏语音与 REC 分开安装。已存在的声音不覆盖；卸载需要通过文件哈希校验。' +
    '只有索引时仍会显示安装/卸载选项，但安装前需要先解码音频。</p>';
}
async function loadVoiceManagerPlan(path) {
  const seq = ++app.voicePlanSeq;
  app.voicePlan = null;
  app.voicePlanError = "";
  renderVoiceManager();
  if (!path) return;
  try {
    const plan = await api("/api/replay-plan?mode=all&path=" + encodeURIComponent(path));
    if (seq !== app.voicePlanSeq || app.voiceLibrarySelected !== path || app.view !== "voice") return;
    app.voicePlan = plan;
  } catch (e) {
    if (seq !== app.voicePlanSeq || app.voiceLibrarySelected !== path || app.view !== "voice") return;
    app.voicePlanError = e.message;
  }
  renderVoiceManager();
}
function chooseVoiceDemo(path) {
  if (!app.voiceLibraryItems.some(item => item.path === path)) return;
  app.voiceLibrarySelected = path;
  renderVoiceDemoSelector();
  loadVoiceManagerPlan(path);
}
async function loadVoices() {
  const list = el("voiceList");
  const seq = ++app.voiceSeq;
  if (!app.voicesRendered) {
    list.innerHTML = '<div class="loading-cell is-loading">正在读取语音索引…</div>';
  }
  try {
    const [result, library] = await Promise.all([
      api("/api/exports"),
      api("/api/demos?scope=library").catch(error => ({ items: [], error: error.message }))
    ]);
    if (seq !== app.voiceSeq) return;
    const items = result.items || [];
    app.voiceExports = items;
    app.voiceLibraryItems = library.items || [];
    const current = app.voiceLibrarySelected;
    if (!app.voiceLibraryItems.some(item => item.path === current)) {
      const lastSelected = app.demoViews.library.selected;
      const matchingExport = app.voiceLibraryItems.find(item =>
        items.some(v => (item.name || "").toLowerCase() ===
          (v.Demo || "").toLowerCase() + ".dem" &&
          (!item.scanned_map || item.scanned_map === v.Map)));
      app.voiceLibrarySelected = app.voiceLibraryItems.some(item => item.path === lastSelected) ?
        lastSelected : matchingExport?.path || app.voiceLibraryItems[0]?.path || "";
    }
    renderVoiceDemoSelector();
    if (library.error) {
      el("voiceManagePlan").textContent = "读取 Demo 素材库失败：" + library.error;
    } else {
      loadVoiceManagerPlan(app.voiceLibrarySelected);
    }
    list.innerHTML = items.length ? items.map((v, index) => {
      const files = v.Files || [];
      return '<div class="voice-card"><div class="voice-card-top"><div><h3>' + escapeHTML(v.Demo || "") + '</h3><small>地图：' + escapeHTML(v.Map || "未知") + '</small></div>' +
        '<span class="badge ' + (v.Packets > 0 ? "yes" : "no") + '">' + (v.Packets > 0 ? "已记录语音包" : "无语音包") + '</span></div>' +
        '<div class="voice-grid"><span>语音包 <strong>' + Number(v.Packets || 0) + '</strong></span><span>语音片段 <strong>' + Number(v.TurnCount || 0) +
        '</strong></span><span>WAV 文件 <strong>' + files.length + '</strong></span></div>' +
        '<div class="file-pills">' + (files.length ? files.map(file => '<span class="file-pill">' + escapeHTML(file) + '</span>').join("") : '<span class="input-hint">尚未导出 WAV；语音索引保存在 voice.json</span>') + '</div>' +
        '<div class="input-hint wordwrap">' + escapeHTML(v.Dir || "") + '</div>' +
        '<button type="button" class="btn btn-subtle btn-small folder-link" data-voice-export="' +
        index + '">管理此 Demo 的游戏语音</button> ' +
        '<button type="button" class="btn btn-subtle btn-small folder-link" data-explorer-kind="voice" data-path="' +
        escapeHTML(v.Dir || "") + '">▤ 打开语音导出目录</button></div>';
    }).join("") : '<div class="voice-card"><h3>暂无语音导出</h3><p class="input-hint">可以先选择上方 Demo，查看安装/卸载状态，再进行语音解码。</p></div>';
    app.voicesLoaded = true;
    app.voicesRendered = true;
  } catch (e) {
    if (seq !== app.voiceSeq) return;
    if (!app.voicesRendered) list.innerHTML = '<div class="voice-card">读取失败：' + escapeHTML(e.message) + '</div>';
    toast("读取语音索引失败：" + e.message, true);
  }
}
async function loadInstalled() {
  const managedPanel = el("installedList");
  const legacyPanel = el("legacyInstalls");
  const otherPanel = el("unmanagedList");
  const seq = ++app.installedSeq;
  if (!app.installedRendered) {
    managedPanel.innerHTML = '<div class="loading-cell is-loading">正在读取 Bot Replay 安装记录…</div>';
  }
  try {
    const data = await api("/api/installed");
    if (seq !== app.installedSeq) return;
    const records = data.replays || [];
    const oldCopies = data.legacy_demos || [];
    const others = (data.existing || []).filter(item => !item.managed);
    el("installedNavCount").textContent = records.length;

    managedPanel.innerHTML = records.length ? records.map((item, index) =>
      '<div class="voice-card"><div class="voice-card-top"><div><h3>' + escapeHTML(item.demo) + '</h3><small>' +
      escapeHTML(item.map) + ' · ' + escapeHTML(item.mode) + '</small></div><span class="badge yes">受管回放</span></div>' +
      '<div class="voice-grid"><span>模式 <strong>' + escapeHTML(item.mode) +
      '</strong></span><span>文件 <strong>' + (item.files || []).length + '</strong></span></div>' +
      '<p class="input-hint record-path">' + escapeHTML(item.destination) + '</p>' +
      '<div class="record-actions"><button type="button" class="btn btn-subtle btn-small" data-explorer-kind="replay" data-path="' +
      escapeHTML(item.destination) + '">▤ 打开目录</button>' +
      '<button type="button" class="btn btn-danger btn-small" data-uninstall="replay-uninstall" data-record="' + index +
      '">卸载此模式</button></div>' + installedRecControls(item.destination) + '</div>'
    ).join("") : '<div class="voice-card"><h3>暂无受管回放</h3><p class="input-hint">从素材库安装 full / pregame，或在下方将已有预设纳入管理。</p></div>';

    const warning = data.scan_error
      ? '<div class="voice-card">读取游戏预设失败：' + escapeHTML(data.scan_error) + '</div>' : '';
    otherPanel.innerHTML = warning + (others.length ? others.map((item, index) =>
      '<div class="voice-card"><div class="voice-card-top"><div><h3>' + escapeHTML(item.demo) +
      '</h3><small>' + escapeHTML(item.map) + ' · ' + escapeHTML(item.mode) +
      '</small></div><span class="badge warn">未管理</span></div>' +
      '<p class="input-hint record-path">' + escapeHTML(item.destination) + '</p>' +
      '<div class="record-actions"><button type="button" class="btn btn-subtle btn-small" data-explorer-kind="replay" data-path="' +
      escapeHTML(item.destination) + '">▤ 打开目录</button>' +
      '<button type="button" class="btn btn-subtle btn-small" data-uninstall="replay-adopt" data-record="' + index +
      '">验证并纳入管理</button></div>' + installedRecControls(item.destination) + '</div>'
    ).join("") : '<div class="input-hint">没有其他 full / pregame 回放。</div>');

    legacyPanel.innerHTML = oldCopies.length ? oldCopies.map((item, index) =>
      '<div class="voice-card"><div class="voice-card-top"><div><h3>' +
      escapeHTML(item.destination.split(/[\\/]/).pop()) +
      '</h3><small>旧版复制到游戏根目录的 .dem</small></div><span class="badge warn">旧版</span></div>' +
      '<p class="input-hint record-path">' + escapeHTML(item.destination) + '</p>' +
      '<div class="record-actions"><button type="button" class="btn btn-subtle btn-small" data-explorer-kind="legacy" data-path="' +
      escapeHTML(item.destination) + '">▤ 定位 .dem</button>' +
      '<button type="button" class="btn btn-danger btn-small" data-uninstall="legacy-uninstall" data-record="' +
      index + '">清理旧版复制</button></div></div>'
    ).join("") : '<div class="input-hint">无需清理旧版复制记录。</div>';
    app.installed = { records, old: oldCopies, others };
    app.installedLoaded = true;
    app.installedRendered = true;
  } catch (e) {
    if (seq !== app.installedSeq) return;
    if (!app.installedRendered) {
      managedPanel.textContent = "读取安装记录失败：" + e.message;
      otherPanel.textContent = "";
      legacyPanel.textContent = "";
    }
    toast("无法读取 Bot Replay 安装列表：" + e.message, true);
  }
}
async function uninstallManaged(event) {
  const button = event.target.closest("button[data-uninstall]");
  if (!button || app.job?.state === "running") return;
  const op = button.dataset.uninstall;
  const items = op === "replay-uninstall" ? app.installed?.records :
    op === "replay-adopt" ? app.installed?.others : app.installed?.old;
  const record = items?.[Number(button.dataset.record)];
  if (!record || !window.confirm(confirmations[op])) return;
  try {
    const job = await api("/api/jobs", "POST", { operation: op, scope: "installed", path: record.destination });
    app.job = job;
    app.notifiedJob = "";
    renderTask();
    startPolling();
  } catch (e) {
    toast("操作失败：" + e.message, true);
  }
}
async function saveSettings(event) {
  event.preventDefault();
  if (app.job?.state === "running") { toast("请先完成当前任务", true); return; }
  const body = {
    game_dir: el("gameDir").value.trim(), library_dir: el("libraryDir").value.trim(),
    output_dir: el("outputDir").value.trim(), replay_mode: el("replayMode").value,
    voice_mode: el("voiceMode").value, voice_extractor: el("voiceExtractor").value.trim()
  };
  const btn = el("saveSettings");
  btn.disabled = true;
  try {
    const result = await api("/api/settings", "POST", body);
    app.config = result.config;
    app.loadSeq++;
    app.voiceSeq++;
    app.installedSeq++;
    for (const v of Object.values(app.demoViews)) {
      v.items = null;
      v.selected = "";
      v.page = 0;
      v.query = "";
      v.filter = "all";
      v.stale = false;
    }
    app.voicesLoaded = false;
    app.installedLoaded = false;
    app.voicesRendered = false;
    app.installedRendered = false;
    fillSettings();
    el("saveHint").textContent = "✓ 设置已保存到本地";
    toast("设置已保存，下一次打开 EXE 会自动使用");
  } catch (e) {
    el("saveHint").textContent = "保存失败，请检查路径";
    toast("设置保存失败：" + e.message, true);
  } finally { btn.disabled = false; }
}
async function pickFolderFor(input) {
  input.disabled = true;
  try {
    toast("正在打开 Windows 文件夹选择器…");
    const result = await api("/api/pick-folder", "POST", { initial: input.value });
    if (result.path) {
      input.value = result.path;
      updateFolderButtons();
    }
  } catch (e) { toast("无法打开文件夹选择器：" + e.message + "。也可以直接粘贴路径。", true); }
  finally { input.disabled = false; }
}
function events() {
  document.addEventListener("click", event => {
    const protect = event.target.closest("button[data-rec-scope]");
    if (protect && !protect.disabled) changeRecProtection(protect);
    const inspect = event.target.closest("button[data-rec-inspect]");
    if (inspect && !inspect.disabled) inspectRecProtection(inspect);
  });
  document.addEventListener("click", event => {
    const button = event.target.closest("button[data-explorer-kind]");
    if (button && !button.disabled) revealInExplorer(button);
  });
  document.addEventListener("keydown", event => {
    if (event.key === "Escape" && !startup.dismissed) { dismissSplash(); return; }
    if ((event.key === "Enter" || event.key === " ") && event.target.matches("tr[data-index]")) {
      event.preventDefault();
      event.target.click();
    }
  });
  document.querySelectorAll("[data-view]").forEach(btn => btn.addEventListener("click", () => setView(btn.dataset.view)));
  el("topSettings").addEventListener("click", () => setView("settings"));
  el("quickSettingsBtn").addEventListener("click", () => { const from = app.view; setView("settings"); el(from === "game" ? "gameDir" : "libraryDir").focus(); });
  el("refreshBtn").addEventListener("click", () => loadDemos(true));
  el("refreshVoices").addEventListener("click", loadVoices);
  el("voiceManagerSettings").addEventListener("click", () => setView("settings"));
  el("pickVoiceDecoder").addEventListener("click", async () => {
    try { const chosen = await api("/api/pick-decoder", "POST", {}); if (chosen.path) el("voiceExtractor").value = chosen.path; }
    catch (e) { toast("选择解码器失败：" + e.message, true); }
  });
  el("voiceDemoSearch").addEventListener("input", renderVoiceDemoSelector);
  el("voiceDemoSelect").addEventListener("change", event => {
    if (event.target.value) chooseVoiceDemo(event.target.value);
  });
  el("voiceManagePlan").addEventListener("click", event => {
    const action = event.target.closest("button[data-voice-action]");
    if (action && !action.disabled) doAction(action.dataset.voiceAction, action.dataset.mode || "");
  });
  el("voiceList").addEventListener("click", event => {
    const button = event.target.closest("button[data-voice-export]");
    if (!button || !app.voiceLibraryItems.length) return;
    const source = app.voiceExports[Number(button.dataset.voiceExport)];
    const match = app.voiceLibraryItems.find(item =>
      (item.name || "").toLowerCase() === (source?.Demo || "").toLowerCase() + ".dem" &&
      (!item.scanned_map || item.scanned_map === source.Map));
    if (!match) { toast("没有找到同名素材库 Demo；可以用上方搜索框手动选择", true); return; }
    chooseVoiceDemo(match.path);
    el("voiceDemoSelect").scrollIntoView({ behavior: "smooth", block: "center" });
  });
  el("refreshInstalled").addEventListener("click", loadInstalled);
  el("installedList").addEventListener("click", uninstallManaged);
  el("unmanagedList").addEventListener("click", uninstallManaged);
  el("legacyInstalls").addEventListener("click", uninstallManaged);
  el("searchInput").addEventListener("input", () => { app.page = 0; renderDemos(); });
  el("voiceFilter").addEventListener("change", () => { app.page = 0; renderDemos(); });
  el("prevPage").addEventListener("click", () => { app.page--; renderDemos(); });
  el("nextPage").addEventListener("click", () => { app.page++; renderDemos(); });
  el("demoRows").addEventListener("click", event => {
    const row = event.target.closest("tr[data-index]");
    if (!row) return;
    const selected = app.items[Number(row.dataset.index)];
    if (selected) { app.selected = selected.path; renderDemos(); }
  });
  el("detailsPanel").addEventListener("click", event => {
    const action = event.target.closest("button[data-action]");
    if (action) doAction(action.dataset.action, action.dataset.mode || "");
  });
  el("batchScan").addEventListener("click", () => doAction("batch-scan"));
  el("dismissTask").addEventListener("click", () => { if (app.job?.state !== "running") { app.job = null; renderTask(); } });
  el("settingsForm").addEventListener("submit", saveSettings);
  for (const id of ["gameDir", "libraryDir", "outputDir"]) {
    el(id).addEventListener("input", updateFolderButtons);
  }
  document.querySelectorAll("[data-pick]").forEach(button => button.addEventListener("click", () => pickFolderFor(el(button.dataset.pick))));
}
async function init() {
  events();
  try {
    await loadState();
    el("splashStatus").textContent = "正在同步本地索引";
    setView("library");
    const j = await api("/api/job");
    if (j.job && j.job.state === "running") { app.job = j.job; renderTask(); startPolling(); }
  } catch (e) {
    toast("启动失败：" + e.message, true);
    setView("settings");
  } finally {
    showWorkspace();
  }
  setInterval(() => { api("/api/heartbeat", "POST").catch(() => {}); }, 15000);
}
init();
