(() => {
  const GAP = 12;
  const CAP = 18;
  const INNER = 6;
  const QUEUE = {
    unreviewed: {
      title: "总待看",
      intro: "库里还没归类的图。加入项目只记一条关系，不会复制文件，也不会把它从总待看拿走。",
    },
    archived: {
      title: "落选",
      intro: "还停在库里的落选。放进项目之前，它不属于任何一个项目。文件留在原处。",
    },
    rejected: {
      title: "废片",
      intro: "全局排除。所有项目都不再把它当候选。文件留在原处。可以导出清理脚本，程序不会执行删除。",
    },
  };
  const PROJECT_QUEUE = {
    pending: { title: "待看", intro: "这个项目里还没决定的图。入选和落选只对这个项目有效。" },
    selected: { title: "入选", intro: "这个项目选中的图。导出只复制还没导出过的入选，同名文件不会被覆盖。" },
    passed: { title: "落选", intro: "在这个项目里没选中。同一个图在别的项目里可以是入选。" },
  };
  const SESSION_GAP = 20 * 60 * 1000;
  const STAGE_COLORS = [
    { id: "#09090B", name: "纯黑" },
    { id: "#2E2E32", name: "中性灰" },
    { id: "#F4F4F5", name: "画廊白" },
  ];
  const PRESETS = [
    { id: "smms", name: "SM.MS", upload_url: "https://sm.ms/api/v2/upload", file_field: "smfile", url_path: "data.url", headers: [{ key: "Authorization", value: "" }], fields: [], note: "请求头 Authorization 填 SM.MS 的 API Token。" },
    { id: "imgbb", name: "ImgBB", upload_url: "https://api.imgbb.com/1/upload?key=你的KEY", file_field: "image", url_path: "data.url", headers: [], fields: [], note: "把 KEY 放进上传地址。" },
    { id: "lsky", name: "Lsky Pro", upload_url: "https://你的域名/api/v1/upload", file_field: "file", url_path: "data.links.url", headers: [{ key: "Authorization", value: "Bearer " }], fields: [], note: "Authorization 填 Bearer，空一格，再贴令牌。" },
    { id: "chevereto", name: "Chevereto", upload_url: "https://你的域名/api/1/upload", file_field: "source", url_path: "image.url", headers: [], fields: [{ key: "key", value: "" }], note: "附加字段 key 填 API 密钥。" },
  ];

  const state = {
    view: "",
    status: "unreviewed",
    summary: { counts: { unreviewed: 0, archived: 0, rejected: 0 }, shares: 0, sources: 0, scanning: false, index_gen: 0, missing: 0 },
    sources: [],
    items: [],
    total: 0,
    byId: new Map(),
    q: "",
    sourceId: 0,
    sort: "mtime_desc",
    selection: new Set(),
    anchor: null,
    selectMode: false,
    selVersion: 0,
    compare: [],
    cmpVersion: 0,
    compareOpen: false,
    lightbox: null,
    lbSeq: 0,
    loadSeq: 0,
    busy: false,
    seenGen: 0,
    winKey: "",
    winTick: false,
    ro: null,
    confirmFinish: null,
    browseOpen: false,
    helpOpen: false,
    settings: null,
    scope: "global",
    aspect: "",
    stageBg: localStorage.getItem("nextone-stage") || localStorage.getItem("gacha-stage") || "#09090B",
    undoStack: [],
    syncView: false,
    projects: [],
    activeProject: null,
    unassigned: [],
    browseTarget: "",
    dialogClose: null,
  };

  const main = document.getElementById("main");
  const $ = (id) => document.getElementById(id);

  function h(tag, attrs, ...kids) {
    const n = document.createElement(tag);
    for (const [k, v] of Object.entries(attrs || {})) {
      if (v == null || v === false) continue;
      if (k === "class") n.className = v;
      else if (k.startsWith("on") && typeof v === "function") n.addEventListener(k.slice(2).toLowerCase(), v);
      else if (k === "checked") n.checked = !!v;
      else if (k === "value") n.value = v;
      else n.setAttribute(k, v === true ? "" : String(v));
    }
    for (const c of kids.flat(Infinity)) {
      if (c == null || c === false) continue;
      n.append(c.nodeType ? c : document.createTextNode(String(c)));
    }
    return n;
  }

  async function api(path, opts) {
    const res = await fetch(path, {
      method: opts && opts.method ? opts.method : "GET",
      headers: {
        Accept: "application/json",
        ...(opts && opts.body ? { "Content-Type": "application/json" } : {}),
      },
      body: opts && opts.body,
    });
    const text = await res.text();
    let data = null;
    if (text) {
      try { data = JSON.parse(text); } catch { data = { error: text }; }
    }
    if (!res.ok) {
      const err = new Error((data && data.error) || ("请求失败 " + res.status));
      err.status = res.status;
      throw err;
    }
    return data;
  }

  function toast(message, opts) {
    opts = opts || {};
    const node = h("div", { class: "toast" }, h("span", {}, message));
    if (opts.id) {
      $("toast-" + opts.id)?.remove();
      node.id = "toast-" + opts.id;
    }
    const actions = opts.actions || (opts.action ? [{ label: opts.action, onAction: opts.onAction }] : []);
    for (const action of actions) {
      node.append(h("button", { type: "button", class: "btn brass", onclick: () => { node.remove(); action.onAction && action.onAction(); } }, action.label));
    }
    $("toastRoot").append(node);
    if (!opts.sticky) setTimeout(() => node.remove(), opts.ms || 3600);
  }
  function dismissToast(id) { $("toast-" + id)?.remove(); }

  function confirmModal({ title, body, ok, check, checkKey }) {
    return new Promise((resolve) => {
      let done = false;
      const finish = (v) => {
        if (done) return;
        done = true;
        state.confirmFinish = null;
        scrim.remove();
        resolve(v);
      };
      state.confirmFinish = () => finish(false);
      const box = h("input", { type: "checkbox" });
      const scrim = h("div", { class: "scrim", role: "dialog", "aria-modal": "true" },
        h("div", { class: "dialog" },
          h("h2", {}, title),
          h("p", {}, body),
          check ? h("label", { class: "checkline" }, box, check) : null,
          h("div", { class: "actions" },
            h("button", { type: "button", class: "btn ghost", onclick: () => finish(false) }, "取消"),
            h("button", { type: "button", class: "btn primary", onclick: () => {
              if (check && box.checked && checkKey) sessionStorage.setItem(checkKey, "1");
              finish(true);
            } }, ok || "确定"),
          ),
        ),
      );
      $("modalRoot").append(scrim);
      scrim.querySelector(".btn.primary").focus();
    });
  }

  async function copyText(text) {
    try {
      await navigator.clipboard.writeText(text);
      return;
    } catch { /* fallback */ }
    const ta = h("textarea", { value: text });
    ta.style.position = "fixed";
    ta.style.left = "-999px";
    document.body.append(ta);
    ta.select();
    const ok = document.execCommand("copy");
    ta.remove();
    if (!ok) throw new Error("复制失败");
  }

  function formatBytes(n) {
    if (!n) return "0 B";
    const u = ["B", "KB", "MB", "GB"];
    let i = 0;
    let x = n;
    while (x >= 1024 && i < u.length - 1) { x /= 1024; i++; }
    const num = i === 0 ? String(x) : (x >= 10 ? x.toFixed(0) : x.toFixed(1));
    return num + " " + u[i];
  }
  function formatTime(ms) {
    if (!ms) return "";
    const d = new Date(ms);
    const p = (n) => String(n).padStart(2, "0");
    return d.getFullYear() + "-" + p(d.getMonth() + 1) + "-" + p(d.getDate()) + " " + p(d.getHours()) + ":" + p(d.getMinutes());
  }
  function appendPath(parent, p) {
    const parts = String(p || "").split(/([/\\])/);
    for (const part of parts) {
      parent.append(part);
      if (part === "/" || part === "\\") parent.append(document.createElement("wbr"));
    }
  }
  function shortPath(p) {
    const parts = String(p || "").split(/[/\\]/).filter(Boolean);
    if (parts.length <= 2) return p;
    return "…/" + parts.slice(-2).join("/");
  }
  function stripQuotes(p) {
    p = (p || "").trim();
    if (p.length >= 2 && ((p[0] === '"' && p.endsWith('"')) || (p[0] === "'" && p.endsWith("'")))) p = p.slice(1, -1).trim();
    return p;
  }
  function mediaRev(im) { return im && im.rev ? im.rev : (im && im.mtime) || 0; }
  function thumbURL(im) { return "/api/thumb/" + im.id + "?v=" + encodeURIComponent(mediaRev(im)); }
  function rawURL(im) { return "/api/raw/" + im.id + "?v=" + encodeURIComponent(mediaRev(im)); }
  function isTyping(el) {
    if (!el) return false;
    const t = el.tagName;
    return t === "INPUT" || t === "TEXTAREA" || t === "SELECT" || el.isContentEditable;
  }
  function viewStatus(im) {
    if (!im) return state.status;
    if (state.scope === "project") return im.member_status || state.status;
    return im.status || state.status;
  }
  function primaryAction(status) {
    if (status === "pending") return { status: "selected", label: "入选" };
    if (status === "selected") return { status: "passed", label: "落选" };
    if (status === "passed") return { status: "selected", label: "入选" };
    if (status === "rejected") return { status: "unreviewed", label: "回到总待看" };
    if (status === "archived") return { status: "unreviewed", label: "回到总待看" };
    return { status: "archived", label: "落选" };
  }
  function secondaryAction(status) {
    if (status === "pending" || status === "selected" || status === "passed") {
      if (status === "pending") return { status: "passed", label: "落选" };
      return { status: "pending", label: "回到待看" };
    }
    if (status === "rejected") return { status: "archived", label: "标为落选" };
    return { status: "rejected", label: "标为废片" };
  }
  function scopeProjectID() {
    return state.scope === "project" ? projectID() : 0;
  }

  function renderNav() {
    const c = state.summary.counts || {};
    const link = (hash, label, n) => {
      const bits = [h("span", {}, label)];
      if (n != null) bits.push(h("span", { class: "count" }, String(n)));
      return h("a", { href: hash, class: location.hash === hash ? "active" : "" }, bits);
    };
    $("nav").replaceChildren(...[
      h("div", { class: "nav-label" }, "总库"),
      link("#/review/unreviewed", "总待看", c.unreviewed || 0),
      link("#/review/archived", "落选", c.archived || 0),
      link("#/review/rejected", "废片", c.rejected || 0),
      projectID() ? h("div", { class: "nav-label" }, "当前项目") : null,
      projectID() ? link("#/project/pending", "待看", (state.summary.project_counts && state.summary.project_counts.pending) || 0) : null,
      projectID() ? link("#/project/selected", "入选", (state.summary.project_counts && state.summary.project_counts.selected) || 0) : null,
      projectID() ? link("#/project/passed", "落选", (state.summary.project_counts && state.summary.project_counts.passed) || 0) : null,
      h("div", { class: "nav-label" }, "链接"),
      link("#/shares", "已分享链接", state.summary.shares || 0),
      h("div", { class: "nav-label" }, "库"),
      link("#/settings", "来源与设置", state.activeProject && state.summary.sources > 0 ? state.summary.sources : null),
    ].filter(Boolean));
  }

  function renderScanState() {
    const el = $("scanState");
    if (!el) return;
    if (state.summary.scanning) el.textContent = state.summary.scan_seen ? "扫描中 · " + state.summary.scan_seen : "扫描中";
    else if (state.summary.scan_error) el.textContent = state.summary.scan_error;
    else el.textContent = "";
  }

  function projectID() {
    return state.activeProject && state.activeProject.id ? state.activeProject.id : 0;
  }

  function renderProjectButton() {
    const el = $("projectName");
    if (!el) return;
    const p = state.activeProject;
    el.textContent = p ? p.name : "未选择";
    const btn = $("projectBtn");
    if (btn) btn.title = p ? (p.dir || "") : "新建或添加项目";
  }

  function applySummary(s) {
    const prevID = projectID();
    const prevScan = state.summary.scanning;
    const genChanged = s.index_gen !== state.seenGen;
    state.summary = s;
    state.activeProject = s.active_project || null;
    const nextID = projectID();
    renderProjectButton();
    renderNav();
    renderScanState();
    if (prevID !== nextID && state.view === "review") {
      state.seenGen = s.index_gen;
      state.selection.clear();
      closeLightbox();
      enterReview(state.status);
      return;
    }
    if (state.view === "settings" && prevScan && !s.scanning) refreshSourceList();
    if (!genChanged || state.view !== "review") return;
    if (state.items.length === 0 && !state.lightbox && state.selection.size === 0) {
      state.seenGen = s.index_gen;
      reloadImages();
    } else showBanner();
  }

  async function refreshSummary() {
    try {
      const [s, projects] = await Promise.all([api("/api/summary"), api("/api/projects")]);
      state.projects = projects || [];
      applySummary(s);
    } catch { /* ignore */ }
  }

  async function refreshSources() {
    const id = projectID();
    if (!id) {
      state.sources = [];
      return;
    }
    try { state.sources = await api("/api/sources?project_id=" + id); } catch { /* ignore */ }
  }

  function showBanner() {
    const el = $("banner");
    if (!el) return;
    el.hidden = false;
    el.replaceChildren(
      h("span", {}, "索引有更新"),
      h("button", { type: "button", class: "btn", onclick: async () => {
        state.seenGen = state.summary.index_gen;
        el.hidden = true;
        await reloadImages();
      } }, "刷新"),
    );
  }

  function disconnectRO() {
    if (state.ro) { state.ro.disconnect(); state.ro = null; }
  }

  function onRoute() {
    const hash = location.hash || "#/review/unreviewed";
    closeLightbox();
    closeCompare();
    if (hash.startsWith("#/project/")) {
      const status = hash.slice("#/project/".length);
      if (!PROJECT_QUEUE[status]) { location.hash = "#/project/pending"; return; }
      if (!projectID()) { location.hash = "#/review/unreviewed"; return; }
      document.title = PROJECT_QUEUE[status].title + " · 下一张";
      state.scope = "project";
      enterReview(status);
      return;
    }
    if (hash.startsWith("#/review/")) {
      const status = hash.slice("#/review/".length);
      if (!QUEUE[status]) { location.hash = "#/review/unreviewed"; return; }
      document.title = QUEUE[status].title + " · 下一张";
      state.scope = "global";
      enterReview(status);
      return;
    }
    if (hash === "#/shares") { document.title = "已分享链接 · 下一张"; enterShares(); return; }
    if (hash === "#/settings") { document.title = "来源与设置 · 下一张"; enterSettings(); return; }
    location.hash = "#/review/unreviewed";
  }

  function queueMeta() {
    return state.scope === "project" ? PROJECT_QUEUE[state.status] : QUEUE[state.status];
  }

  function enterReview(status) {
    state.view = "review";
    state.status = status;
    state.selection.clear();
    state.anchor = null;
    state.selVersion++;
    renderNav();
    if (!projectID()) {
      main.replaceChildren(h("div", { class: "review" }, projectGate()));
      return;
    }
    renderReviewShell();
    reloadImages();
  }

  let searchTimer = 0;
  function renderReviewShell() {
    const meta = queueMeta();
    const srcOpts = [h("option", { value: "" }, "全部来源")].concat(state.sources.map((s) => h("option", { value: String(s.id) }, shortPath(s.path))));
    main.replaceChildren(h("div", { class: "review" },
      h("div", { class: "toolbar" },
        h("div", {},
          h("div", { class: "title-row" }, h("h1", {}, meta.title), h("span", { class: "count", id: "queueCount" }, "…")),
          h("p", { class: "intro" }, meta.intro),
          state.activeProject ? h("p", { class: "dest" }, "导出目录 ", h("span", { class: "path" }, state.activeProject.dir)) : null,
        ),
        h("div", { class: "tools" },
          h("input", { id: "q", type: "search", placeholder: "文件名或提示词", value: state.q, spellcheck: "false", oninput: (e) => {
            state.q = e.target.value;
            clearTimeout(searchTimer);
            searchTimer = setTimeout(() => reloadImages(), 220);
          } }),
          h("select", { id: "sourceFilter", onchange: (e) => { state.sourceId = Number(e.target.value) || 0; reloadImages(); } }, srcOpts),
          h("select", { id: "sort", onchange: (e) => { state.sort = e.target.value; reloadImages(); } },
            h("option", { value: "mtime_desc" }, "最新修改"),
            h("option", { value: "mtime_asc" }, "最早修改"),
            h("option", { value: "added_desc" }, "最近加入"),
            h("option", { value: "name_asc" }, "文件名"),
          ),
          h("button", { type: "button", class: "btn" + (state.selectMode ? " on" : ""), id: "selectModeBtn", onclick: toggleSelectMode }, state.selectMode ? "完成选择" : "选择"),
          h("select", { id: "aspect", onchange: (e) => { state.aspect = e.target.value; reloadImages(); } },
            h("option", { value: "" }, "全"),
            h("option", { value: "landscape" }, "横"),
            h("option", { value: "portrait" }, "竖"),
            h("option", { value: "square" }, "方"),
          ),
          state.scope === "project" ? h("button", { type: "button", class: "btn primary", onclick: () => exportCurrent() }, "导出新入选") : null,
          state.scope === "global" && state.status === "rejected" ? h("button", { type: "button", class: "btn", onclick: downloadCleanup }, "导出清理脚本") : null,
          h("button", { type: "button", class: "btn", onclick: () => addBatchToProject(state.selection.size ? [...state.selection] : state.items.map((im) => im.id)) }, "加入项目"),
        ),
      ),
      h("div", { id: "banner", class: "banner", hidden: true }),
      h("div", { id: "gridHost", class: "grid-host" }, h("div", { class: "empty" }, "正在读取索引…")),
    ));
    const src = $("sourceFilter");
    if (src) src.value = state.sourceId ? String(state.sourceId) : "";
    const sort = $("sort");
    if (sort) sort.value = state.sort;
    const aspect = $("aspect");
    if (aspect) aspect.value = state.aspect || "";
  }

  function toggleSelectMode() {
    state.selectMode = !state.selectMode;
    const btn = $("selectModeBtn");
    if (btn) {
      btn.textContent = state.selectMode ? "完成选择" : "选择";
      btn.classList.toggle("on", state.selectMode);
    }
    $("gridScroll")?.classList.toggle("selecting", state.selectMode);
    renderWindow(true);
  }

  async function reloadImages() {
    const seq = ++state.loadSeq;
    return fetchImagePage(seq, true);
  }

  async function fetchImagePage(seq, reset) {
    const params = new URLSearchParams({ sort: state.sort, limit: "400", q: state.q || "" });
    if (state.scope === "project" && projectID()) {
      params.set("project_id", String(projectID()));
      params.set("member_status", state.status);
    } else {
      params.set("status", state.status);
    }
    if (state.aspect) params.set("aspect", state.aspect);
    if (state.sourceId) params.set("source_id", String(state.sourceId));
    params.set("offset", reset ? "0" : String(state.items.length));
    try {
      const data = await api("/api/images?" + params.toString());
      if (seq !== state.loadSeq) return;
      const batch = data.items || [];
      if (reset) state.items = [];
      const seen = new Set(state.items.map((im) => im.id));
      for (const im of batch) {
        state.byId.set(im.id, Object.assign({}, state.byId.get(im.id), im));
        if (!seen.has(im.id)) state.items.push(im);
      }
      state.total = data.total;
      paintGrid();
    } catch (e) {
      if (seq !== state.loadSeq) return;
      if (!reset && state.items.length) {
        toast(e.message);
        return;
      }
      const host = $("gridHost");
      if (host) host.replaceChildren(emptyBlock("没有读出来", e.message, h("button", { type: "button", class: "btn", onclick: () => reloadImages() }, "重试")));
    }
  }

  function emptyBlock(title, body, action) {
    return h("div", { class: "empty" }, h("h2", {}, title), h("p", { class: "intro" }, body), action || null);
  }

  function projectGate() {
    return h("div", { class: "gate" },
      h("div", { class: "kicker" }, "项目"),
      h("h2", {}, "先分开项目，再回看"),
      h("p", { class: "intro" }, "每个项目有自己的待看、落选和废片。新建时指定一个目录，或添加一个已经存在的文件夹。浏览和分类只记路径。只有在这里导出时，才会把图复制进项目目录。"),
      h("div", { class: "actions" },
        h("button", { type: "button", class: "btn primary", onclick: openCreateProject }, "新建项目"),
        h("button", { type: "button", class: "btn", onclick: openAddProject }, "添加项目"),
      ),
    );
  }

  function reviewEmpty() {
    if (!projectID()) return projectGate();
    if (state.status === "unreviewed" && state.sources.length === 0 && !state.q) {
      return emptyBlock("这个项目还没有来源", "把生成图所在的文件夹加进来。只记下路径，原图留在原地。", h("a", { class: "btn primary", href: "#/settings" }, "添加来源"));
    }
    if (state.q || state.sourceId) {
      return emptyBlock("没有符合的图片", "换个词，或清掉筛选。", h("button", { type: "button", class: "btn", onclick: () => {
        state.q = "";
        state.sourceId = 0;
        const q = $("q"); if (q) q.value = "";
        const s = $("sourceFilter"); if (s) s.value = "";
        reloadImages();
      } }, "清除筛选"));
    }
    const copy = {
      unreviewed: ["总待看是空的", "新扫到的图会出现在这里。"],
      archived: ["还没有库里的落选", "在总待看里标成落选，它会到这里。放进项目之前，它不属于任何一个项目。"],
      rejected: ["还没有废片", "标成废片后，所有项目都不再把它当候选。"],
      pending: ["这个项目的待看是空的", "在总待看里把一批图加入这个项目，它们会出现在这里。"],
      selected: ["还没有入选", "在这个项目的待看里点「入选」。"],
      passed: ["还没有这个项目的落选", "在这个项目里标成落选，它会到这里。别的项目不受影响。"],
    };
    const pair = copy[state.status] || ["这里是空的", ""];
    return emptyBlock(pair[0], pair[1]);
  }

  function paintGrid() {
    const host = $("gridHost");
    if (!host) return;
    const count = $("queueCount");
    if (count) count.textContent = String(state.total);
    if (!state.items.length) {
      disconnectRO();
      host.replaceChildren(reviewEmpty());
      return;
    }
    let scroll = $("gridScroll");
    if (!scroll) {
      host.replaceChildren(h("div", { class: "grid-scroll" + (state.selectMode ? " selecting" : ""), id: "gridScroll" },
        h("div", { class: "grid-spacer", id: "gridSpacer" }, h("div", { class: "grid-window", id: "gridWindow" }))));
      scroll = $("gridScroll");
      scroll.addEventListener("scroll", () => {
        if (state.winTick) return;
        state.winTick = true;
        requestAnimationFrame(() => { state.winTick = false; renderWindow(false); });
      }, { passive: true });
      disconnectRO();
      state.ro = new ResizeObserver(() => renderWindow(true));
      state.ro.observe(scroll);
    }
    renderWindow(true);
    renderLoadMore();
  }

  function renderLoadMore() {
    const host = $("gridHost");
    if (!host) return;
    const more = state.total > state.items.length;
    let bar = $("loadMore");
    if (!more) {
      bar?.remove();
      return;
    }
    if (!bar) {
      bar = h("div", { id: "loadMore", class: "load-more" });
      host.append(bar);
    }
    const seq = state.loadSeq;
    bar.replaceChildren(
      h("span", { class: "muted" }, "已显示 " + state.items.length + " / " + state.total),
      h("button", { type: "button", class: "btn", onclick: () => fetchImagePage(seq, false) }, "继续加载"),
    );
  }

  function splitSessions(items) {
    if (state.sort !== "mtime_desc" && state.sort !== "mtime_asc") return [{ title: "", items }];
    const groups = [];
    for (const im of items) {
      const last = groups[groups.length - 1];
      const prev = last && last.items[last.items.length - 1];
      if (!last || Math.abs((im.mtime || 0) - (prev.mtime || 0)) > SESSION_GAP) groups.push({ t: im.mtime, items: [im] });
      else last.items.push(im);
    }
    return groups.map((g) => ({ title: "批次 " + formatTime(g.t) + " · " + g.items.length + " 张", items: g.items }));
  }

  function layoutBlocks(width) {
    const min = width < 560 ? 132 : 176;
    const cols = Math.max(1, Math.floor((width + GAP) / (min + GAP)));
    const cell = Math.floor((width - GAP * (cols - 1)) / cols);
    const stride = cell + INNER + CAP + GAP;
    const blocks = [];
    let y = 0;
    for (const s of splitSessions(state.items)) {
      if (s.title) {
        blocks.push({ type: "head", title: s.title, ids: s.items.map((im) => im.id), y, h: 40 });
        y += 40;
      }
      for (let i = 0; i < s.items.length; i += cols) {
        blocks.push({ type: "row", items: s.items.slice(i, i + cols), y, h: stride });
        y += stride;
      }
    }
    return { blocks, height: y, cols, cell };
  }

  function renderWindow(force) {
    const scroll = $("gridScroll");
    const spacer = $("gridSpacer");
    const win = $("gridWindow");
    if (!scroll || !spacer || !win) return;
    const width = scroll.clientWidth;
    if (width < 40) return;
    const lay = layoutBlocks(width);
    spacer.style.height = lay.height + "px";
    const viewH = scroll.clientHeight || 600;
    const top = Math.max(0, scroll.scrollTop - 80);
    const bottom = scroll.scrollTop + viewH + 160;
    const visible = lay.blocks.filter((b) => b.y + b.h >= top && b.y <= bottom);
    const key = [top, bottom, lay.cols, lay.cell, visible.length, state.selVersion, state.cmpVersion, state.selectMode, state.sort].join(":");
    if (!force && key === state.winKey) return;
    state.winKey = key;
    const origin = visible.length ? visible[0].y : 0;
    win.style.transform = "translateY(" + origin + "px)";
    win.style.display = "block";
    const frag = document.createDocumentFragment();
    for (const b of visible) {
      if (b.type === "head") {
        frag.append(h("div", { class: "session", style: "height:" + (b.h - 8) + "px" },
          h("span", {}, b.title),
          h("button", { type: "button", class: "btn ghost", onclick: () => addBatchToProject(b.ids) }, "整批加入项目"),
        ));
      } else {
        const row = h("div", { class: "grid-row", style: "display:grid;gap:" + GAP + "px;grid-template-columns:repeat(" + lay.cols + "," + lay.cell + "px);height:" + (b.h - GAP) + "px;margin-bottom:" + GAP + "px" });
        for (const im of b.items) row.append(cellEl(im, lay.cell));
        frag.append(row);
      }
    }
    win.replaceChildren(frag);
  }

  function cellEl(im, size) {
    const on = state.selection.has(im.id);
    const cmp = state.compare.includes(im.id);
    const thumb = h("div", { class: "thumb" + (im.missing ? " missing" : ""), style: "height:" + size + "px" },
      h("img", { src: thumbURL(im), alt: im.filename, decoding: "async" }),
      h("button", {
        type: "button", class: "check", "aria-label": "选择 " + im.filename, "aria-pressed": on ? "true" : "false",
        onclick: (e) => { e.stopPropagation(); toggleSelect(im.id, e.shiftKey); },
      }, on ? "✓" : ""),
    );
    if (im.missing) thumb.append(h("span", { class: "flag" }, "失联"));
    if (im.extra_copies) thumb.append(h("span", { class: "flag copies" }, "+" + im.extra_copies));
    const cell = h("div", {
      class: "cell" + (on ? " on" : "") + (cmp ? " in-compare" : ""),
      tabindex: "0", role: "button", "aria-label": im.filename,
    }, thumb, h("div", { class: "cap", title: im.filename }, im.filename));
    const activate = (e) => {
      if (e.target.closest && e.target.closest(".check")) return;
      if (state.selectMode || e.metaKey || e.ctrlKey || e.shiftKey) { toggleSelect(im.id, e.shiftKey); return; }
      openLightbox(im.id);
    };
    cell.addEventListener("click", activate);
    cell.addEventListener("keydown", (e) => {
      if (e.key === "Enter" || e.key === " ") { e.preventDefault(); activate(e); }
    });
    return cell;
  }

  function toggleSelect(id, range) {
    if (range && state.anchor != null) {
      const a = state.items.findIndex((i) => i.id === state.anchor);
      const b = state.items.findIndex((i) => i.id === id);
      if (a >= 0 && b >= 0) {
        const lo = Math.min(a, b);
        const hi = Math.max(a, b);
        for (let i = lo; i <= hi; i++) state.selection.add(state.items[i].id);
        state.anchor = id;
        state.selVersion++;
        renderWindow(false);
        renderDock();
        return;
      }
    }
    if (state.selection.has(id)) state.selection.delete(id);
    else state.selection.add(id);
    state.anchor = id;
    state.selVersion++;
    renderWindow(false);
    renderDock();
  }

  function clearSelection() {
    state.selection.clear();
    state.anchor = null;
    state.selVersion++;
    renderWindow(false);
    renderDock();
  }

  function renderDock() {
    const dock = $("dock");
    const bits = [];
    if (state.selection.size) {
      const p = primaryAction(state.status);
      const s = secondaryAction(state.status);
      bits.push(h("div", { class: "bar" },
        h("span", {}, "已选 " + state.selection.size + " 张"),
        h("button", { type: "button", class: "btn", onclick: () => applyStatus([...state.selection], p.status) }, p.label),
        h("button", { type: "button", class: "btn", onclick: () => applyStatus([...state.selection], s.status) }, s.label),
        h("button", { type: "button", class: "btn", onclick: addSelectionToCompare }, "对比"),
        h("button", { type: "button", class: "btn primary", onclick: () => exportCurrent([...state.selection]) }, "导出"),
        h("button", { type: "button", class: "btn ghost", onclick: clearSelection }, "取消选择"),
      ));
    }
    if (state.compare.length) {
      const thumbs = state.compare.map((id) => {
        const im = state.byId.get(id);
        return h("button", { type: "button", class: "tray-thumb", title: im ? im.filename : "", onclick: () => toggleCompare(id) },
          im ? h("img", { src: thumbURL(im), alt: "" }) : "");
      });
      bits.push(h("div", { class: "bar" },
        h("span", {}, "对比 " + state.compare.length + "/4"),
        ...thumbs,
        h("button", { type: "button", class: "btn brass", onclick: openCompare }, "并排查看"),
        h("button", { type: "button", class: "btn ghost", onclick: clearCompare }, "清空"),
      ));
    }
    dock.replaceChildren(...bits);
    requestAnimationFrame(() => {
      document.documentElement.style.setProperty("--dock-space", dock.offsetHeight ? (dock.offsetHeight + 16) + "px" : "0px");
    });
  }

  function toggleCompare(id) {
    const i = state.compare.indexOf(id);
    if (i >= 0) state.compare.splice(i, 1);
    else if (state.compare.length >= 4) { toast("最多并排 4 张"); return; }
    else state.compare.push(id);
    state.cmpVersion++;
    renderDock();
    renderWindow(false);
    if (state.compareOpen) {
      if (state.compare.length >= 2) renderCompare();
      else closeCompare();
    }
  }
  function clearCompare() {
    state.compare = [];
    state.cmpVersion++;
    renderDock();
    renderWindow(true);
    if (state.compareOpen) closeCompare();
  }
  function addSelectionToCompare() {
    let clipped = false;
    for (const id of state.selection) {
      if (state.compare.includes(id)) continue;
      if (state.compare.length >= 4) { clipped = true; break; }
      state.compare.push(id);
    }
    if (clipped) toast("最多并排 4 张，多出来的没有加入");
    state.cmpVersion++;
    renderDock();
    renderWindow(true);
    if (state.compare.length >= 2) openCompare();
    else toast("请至少选 2 张再对比");
  }
  function openCompare() {
    if (state.compare.length < 2) { toast("请至少选 2 张再对比"); return; }
    closeLightbox();
    state.compareOpen = true;
    renderCompare();
  }
  function closeCompare() {
    state.compareOpen = false;
    $("compareView")?.remove();
  }
  function renderCompare() {
    const panes = state.compare.map((id) => {
      const im = state.byId.get(id) || { id, filename: "图片", status: "unreviewed", mtime: 0 };
      const p = primaryAction(viewStatus(im));
      const s = secondaryAction(viewStatus(im));
      const view = h("div", { class: "pane-img" + (state.syncView ? " actual" : ""), onclick: () => { if (!state.syncView) view.classList.toggle("actual"); } },
        im.missing ? h("div", { class: "empty" }, "失联") : h("img", { src: rawURL(im), alt: im.filename }));
      if (state.syncView) {
        view.addEventListener("scroll", () => {
          if (state.syncing) return;
          state.syncing = true;
          document.querySelectorAll("#compareView .pane-img").forEach((el) => {
            if (el !== view) { el.scrollLeft = view.scrollLeft; el.scrollTop = view.scrollTop; }
          });
          state.syncing = false;
        });
      }
      return h("section", { class: "pane" },
        view,
        h("div", { class: "pane-foot" },
          h("div", { class: "name", title: im.filename }, im.filename + (im.width ? " · " + im.width + "×" + im.height : "")),
          h("div", { class: "actions" },
            h("button", { type: "button", class: "btn", onclick: () => applyStatus([im.id], p.status) }, p.label),
            h("button", { type: "button", class: "btn", onclick: () => applyStatus([im.id], s.status) }, s.label),
            h("button", { type: "button", class: "btn", onclick: () => kickFromCompare(im.id) }, "淘汰"),
            h("button", { type: "button", class: "btn brass", onclick: () => shareImage(im.id) }, "分享并复制"),
            h("button", { type: "button", class: "btn ghost", onclick: () => toggleCompare(im.id) }, "移出"),
          ),
        ),
      );
    });
    const root = h("div", { class: "compare", id: "compareView", style: "--stage:" + state.stageBg },
      h("header", {},
        h("strong", {}, "并排对比"),
        h("button", { type: "button", class: "btn" + (state.syncView ? " on" : ""), onclick: () => { state.syncView = !state.syncView; renderCompare(); } }, state.syncView ? "已锁定 1:1" : "锁定 1:1"),
        h("button", { type: "button", class: "btn", onclick: closeCompare }, "关闭"),
      ),
      h("div", { class: "panes", style: "grid-template-columns:repeat(" + panes.length + ", minmax(0,1fr))" }, panes),
    );
    $("compareView")?.remove();
    $("modalRoot").append(root);
  }

  function closeLightbox() {
    state.lightbox = null;
    state.lbSeq++;
    $("lightbox")?.remove();
  }

  async function openLightbox(id) {
    const seq = ++state.lbSeq;
    state.lightbox = id;
    const idx = state.items.findIndex((i) => i.id === id);
    const known = state.byId.get(id) || { id, filename: "图片", status: state.status, mtime: 0 };
    renderLightbox(known, idx);
    try {
      const im = await api("/api/images/" + id);
      if (seq !== state.lbSeq || state.lightbox !== id) return;
      const merged = Object.assign({}, state.byId.get(id), im);
      state.byId.set(id, merged);
      renderLightbox(merged, state.items.findIndex((i) => i.id === id));
    } catch (e) {
      if (seq !== state.lbSeq) return;
      const box = $("lbMeta");
      if (box) box.append(h("p", {}, e.message));
    }
  }

  function renderLightbox(im, idx) {
    const p = primaryAction(viewStatus(im));
    const s = secondaryAction(viewStatus(im));
    const inQueue = idx >= 0;
    const stage = h("div", { class: "stage", id: "lbStage", onclick: (e) => { if (e.target.tagName === "IMG") e.currentTarget.classList.toggle("actual"); } },
      im.missing
        ? h("div", { class: "empty" }, h("h2", {}, "原文件不在"), h("p", { class: "intro" }, "索引还在，文件已经不在这个路径上。"))
        : h("img", { src: rawURL(im), alt: im.filename }),
    );
    if (inQueue) {
      stage.append(
        h("button", { type: "button", class: "nav-arrow prev", disabled: idx <= 0, onclick: (e) => { e.stopPropagation(); stepLightbox(-1); } }, "‹"),
        h("button", { type: "button", class: "nav-arrow next", disabled: idx >= state.items.length - 1, onclick: (e) => { e.stopPropagation(); stepLightbox(1); } }, "›"),
      );
    }
    const meta = h("div", { class: "meta", id: "lbMeta" },
      h("div", { class: "k" }, "尺寸"), h("div", {}, im.width && im.height ? im.width + " × " + im.height : "读取中"),
      h("div", { class: "k" }, "大小"), h("div", {}, formatBytes(im.size || 0)),
      h("div", { class: "k" }, "修改"), h("div", {}, formatTime(im.mtime)),
    );
    if (im.path) {
      const pathEl = h("div", { class: "path" });
      appendPath(pathEl, im.path);
      meta.append(
        h("div", { class: "k" }, "路径"),
        h("div", {}, pathEl, h("button", { type: "button", class: "btn ghost", onclick: () => copyText(im.path).then(() => toast("已复制路径")).catch((e) => toast(e.message)) }, "复制路径")),
      );
    }
    if (im.source_path) meta.append(h("div", { class: "k" }, "来源"), h("div", { class: "path" }, im.source_path));
    const side = [
      h("div", { class: "actions" }, h("button", { type: "button", class: "btn ghost", onclick: closeLightbox }, "关闭")),
      h("h2", {}, im.filename || "图片"),
      im.missing ? h("p", { class: "intro" }, "原文件不在该路径。分类记录还留着。") : null,
      meta,
      im.prompt ? h("div", { class: "prompt" }, h("div", { class: "k" }, "文件里的提示词"), h("pre", {}, im.prompt)) : null,
      h("div", { class: "actions" },
        h("button", { type: "button", class: "btn", onclick: () => applyStatus([im.id], p.status, { advance: inQueue }) }, p.label),
        h("button", { type: "button", class: "btn", onclick: () => applyStatus([im.id], s.status, { advance: inQueue }) }, s.label),
        h("button", { type: "button", class: "btn brass", onclick: () => shareImage(im.id) }, "分享并复制"),
        h("button", { type: "button", class: "btn", onclick: () => copyPixels(im) }, "复制图像"),
        h("button", { type: "button", class: "btn", onclick: () => revealImage(im.id) }, "在文件夹中定位"),
        h("button", { type: "button", class: "btn ghost", onclick: () => toggleCompare(im.id) }, state.compare.includes(im.id) ? "移出对比" : "加入对比"),
      ),
      noteBlock(im),
      h("div", { class: "swatches" }, STAGE_COLORS.map((c) => h("button", {
        type: "button", class: "swatch" + (state.stageBg === c.id ? " on" : ""), title: c.name, style: "background:" + c.id,
        onclick: () => setStage(c.id),
      }))),
      h("div", { class: "keys" },
        h("span", {}, "A " + p.label),
        h("span", {}, "X " + s.label),
        h("span", {}, "S 分享"),
        h("span", {}, "C 对比"),
        h("span", {}, "1 实际像素"),
        h("span", {}, "Esc 关闭"),
      ),
    ];
    const root = h("div", { class: "lb", id: "lightbox", tabindex: "-1", style: "--stage:" + state.stageBg }, stage, h("aside", { class: "side" }, side));
    $("lightbox")?.remove();
    $("modalRoot").append(root);
  }

  function stepLightbox(delta) {
    const idx = state.items.findIndex((i) => i.id === state.lightbox);
    const next = idx + delta;
    if (idx < 0 || next < 0 || next >= state.items.length) return;
    openLightbox(state.items[next].id);
  }

  async function applyStatus(ids, status, opt) {
    opt = opt || {};
    ids = [...new Set(ids)];
    if (!ids.length || state.busy) return;
    if (status === "rejected" && sessionStorage.getItem("nextone-skip-reject") !== "1" && sessionStorage.getItem("gacha-skip-reject") !== "1") {
      const ok = await confirmModal({
        title: ids.length > 1 ? "把 " + ids.length + " 张标为废片" : "标为废片",
        body: "废片只是分类。图片留在原来的位置。",
        ok: "标为废片",
        check: "这次打开期间不再询问",
        checkKey: "nextone-skip-reject",
      });
      if (!ok) return;
    }
    const project = scopeProjectID();
    const prev = ids.map((id) => {
      const im = state.byId.get(id);
      const st = im ? viewStatus(im) : "";
      return { id, status: st, project_id: project };
    }).filter((x) => x.status && x.status !== status);
    let nextId = null;
    if (opt.advance && state.lightbox) {
      const idx = state.items.findIndex((i) => i.id === state.lightbox);
      const nxt = state.items[idx + 1] || state.items[idx - 1];
      nextId = nxt && nxt.id !== state.lightbox ? nxt.id : null;
    }
    state.busy = true;
    let done = [];
    try {
      done = await postStatus(ids, status, project);
      const idset = new Set(done);
      for (const id of done) {
        const im = state.byId.get(id);
        if (im) {
          if (project) im.member_status = status;
          else im.status = status;
        }
        state.selection.delete(id);
      }
      state.selVersion++;
      if (state.view === "review") {
        const before = state.items.length;
        state.items = state.items.filter((im) => !idset.has(im.id));
        state.total = Math.max(0, state.total - (before - state.items.length));
        paintGrid();
      }
      renderDock();
      const labels = { archived: "已标为落选", rejected: "已标为废片", unreviewed: "已回到总待看", selected: "已入选", passed: "已标为落选", pending: "已回到待看" };
      const label = labels[status] || "已更新";
      const donePrev = prev.filter((p) => idset.has(p.id));
      if (!opt.quiet) pushUndo({ prev: donePrev });
      if (!opt.quiet) toast(done.length === ids.length ? label : label + " " + done.length + " 张", donePrev.length ? { action: "撤销", onAction: () => undoLast() } : null);
      if (opt.advance) {
        if (nextId) openLightbox(nextId);
        else closeLightbox();
      } else if (state.lightbox && idset.has(state.lightbox)) {
        const im = state.byId.get(state.lightbox);
        if (im) renderLightbox(im, state.items.findIndex((i) => i.id === im.id));
      }
      if (state.compareOpen) renderCompare();
      refreshSummary();
    } catch (e) {
      const okIDs = e.done || done;
      const rest = e.rest || ids.filter((id) => !okIDs.includes(id));
      if (okIDs.length) {
        const idset = new Set(okIDs);
        for (const id of okIDs) {
          const im = state.byId.get(id);
          if (im) {
            if (project) im.member_status = status;
            else im.status = status;
          }
          state.selection.delete(id);
        }
        state.selVersion++;
        if (state.view === "review") {
          const before = state.items.length;
          state.items = state.items.filter((im) => !idset.has(im.id));
          state.total = Math.max(0, state.total - (before - state.items.length));
          paintGrid();
        }
        renderDock();
        refreshSummary();
      }
      const donePrev = prev.filter((p) => okIDs.includes(p.id));
      if (donePrev.length && !opt.quiet) pushUndo({ prev: donePrev });
      const actions = [];
      if (rest.length) actions.push({ label: "重试剩余", onAction: () => applyStatus(rest, status, opt) });
      if (donePrev.length) actions.push({ label: "撤销已成功", onAction: () => undoStatus(donePrev) });
      toast((okIDs.length ? "已处理 " + okIDs.length + " 张，" : "") + "还有 " + rest.length + " 张没成功", { sticky: true, actions });
    } finally {
      state.busy = false;
    }
  }

  async function postStatus(ids, status, project) {
    const done = [];
    for (let i = 0; i < ids.length; i += 500) {
      const part = ids.slice(i, i + 500);
      try {
        await api("/api/images/status", { method: "POST", body: JSON.stringify({ ids: part, status, project_id: project || 0 }) });
        done.push(...part);
      } catch (e) {
        e.done = done.slice();
        e.rest = ids.slice(i);
        throw e;
      }
    }
    return done;
  }

  async function undoStatus(prev) {
    const groups = new Map();
    for (const p of prev) {
      const key = (p.project_id || 0) + "|" + p.status;
      if (!groups.has(key)) groups.set(key, []);
      groups.get(key).push(p.id);
    }
    try {
      for (const [key, ids] of groups) {
        const [project, st] = key.split("|");
        await postStatus(ids, st, Number(project) || 0);
      }
      toast("已撤销");
      if (state.view === "review") await reloadImages();
      await refreshSummary();
      if (state.lightbox) openLightbox(state.lightbox);
    } catch (e) {
      const finished = new Set(e.done || []);
      const left = prev.filter((p) => !finished.has(p.id));
      toast(finished.size ? "撤销了 " + finished.size + " 张，还有 " + left.length + " 张" : (e.message || "撤销失败"), left.length ? { action: "重试剩余", onAction: () => undoStatus(left) } : null);
      if (state.view === "review") await reloadImages();
    }
  }

  async function shareImage(id) {
    if (state.busy) return;
    state.busy = true;
    toast("正在上传…", { id: "up", sticky: true });
    try {
      const sh = await api("/api/images/" + id + "/share", { method: "POST" });
      try {
        await copyText(sh.url);
        dismissToast("up");
        toast("已复制链接");
      } catch {
        dismissToast("up");
        toast("已经传到图床。这次没复制成功，可以到「已分享链接」再复制。");
      }
      refreshSummary();
      if (state.view === "shares") loadShares();
    } catch (e) {
      dismissToast("up");
      if (e.status === 400 && /图床|设置|占位|密钥|地址/.test(e.message)) {
        toast(e.message, { action: "去设置", onAction: () => { location.hash = "#/settings"; } });
      } else toast(e.message || "上传失败");
    } finally {
      state.busy = false;
    }
  }

  function pushUndo(entry) {
    if (!entry || !entry.prev || !entry.prev.length) return;
    state.undoStack.push(entry);
    if (state.undoStack.length > 40) state.undoStack.shift();
  }

  async function undoLast() {
    const entry = state.undoStack.pop();
    if (!entry) { toast("没有可撤销的操作"); return; }
    await undoStatus(entry.prev);
    if (entry.compare) {
      state.compare = entry.compare.slice();
      state.cmpVersion++;
      renderDock();
      if (state.compare.length >= 2) { state.compareOpen = true; renderCompare(); }
    }
  }

  async function kickFromCompare(id) {
    const before = state.compare.slice();
    const prevStatus = viewStatus(state.byId.get(id));
    const queue = state.items.map((im) => im.id);
    const idx = queue.indexOf(id);
    let next = null;
    for (let i = idx + 1; i < queue.length; i++) {
      if (!state.compare.includes(queue[i]) && queue[i] !== id) { next = queue[i]; break; }
    }
    const status = state.scope === "project" ? "passed" : "archived";
    await applyStatus([id], status, { quiet: true });
    const now = viewStatus(state.byId.get(id));
    if (now === prevStatus) return;
    pushUndo({ prev: [{ id, status: prevStatus, project_id: scopeProjectID() }], compare: before });
    state.compare = state.compare.filter((x) => x !== id);
    if (next) state.compare.push(next);
    state.cmpVersion++;
    renderDock();
    if (state.compare.length >= 2) renderCompare();
    else closeCompare();
  }

  async function addBatchToProject(ids) {
    ids = [...new Set(ids || [])];
    if (!ids.length) { toast("这一批是空的"); return; }
    if (!state.projects.length) { toast("先新建一个项目"); openCreateProject(); return; }
    const pick = await new Promise((resolve) => {
      const scrim = h("div", { class: "scrim" },
        h("div", { class: "dialog", role: "dialog" },
          h("h2", {}, "加入项目"),
          h("p", {}, "只记下关系，不复制文件，图仍留在总待看。"),
          h("div", { class: "project-list" }, state.projects.map((p) => h("button", { type: "button", class: "project-row", onclick: () => { scrim.remove(); resolve(p.id); } }, h("span", { class: "name" }, p.name)))),
          h("div", { class: "actions" }, h("button", { type: "button", class: "btn ghost", onclick: () => { scrim.remove(); resolve(0); } }, "取消")),
        ),
      );
      $("modalRoot").append(scrim);
    });
    if (!pick) return;
    try {
      let added = 0;
      for (let i = 0; i < ids.length; i += 500) {
        const res = await api("/api/projects/" + pick + "/members", { method: "POST", body: JSON.stringify({ ids: ids.slice(i, i + 500) }) });
        added += res.added || 0;
      }
      toast("已加入 " + added + " 张");
      refreshSummary();
    } catch (e) { toast(e.message); }
  }

  async function downloadCleanup() {
    try {
      const pack = await api("/api/rejected/cleanup");
      downloadText("nextone-reject.ps1", pack.ps1 || "");
      downloadText("nextone-reject.sh", pack.sh || "");
      downloadText("nextone-reject.txt", pack.txt || "");
      toast("已下载清理脚本和路径清单。程序不会执行删除。");
    } catch (e) { toast(e.message); }
  }

  function downloadText(name, text) {
    const blob = new Blob([text], { type: "text/plain;charset=utf-8" });
    const url = URL.createObjectURL(blob);
    const a = h("a", { href: url, download: name });
    document.body.append(a);
    a.click();
    a.remove();
    setTimeout(() => URL.revokeObjectURL(url), 1000);
  }

  async function copyPixels(im) {
    try {
      const res = await fetch(rawURL(im));
      const blob = await res.blob();
      const bmp = await createImageBitmap(blob);
      const canvas = document.createElement("canvas");
      canvas.width = bmp.width;
      canvas.height = bmp.height;
      canvas.getContext("2d").drawImage(bmp, 0, 0);
      const png = await new Promise((resolve) => canvas.toBlob(resolve, "image/png"));
      await navigator.clipboard.write([new ClipboardItem({ "image/png": png })]);
      toast("已复制图像");
    } catch (e) { toast("没能复制图像"); }
  }

  async function revealImage(id) {
    try { await api("/api/images/" + id + "/reveal", { method: "POST" }); }
    catch (e) { toast(e.message); }
  }

  function setStage(color) {
    state.stageBg = color;
    localStorage.setItem("nextone-stage", color);
    document.documentElement.style.setProperty("--stage", color);
    const lb = $("lightbox");
    if (lb) lb.style.setProperty("--stage", color);
    const cmp = $("compareView");
    if (cmp) cmp.style.setProperty("--stage", color);
    document.querySelectorAll(".swatch").forEach((el) => el.classList.toggle("on", el.title && STAGE_COLORS.find((c) => c.id === color && c.name === el.title)));
  }

  function noteBlock(im) {
    if (!im.note && !im._noteOpen) {
      return h("button", { type: "button", class: "btn ghost", onclick: () => { im._noteOpen = true; renderLightbox(im, state.items.findIndex((i) => i.id === im.id)); } }, "写备注");
    }
    const box = h("textarea", { placeholder: "只给自己看的备注" }, im.note || "");
    box.addEventListener("blur", async () => {
      const note = box.value.trim();
      try {
        await api("/api/images/" + im.id + "/note", { method: "POST", body: JSON.stringify({ note }) });
        im.note = note;
        im._noteOpen = note !== "";
        const stored = state.byId.get(im.id);
        if (stored) stored.note = note;
      } catch (e) { toast(e.message); }
    });
    return h("div", { class: "field" }, h("span", {}, "备注"), box);
  }

  function showDialog(node) {
    if (state.dialogClose) state.dialogClose();
    state.dialogClose = () => {
      node.remove();
      state.dialogClose = null;
    };
    $("modalRoot").append(node);
  }

  function closeDialog() {
    const fn = state.dialogClose;
    state.dialogClose = null;
    if (fn) fn();
  }

  async function afterProjectChange() {
    state.sourceId = 0;
    state.selection.clear();
    state.seenGen = -1;
    await refreshSummary();
    await refreshSources();
    if (state.view === "review") enterReview(state.status || "unreviewed");
    else if (state.view === "settings") enterSettings();
    else if (!location.hash || location.hash.startsWith("#/review/")) location.hash = "#/review/unreviewed";
  }

  function openProjectMenu() {
    const rows = state.projects.length
      ? state.projects.map((p) => {
          const on = projectID() === p.id;
          return h("button", { type: "button", class: "project-row" + (on ? " on" : ""), onclick: () => activateProject(p.id) },
            h("span", { class: "name" }, p.name),
            h("span", { class: "muted" }, "待看 " + (p.unreviewed || 0)),
          );
        })
      : [h("p", { class: "muted" }, "还没有项目。")];
    const scrim = h("div", { class: "scrim", id: "projectDialog" },
      h("div", { class: "dialog", role: "dialog", "aria-modal": "true" },
        h("h2", {}, "项目"),
        h("p", {}, "回看按项目分开。点一个项目进入它的待看。"),
        h("div", { class: "project-list" }, rows),
        h("div", { class: "actions" },
          h("button", { type: "button", class: "btn primary", onclick: openCreateProject }, "新建项目"),
          h("button", { type: "button", class: "btn", onclick: openAddProject }, "添加项目"),
          h("button", { type: "button", class: "btn ghost", onclick: closeDialog }, "关闭"),
        ),
      ),
    );
    showDialog(scrim);
  }

  async function activateProject(id) {
    try {
      await api("/api/projects/" + id + "/activate", { method: "POST" });
      closeDialog();
      await afterProjectChange();
    } catch (e) { toast(e.message); }
  }

  function openCreateProject() {
    const name = h("input", { id: "projName", type: "text", placeholder: "例如 夜景试片", spellcheck: "false" });
    const dir = h("input", { id: "projDir", type: "text", placeholder: "例如 D:\\nextone\\night", spellcheck: "false" });
    const scrim = h("div", { class: "scrim", id: "projectDialog" },
      h("div", { class: "dialog", role: "dialog", "aria-modal": "true" },
        h("h2", {}, "新建项目"),
        h("p", {}, "项目目录是导出的目的地。现在不会复制图片。目录不存在时，只创建这一层文件夹。"),
        field("名称", name),
        field("项目目录", dir),
        h("div", { class: "actions" },
          h("button", { type: "button", class: "btn ghost", onclick: () => loadBrowse($("projDir").value, "projDir") }, "浏览…"),
          h("button", { type: "button", class: "btn ghost", onclick: closeDialog }, "取消"),
          h("button", { type: "button", class: "btn primary", onclick: submitCreate }, "创建"),
        ),
      ),
    );
    showDialog(scrim);
    name.focus();
  }

  function openAddProject() {
    const dir = h("input", { id: "openDir", type: "text", placeholder: "已有的项目文件夹", spellcheck: "false" });
    const name = h("input", { id: "openName", type: "text", placeholder: "留空则用文件夹名", spellcheck: "false" });
    const scrim = h("div", { class: "scrim", id: "projectDialog" },
      h("div", { class: "dialog", role: "dialog", "aria-modal": "true" },
        h("h2", {}, "添加项目"),
        h("p", {}, "打开一个已经存在的文件夹。如果这里已经有这个目录，会直接进入原来的项目。"),
        field("文件夹", dir),
        field("名称", name),
        h("div", { class: "actions" },
          h("button", { type: "button", class: "btn ghost", onclick: () => loadBrowse($("openDir").value, "openDir") }, "浏览…"),
          h("button", { type: "button", class: "btn ghost", onclick: closeDialog }, "取消"),
          h("button", { type: "button", class: "btn primary", onclick: submitOpen }, "添加"),
        ),
      ),
    );
    showDialog(scrim);
    dir.focus();
  }

  async function submitCreate() {
    const name = $("projName") ? $("projName").value.trim() : "";
    const dir = stripQuotes($("projDir") ? $("projDir").value : "");
    if (!name || !dir) { toast("填写名称和项目目录"); return; }
    try {
      await api("/api/projects", { method: "POST", body: JSON.stringify({ name, dir }) });
      closeDialog();
      toast("已创建项目");
      await afterProjectChange();
    } catch (e) { toast(e.message); }
  }

  async function submitOpen() {
    const dir = stripQuotes($("openDir") ? $("openDir").value : "");
    const name = $("openName") ? $("openName").value.trim() : "";
    if (!dir) { toast("选择一个已有文件夹"); return; }
    try {
      const p = await api("/api/projects/open", { method: "POST", body: JSON.stringify({ dir, name }) });
      closeDialog();
      toast("已打开「" + (p.name || "项目") + "」");
      await afterProjectChange();
    } catch (e) { toast(e.message); }
  }

  async function exportCurrent() {
    const p = state.activeProject;
    if (!p) { toast("先新建或添加一个项目"); openProjectMenu(); return; }
    const ids = state.selection.size ? [...state.selection] : [];
    const ok = await confirmModal({
      title: "导出新入选",
      body: "只复制这个项目里还没导出过的入选。已导出的会跳过。同名文件另存，不覆盖。原文件留在原地。目录：" + p.dir,
      ok: "开始复制",
    });
    if (!ok) return;
    try {
      const res = await api("/api/projects/" + p.id + "/export", { method: "POST", body: JSON.stringify(ids.length ? { ids } : {}) });
      showExportResult(res);
      if (state.view === "review") reloadImages();
    } catch (e) { toast(e.message); }
  }

  function showExportResult(res) {
    const renamed = (res.items || []).filter((it) => it.action === "renamed");
    const failed = (res.items || []).filter((it) => it.action === "failed");
    const lines = [
      h("p", {}, "新复制 " + (res.copied || 0) + " 张，另存 " + (res.renamed || 0) + " 张，内容相同未覆盖 " + (res.skipped_same || 0) + " 张，已导出过跳过 " + (res.skipped_exported || 0) + " 张" + (res.failed ? "，失败 " + res.failed + " 张" : "") + "。"),
      h("div", { class: "path" }, res.dest_dir || ""),
    ];
    if (renamed.length) {
      lines.push(h("p", { class: "muted" }, "同名且内容不同，已另存："));
      for (const it of renamed.slice(0, 8)) lines.push(h("div", { class: "path" }, (it.filename || "") + " → " + (it.detail || "")));
      if (renamed.length > 8) lines.push(h("p", { class: "muted" }, "还有 " + (renamed.length - 8) + " 个。"));
    }
    if (failed.length) {
      lines.push(h("p", { class: "muted" }, "没有复制："));
      for (const it of failed.slice(0, 6)) lines.push(h("div", { class: "path" }, (it.filename || "图片") + " · " + (it.detail || "失败")));
    }
    lines.push(h("p", {}, "原文件没有改动。"));
    showDialog(h("div", { class: "scrim", id: "exportResult" },
      h("div", { class: "dialog", role: "dialog", "aria-modal": "true" },
        h("h2", {}, "导出结果"),
        ...lines,
        h("div", { class: "actions" }, h("button", { type: "button", class: "btn primary", onclick: closeDialog }, "好")),
      ),
    ));
  }

  async function enterShares() {
    state.view = "shares";
    renderNav();
    main.replaceChildren(h("div", { class: "page", id: "sharePage" },
      h("div", { class: "title-row" }, h("h1", {}, "已分享链接")),
      h("p", { class: "intro" }, "每次分享记在这里：链接、时间和当时的文件名。图片卡片上不显示分享状态。"),
      h("div", { id: "shareList" }, h("p", { class: "muted" }, "正在读取…")),
    ));
    await loadShares();
  }

  async function loadShares() {
    state.shareItems = [];
    state.shareTotal = 0;
    return fetchShares(true);
  }

  async function fetchShares(reset) {
    const list = $("shareList");
    if (!list) return;
    const offset = reset ? 0 : (state.shareItems || []).length;
    try {
      const data = await api("/api/shares?limit=100&offset=" + offset);
      const batch = data.items || [];
      if (reset) state.shareItems = [];
      const seen = new Set((state.shareItems || []).map((sh) => sh.id));
      for (const sh of batch) if (!seen.has(sh.id)) state.shareItems.push(sh);
      state.shareTotal = data.total || 0;
      if (!state.shareItems.length) {
        list.replaceChildren(emptyBlock("还没有分享记录", "在大图里点「分享并复制」。链接会留在这里，方便以后再复制。"));
        return;
      }
      list.replaceChildren(...state.shareItems.map(shareRow));
      if (state.shareTotal > state.shareItems.length) {
        list.append(h("div", { class: "load-more" },
          h("span", { class: "muted" }, "已显示 " + state.shareItems.length + " / " + state.shareTotal),
          h("button", { type: "button", class: "btn", onclick: () => fetchShares(false) }, "继续加载"),
        ));
      }
    } catch (e) {
      if (!reset && state.shareItems && state.shareItems.length) {
        toast(e.message);
        return;
      }
      list.replaceChildren(emptyBlock("没有读出来", e.message, h("button", { type: "button", class: "btn", onclick: loadShares }, "重试")));
    }
  }

  function pathLine(p) {
    const el = h("div", { class: "path" });
    appendPath(el, p);
    return el;
  }

  function shareRow(sh) {
    const thumb = h("img", { src: "/api/shares/" + sh.id + "/thumb?v=" + encodeURIComponent(sh.rev || ""), alt: "" });
    thumb.addEventListener("error", () => {
      const ph = h("div", { class: "ph" }, "无图");
      thumb.replaceWith(ph);
    });
    return h("article", { class: "share-row" },
      thumb,
      h("div", {},
        h("strong", {}, sh.filename || "图片"),
        h("div", { class: "muted" }, formatTime(sh.created_at) + (sh.host_name ? " · " + sh.host_name : "")),
        h("a", { class: "url", href: sh.url, target: "_blank", rel: "noopener noreferrer" }, sh.url),
        sh.original_path ? pathLine(sh.original_path) : null,
      ),
      h("div", { class: "share-actions" },
        h("button", { type: "button", class: "btn brass", onclick: () => copyText(sh.url).then(() => toast("已复制")).catch((e) => toast(e.message)) }, "复制"),
        sh.image_id ? h("button", { type: "button", class: "btn", onclick: () => openLightbox(sh.image_id) }, "查看原图") : null,
        h("button", { type: "button", class: "btn ghost", onclick: () => deleteShare(sh) }, "移除记录"),
      ),
    );
  }

  async function deleteShare(sh) {
    const ok = await confirmModal({
      title: "移除这条链接记录",
      body: "只从本机列表里拿掉。已经传到图床上的图片还在那边。",
      ok: "移除记录",
    });
    if (!ok) return;
    try {
      await api("/api/shares/" + sh.id, { method: "DELETE" });
      toast("已移除记录");
      await loadShares();
      refreshSummary();
    } catch (e) { toast(e.message); }
  }

  async function enterSettings() {
    state.view = "settings";
    renderNav();
    main.replaceChildren(h("div", { class: "settings" }, h("p", { class: "muted" }, "正在读取设置…")));
    try {
      const id = projectID();
      const [settings, sources, unassigned] = await Promise.all([
        api("/api/settings"),
        id ? api("/api/sources?project_id=" + id) : Promise.resolve([]),
        api("/api/sources?unassigned=1"),
      ]);
      state.settings = settings;
      state.sources = sources || [];
      state.unassigned = unassigned || [];
      if (state.view !== "settings") return;
      renderSettings();
    } catch (e) {
      main.replaceChildren(emptyBlock("设置没有读出来", e.message, h("button", { type: "button", class: "btn", onclick: enterSettings }, "重试")));
    }
  }

  function renderSettings() {
    const host = state.settings.host || { mode: "", name: "", http: { headers: [], fields: [] }, s3: { path_style: true, region: "us-east-1" } };
    const http = host.http || {};
    const s3 = host.s3 || {};
    main.replaceChildren(h("div", { class: "settings" },
      projectCard(),
      sourceCard(),
      unassignedCard(),
      h("form", { class: "card", id: "hostForm", onsubmit: (e) => { e.preventDefault(); saveHost(); } },
        h("h2", {}, "图床"),
        h("p", { class: "intro" }, "分享时读取原图并上传到这里，再把链接记到「已分享链接」。上传不移动原图，也不复制进项目目录，卡片上也不出现已分享。"),
        h("div", { class: "radios" },
          radio("mode", "", "先不配置", host.mode === "" || !host.mode),
          radio("mode", "http", "HTTP 上传", host.mode === "http"),
          radio("mode", "s3", "S3 兼容", host.mode === "s3"),
        ),
        field("显示名称", h("input", { id: "hostName", type: "text", value: host.name || "", placeholder: "例如 我的兰空" })),
        h("div", { id: "httpFields" },
          h("p", { class: "muted" }, "使用 multipart/form-data。文件字段名要和图床文档一致。链接字段是 JSON 路径，例如 data.url。留空则自动尝试常见字段。"),
          field("常见模板", h("select", { id: "preset", onchange: applyPreset },
            h("option", { value: "" }, "选择模板…"),
            PRESETS.map((p) => h("option", { value: p.id }, p.name)),
          )),
          field("上传地址", h("input", { id: "upload_url", type: "text", value: http.upload_url || "", placeholder: "https://example.com/upload", spellcheck: "false" })),
          h("div", { class: "grid-2" },
            field("文件字段名", h("input", { id: "file_field", type: "text", value: http.file_field || "file" })),
            field("链接字段", h("input", { id: "url_path", type: "text", value: http.url_path || "", placeholder: "data.url" })),
          ),
          h("div", { class: "field" }, h("span", {}, "请求头"), h("div", { id: "headers" })),
          h("button", { type: "button", class: "btn ghost", onclick: () => addKVRow($("headers"), "", "") }, "添加请求头"),
          h("div", { class: "field" }, h("span", {}, "附加表单字段"), h("div", { id: "fields" })),
          h("button", { type: "button", class: "btn ghost", onclick: () => addKVRow($("fields"), "", "") }, "添加字段"),
        ),
        h("div", { id: "s3Fields" },
          h("p", { class: "muted" }, "Path-style 适合 MinIO 一类兼容服务。公开 URL 前缀留空时，复制出去的就是上传地址本身。"),
          field("Endpoint", h("input", { id: "s3_endpoint", type: "text", value: s3.endpoint || "", placeholder: "https://s3.amazonaws.com", spellcheck: "false" })),
          h("div", { class: "grid-2" },
            field("Region", h("input", { id: "s3_region", type: "text", value: s3.region || "us-east-1" })),
            field("Bucket", h("input", { id: "s3_bucket", type: "text", value: s3.bucket || "" })),
          ),
          h("div", { class: "grid-2" },
            field("Access Key", h("input", { id: "s3_access", type: "text", value: "", placeholder: s3.access_key_set ? "已保存，留空则不修改" : "", spellcheck: "false" })),
            field("Secret Key", h("input", { id: "s3_secret", type: "password", value: "", placeholder: s3.secret_key_set ? "已保存，留空则不修改" : "", spellcheck: "false" })),
          ),
          h("div", { class: "grid-2" },
            field("对象前缀", h("input", { id: "s3_prefix", type: "text", value: s3.prefix || "", placeholder: "nextone" })),
            field("公开 URL 前缀", h("input", { id: "s3_public", type: "text", value: s3.public_base || "", placeholder: "https://cdn.example.com", spellcheck: "false" })),
          ),
          field("ACL（可选）", h("input", { id: "s3_acl", type: "text", value: s3.acl || "", placeholder: "public-read" })),
          h("label", { class: "checkline" }, h("input", { id: "s3_path_style", type: "checkbox", checked: s3.path_style !== false }), "使用 path-style"),
        ),
        h("div", {}, h("button", { type: "submit", class: "btn primary" }, "保存图床")),
      ),
      aboutCard(),
    ));
    fillKV("headers", http.headers || []);
    fillKV("fields", http.fields || []);
    syncMode();
    for (const input of document.querySelectorAll('input[name="mode"]')) input.addEventListener("change", syncMode);
  }

  function radio(name, value, label, checked) {
    return h("label", { class: "checkline" }, h("input", { type: "radio", name, value, checked }), label);
  }
  function field(label, input) { return h("label", { class: "field" }, h("span", {}, label), input); }
  function syncMode() {
    const mode = document.querySelector('input[name="mode"]:checked')?.value || "";
    const http = $("httpFields");
    const s3 = $("s3Fields");
    if (http) http.hidden = mode !== "http";
    if (s3) s3.hidden = mode !== "s3";
  }
  function addKVRow(container, key, value, set) {
    if (!container) return;
    const row = h("div", { class: "kv-row" },
      h("input", { class: "k", type: "text", value: key || "", placeholder: "名称", spellcheck: "false" }),
      h("input", { class: "v", type: "text", value: value || "", placeholder: set ? "已保存，留空则不修改" : "值", spellcheck: "false" }),
      h("button", { type: "button", class: "btn ghost", onclick: () => row.remove() }, "移除"),
    );
    container.append(row);
  }
  function fillKV(id, rows) {
    const root = $(id);
    if (!root) return;
    root.replaceChildren();
    for (const row of rows) addKVRow(root, row.key, row.set ? "" : (row.value || ""), !!row.set);
  }
  function readKV(id) {
    const root = $(id);
    if (!root) return [];
    return [...root.querySelectorAll(".kv-row")].map((row) => ({
      key: row.querySelector(".k").value.trim(),
      value: row.querySelector(".v").value,
    })).filter((x) => x.key);
  }
  function applyPreset(e) {
    const p = PRESETS.find((x) => x.id === e.target.value);
    e.target.value = "";
    if (!p) return;
    const http = document.querySelector('input[name="mode"][value="http"]');
    if (http) http.checked = true;
    syncMode();
    $("hostName").value = p.name;
    $("upload_url").value = p.upload_url;
    $("file_field").value = p.file_field;
    $("url_path").value = p.url_path;
    fillKV("headers", p.headers || []);
    fillKV("fields", p.fields || []);
    toast(p.note || "已填入模板，密钥需要你自己填");
  }
  async function saveHost() {
    const mode = document.querySelector('input[name="mode"]:checked')?.value || "";
    const body = {
      mode,
      name: $("hostName").value.trim(),
      http: {
        upload_url: $("upload_url").value.trim(),
        file_field: $("file_field").value.trim(),
        url_path: $("url_path").value.trim(),
        headers: readKV("headers"),
        fields: readKV("fields"),
      },
      s3: {
        endpoint: $("s3_endpoint").value.trim(),
        region: $("s3_region").value.trim(),
        bucket: $("s3_bucket").value.trim(),
        access_key: $("s3_access").value.trim(),
        secret_key: $("s3_secret").value,
        prefix: $("s3_prefix").value.trim(),
        public_base: $("s3_public").value.trim(),
        acl: $("s3_acl").value.trim(),
        path_style: $("s3_path_style").checked,
      },
    };
    try {
      state.settings = await api("/api/settings/host", { method: "PUT", body: JSON.stringify(body) });
      toast("已保存");
    } catch (e) { toast(e.message); }
  }

  function projectCard() {
    const p = state.activeProject;
    if (!p) {
      return h("section", { class: "card" },
        h("h2", {}, "项目"),
        h("p", { class: "intro" }, "先新建一个项目，或添加一个已有的项目文件夹。每个项目有自己的待看、落选和废片。"),
        h("div", { class: "actions" },
          h("button", { type: "button", class: "btn primary", onclick: openCreateProject }, "新建项目"),
          h("button", { type: "button", class: "btn", onclick: openAddProject }, "添加项目"),
        ),
      );
    }
    const name = h("input", { id: "renameProject", type: "text", value: p.name, spellcheck: "false" });
    return h("section", { class: "card" },
      h("h2", {}, "当前项目"),
      h("p", { class: "intro" }, "导出时，图片会复制到下面这个目录。移除项目只删索引，不删除该目录里的文件，也不动原图。"),
      field("名称", name),
      h("div", { class: "path" }, p.dir || ""),
      p.dir_missing ? h("p", { class: "muted" }, "这个目录现在不在。") : null,
      h("div", { class: "actions" },
        h("button", { type: "button", class: "btn", onclick: () => saveProjectName(name.value) }, "保存名称"),
        h("button", { type: "button", class: "btn ghost", onclick: () => removeProject(p) }, "移除项目"),
      ),
    );
  }

  function sourceCard() {
    return h("section", { class: "card" },
      h("h2", {}, "来源文件夹"),
      h("p", { class: "intro" }, "来源挂在当前项目上，只作只读索引。扫描收录 png、jpg、jpeg、gif、webp、bmp、tif、tiff，不复制文件。"),
      h("div", { id: "sourceList" }, buildSourceRows()),
      projectID() ? h("div", { class: "add-row" },
        h("input", { id: "newPath", type: "text", placeholder: "例如 D:\\ChatGPT\\images", spellcheck: "false" }),
        h("button", { type: "button", class: "btn", onclick: () => addSourcePath($("newPath").value) }, "添加"),
        h("button", { type: "button", class: "btn ghost", onclick: () => loadBrowse("", "") }, "浏览…"),
      ) : h("p", { class: "muted" }, "先选择项目，再添加来源。"),
      state.summary.missing ? h("p", { class: "muted" }, state.summary.missing + " 张失联。索引、分类和项目关系都还留着。") : null,
    );
  }

  function unassignedCard() {
    if (!state.unassigned || !state.unassigned.length) return null;
    return h("section", { class: "card" },
      h("h2", {}, "尚未归入项目"),
      h("p", { class: "intro" }, "这些文件夹是以前扫进来的，还没有放进任何一个项目。归入后，图会出现在当前项目的待看里。"),
      h("div", {}, state.unassigned.map((s) => h("div", { class: "source-row" },
        h("div", {},
          h("div", { class: "path", title: s.path }, s.path),
          h("div", { class: "muted" }, s.images + " 张"),
        ),
        h("button", { type: "button", class: "btn", onclick: () => attachSource(s) }, "归入当前项目"),
      ))),
    );
  }
  function buildSourceRows() {
    if (!state.sources.length) return h("p", { class: "muted" }, "还没有文件夹。");
    return state.sources.map((s) => h("div", { class: "source-row" },
      h("div", {},
        h("div", { class: "path", title: s.path }, s.path),
        h("div", { class: "muted" }, s.images + " 张" + (s.missing ? " · " + s.missing + " 个原文件不在" : "")),
      ),
      h("button", { type: "button", class: "btn ghost", onclick: () => removeSource(s) }, "移除"),
    ));
  }
  async function refreshSourceList() {
    await refreshSources();
    const list = $("sourceList");
    if (list) {
      const rows = buildSourceRows();
      list.replaceChildren(...(Array.isArray(rows) ? rows : [rows]));
    }
    const sel = $("sourceFilter");
    if (sel) {
      const cur = sel.value;
      sel.replaceChildren(h("option", { value: "" }, "全部来源"), ...state.sources.map((s) => h("option", { value: String(s.id) }, shortPath(s.path))));
      sel.value = cur;
    }
  }
  async function addSourcePath(path) {
    path = stripQuotes(path);
    if (!projectID()) { toast("先新建或添加一个项目"); return; }
    if (!path) { toast("先填一个文件夹路径"); return; }
    try {
      await api("/api/sources", { method: "POST", body: JSON.stringify({ path, project_id: projectID() }) });
      const input = $("newPath");
      if (input) input.value = "";
      toast("已添加来源，正在扫描");
      closeBrowse();
      await refreshSourceList();
      await refreshSummary();
    } catch (e) { toast(e.message); }
  }
  async function removeSource(s) {
    const ok = await confirmModal({
      title: "移除此来源",
      body: "只从索引里拿走这个文件夹。磁盘上的图片留在原处。已记下的分享链接会保留。",
      ok: "移除",
    });
    if (!ok) return;
    try {
      await api("/api/sources/" + s.id, { method: "DELETE" });
      toast("已移除来源");
      await refreshSourceList();
      await refreshSummary();
    } catch (e) { toast(e.message); }
  }
  async function clearMissing() {
    const ok = await confirmModal({
      title: "清除失效索引",
      body: "这些记录对应的原文件已经不在路径上。清除只删数据库里的索引。",
      ok: "清除",
    });
    if (!ok) return;
    try {
      const res = await api("/api/images/clear-missing", { method: "POST" });
      toast("已清除 " + res.cleared + " 条索引");
      state.seenGen = -1;
      await refreshSummary();
      if (state.view === "settings") enterSettings();
    } catch (e) { toast(e.message); }
  }

  function aboutCard() {
    const dir = state.settings && state.settings.data_dir || "";
    return h("section", { class: "card" },
      h("h2", {}, "原图与数据"),
      h("p", { class: "intro" }, "只保存路径和分类。扫描、落选、废片、分享都不改原文件，也不会把它们复制进项目目录。只有导出时才复制，而且不移动。缩略图写在下面这个数据目录里。"),
      h("div", { class: "path" }, dir),
      h("div", { class: "actions" },
        h("button", { type: "button", class: "btn ghost", onclick: () => copyText(dir).then(() => toast("已复制数据目录")).catch((e) => toast(e.message)) }, "复制数据目录"),
      ),
      h("p", { class: "muted" }, "图床密钥存在本机数据库，不在程序目录里。版本 " + ((state.settings && state.settings.version) || "") + "。"),
    );
  }

  async function saveProjectName(name) {
    if (!projectID()) return;
    try {
      await api("/api/projects/" + projectID(), { method: "PATCH", body: JSON.stringify({ name }) });
      toast("已保存名称");
      await refreshSummary();
      if (state.view === "settings") enterSettings();
    } catch (e) { toast(e.message); }
  }

  async function removeProject(p) {
    const ok = await confirmModal({
      title: "移除项目「" + p.name + "」",
      body: "只删除这个项目的索引和分类。项目目录里已经导出的文件留在原地，来源里的原图也不会动。",
      ok: "移除项目",
    });
    if (!ok) return;
    try {
      await api("/api/projects/" + p.id, { method: "DELETE" });
      toast("已移除项目");
      state.sourceId = 0;
      await refreshSummary();
      await refreshSources();
      if (state.view === "review") enterReview(state.status);
      else if (state.view === "settings") enterSettings();
    } catch (e) { toast(e.message); }
  }

  async function attachSource(s) {
    if (!projectID()) { toast("先新建或添加一个项目"); return; }
    try {
      await api("/api/projects/" + projectID() + "/attach-source", { method: "POST", body: JSON.stringify({ source_id: s.id }) });
      toast("已归入当前项目");
      await refreshSummary();
      if (state.view === "settings") enterSettings();
    } catch (e) { toast(e.message); }
  }

  async function loadBrowse(path, target) {
    if (arguments.length > 1) state.browseTarget = target || "";
    try {
      state.browse = await api("/api/browse?path=" + encodeURIComponent(path || ""));
      state.browseOpen = true;
      renderBrowse();
    } catch (e) { toast(e.message); }
  }
  function closeBrowse() {
    state.browseOpen = false;
    $("browser")?.remove();
  }
  function renderBrowse() {
    const data = state.browse || { dirs: [], roots: [] };
    const scrim = h("div", { class: "scrim", id: "browser" },
      h("div", { class: "dialog wide", role: "dialog", "aria-modal": "true" },
        h("h2", {}, "选择文件夹"),
        h("div", { class: "path" }, data.path || ""),
        data.notice ? h("p", { class: "muted" }, data.notice) : null,
        h("div", { class: "crumbs" },
          data.parent ? h("button", { type: "button", onclick: () => loadBrowse(data.parent) }, "上一级") : null,
          (data.roots || []).map((r) => h("button", { type: "button", onclick: () => loadBrowse(r.path) }, r.name)),
        ),
        h("div", { class: "dir-list" },
          (data.dirs || []).length
            ? data.dirs.map((d) => h("button", { type: "button", onclick: () => loadBrowse(d.path) }, d.name))
            : h("p", { class: "muted" }, "这个文件夹里没有子目录。"),
          data.truncated ? h("p", { class: "muted" }, "子目录太多，只列出一部分。") : null,
        ),
        h("div", { class: "actions" },
          h("button", { type: "button", class: "btn ghost", onclick: closeBrowse }, "取消"),
          h("button", { type: "button", class: "btn primary", onclick: () => {
            if (state.browseTarget) {
              const input = $(state.browseTarget);
              if (input) input.value = data.path || "";
              closeBrowse();
              return;
            }
            addSourcePath(data.path);
          } }, state.browseTarget ? "使用此文件夹" : "添加此文件夹"),
        ),
      ),
    );
    $("browser")?.remove();
    $("modalRoot").append(scrim);
  }

  function openHelp() {
    if (state.helpOpen) return;
    state.helpOpen = true;
    const scrim = h("div", { class: "scrim", id: "help" },
      h("div", { class: "dialog", role: "dialog" },
        h("h2", {}, "快捷键"),
        h("p", {}, "点击图片打开大图。选择模式、Ctrl/⌘ 点击或 Shift 连选可以一次处理多张。"),
        h("p", {}, "大图里：A 执行左侧动作并切到下一张，X 执行右侧动作，S 分享并复制，C 加入对比，1 看实际像素，Esc 关闭。"),
        h("p", {}, "落选和废片只改分类。分享只上传并记下链接，卡片上不会出现已分享，也不会复制进项目目录。"),
        h("p", {}, "导出在工具栏里。它把这个项目还没导出过的入选复制到项目目录，不移动原文件。同名且内容不同会另存，不会覆盖。"),
        h("div", { class: "actions" }, h("button", { type: "button", class: "btn", onclick: closeHelp }, "知道了")),
      ),
    );
    $("modalRoot").append(scrim);
  }
  function closeHelp() {
    state.helpOpen = false;
    $("help")?.remove();
  }

  function onKey(e) {
    if (e.key === "Escape") {
      if (state.confirmFinish) { state.confirmFinish(); e.preventDefault(); return; }
      if (state.browseOpen) { closeBrowse(); return; }
      if (state.dialogClose) { closeDialog(); return; }
      if (state.helpOpen) { closeHelp(); return; }
      if (state.compareOpen) { closeCompare(); return; }
      if (state.lightbox) { closeLightbox(); return; }
      return;
    }
    if (isTyping(e.target) || state.confirmFinish) return;
    if ((e.key === "z" || e.key === "Z") && !e.shiftKey && !e.altKey && state.view === "review") {
      e.preventDefault();
      undoLast();
      return;
    }
    if (e.key === "/" && state.view === "review") {
      e.preventDefault();
      $("q")?.focus();
      return;
    }
    if (!state.lightbox || state.compareOpen) return;
    const im = state.byId.get(state.lightbox);
    if (!im) return;
    const p = primaryAction(viewStatus(im));
    const s = secondaryAction(viewStatus(im));
    if (e.key === "ArrowRight") { e.preventDefault(); stepLightbox(1); }
    else if (e.key === "ArrowLeft") { e.preventDefault(); stepLightbox(-1); }
    else if (e.key === "a" || e.key === "A") { e.preventDefault(); applyStatus([im.id], p.status, { advance: true }); }
    else if (e.key === "x" || e.key === "X") { e.preventDefault(); applyStatus([im.id], s.status, { advance: true }); }
    else if (e.key === "s" || e.key === "S") { e.preventDefault(); shareImage(im.id); }
    else if (e.key === "c" || e.key === "C") { e.preventDefault(); toggleCompare(im.id); renderLightbox(im, state.items.findIndex((i) => i.id === im.id)); }
    else if (e.key === "1") { e.preventDefault(); $("lbStage")?.classList.toggle("actual"); }
  }

  async function init() {
    $("scanBtn").onclick = async () => {
      try {
        await api("/api/scan", { method: "POST" });
        toast("开始扫描");
      } catch (e) { toast(e.message); }
    };
    $("helpBtn").onclick = openHelp;
    $("projectBtn").onclick = () => { refreshSummary().finally(openProjectMenu); };
    window.addEventListener("hashchange", onRoute);
    window.addEventListener("keydown", onKey);
    try {
      state.summary = await api("/api/summary");
      state.activeProject = state.summary.active_project || null;
      state.projects = await api("/api/projects");
      state.seenGen = state.summary.index_gen;
      await refreshSources();
      renderProjectButton();
      document.documentElement.style.setProperty("--stage", state.stageBg);
    } catch (e) {
      main.replaceChildren(emptyBlock("连不上", e.message));
      return;
    }
    renderScanState();
    renderDock();
    if (!location.hash) location.hash = "#/review/unreviewed";
    else onRoute();
    setInterval(() => { refreshSummary(); }, 2000);
  }

  init();
})();
