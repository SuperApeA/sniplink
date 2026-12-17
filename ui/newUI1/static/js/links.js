// links.js — create, read, filter, and delete short links.

const state = {
  links: [],
  search: "",
  filter: "all",
  sort: "newest"
};

let pendingDelete = null;

/* --------------------------------------------------------------------------
   Data
   -------------------------------------------------------------------------- */

async function loadMyLinks() {
  const recent = document.getElementById("recentList");
  const library = document.getElementById("allLinks");
  [recent, library].forEach((container) => {
    if (container) renderSkeleton(container);
  });

  try {
    const response = await apiRequest("/links/my_links");
    const data = await response.json().catch(() => ({}));
    if (!response.ok) throw new Error(data.error || "load failed");
    state.links = Array.isArray(data.links) ? data.links : [];
    renderAll();
  } catch (error) {
    if (error && error.status === 401) return;
    renderLoadError(recent);
    renderLoadError(library);
  }
}

function renderAll() {
  updateSummary();
  renderOverview();
  renderRecent();
  renderLibrary();
}

function totalClicks() {
  return state.links.reduce((sum, link) => sum + (Number(link.click_count) || 0), 0);
}

function activeLinks() {
  return state.links.filter((link) => !isExpired(link));
}

function updateSummary() {
  const total = document.getElementById("statTotal");
  const clicks = document.getElementById("statClicks");
  const active = document.getElementById("statActive");
  if (total) total.textContent = formatNumber(state.links.length);
  if (clicks) clicks.textContent = formatNumber(totalClicks());
  if (active) active.textContent = formatNumber(activeLinks().length);
}

function renderOverview() {
  const clicks = document.getElementById("overviewClicks");
  if (!clicks) return;

  const active = activeLinks();
  const total = totalClicks();
  const average = state.links.length ? Math.round(total / state.links.length) : 0;

  clicks.textContent = formatNumber(total);
  document.getElementById("overviewActive").textContent = formatNumber(active.length);
  document.getElementById("overviewAvg").textContent = formatNumber(average);

  const top = state.links
    .filter((link) => (Number(link.click_count) || 0) > 0)
    .sort((a, b) => (Number(b.click_count) || 0) - (Number(a.click_count) || 0))
    .slice(0, 3);

  const container = document.getElementById("topLinks");
  if (!container) return;

  if (!top.length) {
    container.innerHTML = '<p class="overview-empty">还没有点击数据。分享出去，第一条点击就会出现。</p>';
    return;
  }

  const max = Number(top[0].click_count) || 1;
  container.innerHTML = top
    .map((link) => {
      const count = Number(link.click_count) || 0;
      const width = Math.max(4, Math.round((count / max) * 100));
      return `<div class="top-link">
        <span class="top-code" title="${escapeHTML(link.code)}">${escapeHTML(link.code)}</span>
        <span class="top-bar" aria-hidden="true"><span style="--bar:${width}%"></span></span>
        <span class="top-count">${formatNumber(count)}</span>
      </div>`;
    })
    .join("");
}

function renderRecent() {
  const container = document.getElementById("recentList");
  if (!container) return;

  if (!state.links.length) {
    container.innerHTML = `<div class="empty-state">
      <div class="empty-mark">${icon("cut")}</div>
      <h3>还没有短链。</h3>
      <p>用上面的表单生成第一条，分享会变得更轻一点。</p>
      <button class="btn btn--ghost" type="button" data-focus-create>${icon("plus")}<span>开始创建</span></button>
    </div>`;
    return;
  }

  const recent = state.links
    .slice()
    .sort((a, b) => new Date(b.created_at) - new Date(a.created_at))
    .slice(0, 4);

  container.innerHTML = recent.map((link) => linkRowTemplate(link, true)).join("");
}

function renderLibrary() {
  const container = document.getElementById("allLinks");
  if (!container) return;

  const all = state.links;
  const active = all.filter((link) => !isExpired(link));
  const expired = all.filter(isExpired);
  const ledger = container.closest(".ledger");
  const foot = document.getElementById("listFoot");

  const countAll = document.getElementById("countAll");
  const countActive = document.getElementById("countActive");
  const countExpired = document.getElementById("countExpired");
  if (countAll) countAll.textContent = all.length;
  if (countActive) countActive.textContent = active.length;
  if (countExpired) countExpired.textContent = expired.length;

  const subtitle = document.getElementById("librarySubtitle");
  if (subtitle) {
    subtitle.textContent = all.length
      ? `共 ${all.length} 条链接，${active.length} 条有效。`
      : "所有短链、点击与有效期，都在这一页。";
  }

  if (!all.length) {
    ledger?.classList.add("is-empty");
    container.innerHTML = `<div class="empty-state">
      <div class="empty-mark">${icon("cut")}</div>
      <h3>还没有链接。</h3>
      <p>生成第一条短链，让分享轻一点。</p>
      <a class="btn btn--primary" href="dashboard.html#create">${icon("plus")}<span>创建短链</span></a>
    </div>`;
    if (foot) foot.innerHTML = "";
    return;
  }

  const query = state.search.trim().toLowerCase();
  let filtered = all.slice();

  if (state.filter === "active") filtered = filtered.filter((link) => !isExpired(link));
  if (state.filter === "expired") filtered = filtered.filter(isExpired);
  if (query) {
    filtered = filtered.filter(
      (link) =>
        link.code.toLowerCase().includes(query) ||
        link.url.toLowerCase().includes(query)
    );
  }

  if (state.sort === "clicks") {
    filtered.sort((a, b) => (Number(b.click_count) || 0) - (Number(a.click_count) || 0));
  } else {
    filtered.sort((a, b) => new Date(b.created_at) - new Date(a.created_at));
  }

  if (!filtered.length) {
    ledger?.classList.add("is-empty");
    container.innerHTML = `<div class="empty-state empty-state--quiet">
      <div class="empty-mark">${icon("search")}</div>
      <h3>没有匹配的链接。</h3>
      <p>换个关键词，或清除筛选后再试。</p>
      <button class="btn btn--ghost" type="button" data-clear-filters>清除筛选</button>
    </div>`;
  } else {
    ledger?.classList.remove("is-empty");
    container.innerHTML = filtered.map((link) => linkRowTemplate(link, false)).join("");
  }

  if (foot) {
    const isFiltered = Boolean(query) || state.filter !== "all";
    foot.innerHTML = `<span>显示 ${filtered.length} 条链接${isFiltered ? "（已筛选）" : ""}</span>${
      isFiltered
        ? '<button class="text-link" type="button" data-clear-filters>清除筛选</button>'
        : ""
    }`;
  }
}

function linkRowTemplate(link, compact = false) {
  const shortUrl = `${siteOrigin()}/${link.code}`;
  const shortFull = escapeHTML(shortUrl);
  const code = escapeHTML(link.code);
  const url = escapeHTML(link.url);
  const expired = isExpired(link);
  const status = expired ? "已过期" : "有效";
  const expiry = escapeHTML(expiryLabel(link));
  const created = escapeHTML(formatRelative(link.created_at));
  const clicks = formatNumber(link.click_count);

  return `<article class="link-row${compact ? " link-row--compact" : ""}" data-code="${code}">
    <div class="link-short">
      <a class="short-anchor" href="${shortFull}" target="_blank" rel="noopener noreferrer" title="${shortFull}">
        <span class="short-host">${escapeHTML(siteHost())}/</span><span class="short-code">${code}</span>
      </a>
      <button class="icon-btn copy-mini" type="button" data-copy="${shortFull}" data-copy-icon="true" aria-label="复制短链 ${code}" title="复制短链">${icon("copy")}</button>
    </div>
    <div class="link-dest">
      <a class="dest-anchor" href="${url}" target="_blank" rel="noopener noreferrer" title="${url}">
        <span>${escapeHTML(prettyUrl(link.url))}</span>${icon("external")}
      </a>
    </div>
    <div class="link-clicks"><strong>${clicks}</strong><span>次点击</span></div>
    <div class="link-status ${expired ? "is-expired" : "is-active"}">
      <span class="status-line"><span class="status-dot"></span>${status}</span>
      <span class="status-expiry" title="创建于 ${created}">${expiry}</span>
    </div>
    ${
      compact
        ? ""
        : `<div class="link-actions">
            <button class="icon-btn icon-btn--danger" type="button" data-delete="${code}" aria-label="删除短链 ${code}" title="删除">${icon("trash")}</button>
          </div>`
    }
  </article>`;
}

/* --------------------------------------------------------------------------
   Loading and error states
   -------------------------------------------------------------------------- */

function renderSkeleton(container) {
  const rows = container.id === "recentList" ? 3 : 5;
  container.innerHTML = Array.from(
    { length: rows },
    () => `<div class="skeleton-row" aria-hidden="true">
      <span class="skeleton-line skeleton-line--short"></span>
      <span class="skeleton-line"></span>
      <span class="skeleton-line skeleton-line--tiny"></span>
      <span class="skeleton-line skeleton-line--tiny"></span>
    </div>`
  ).join("");
}

function renderLoadError(container) {
  if (!container) return;
  container.innerHTML = `<div class="empty-state empty-state--quiet">
    <div class="empty-mark">${icon("refresh")}</div>
    <h3>链接加载失败。</h3>
    <p>请检查网络连接，或确认后端服务正在运行。</p>
    <button class="btn btn--ghost" type="button" data-retry>${icon("refresh")}<span>重新加载</span></button>
  </div>`;
}

/* --------------------------------------------------------------------------
   Create form
   -------------------------------------------------------------------------- */

function initCreateForm() {
  const form = document.getElementById("createForm");
  if (!form) return;

  const prefix = document.getElementById("sitePrefix");
  if (prefix) prefix.textContent = `${siteHost()}/`;

  const urlInput = document.getElementById("longUrl");
  const codeInput = document.getElementById("customCode");
  const pasteButton = document.getElementById("pasteBtn");

  form.addEventListener("submit", handleCreate);
  urlInput?.addEventListener("input", () => clearHint("longUrlHint"));
  codeInput?.addEventListener("input", () => clearHint("customCodeHint"));

  pasteButton?.addEventListener("click", async () => {
    try {
      const text = await navigator.clipboard.readText();
      if (!text.trim()) {
        showToast("剪贴板是空的。", "error");
        return;
      }
      urlInput.value = text.trim();
      urlInput.dispatchEvent(new Event("input"));
      urlInput.focus();
    } catch {
      showToast("浏览器没有授予剪贴板权限。", "error");
    }
  });

  if (DEMO && new URLSearchParams(window.location.search).has("demoResult")) {
    const sampleUrl =
      "https://github.com/SuperApeA/sniplink/tree/main/internal/handler";
    urlInput.value = sampleUrl;
    codeInput.value = "7Kq2";
    showCreateResult(
      {
        code: "7Kq2",
        short_url: "https://sniplink.app/7Kq2",
        url: sampleUrl,
        expires_at: new Date(Date.now() + 30 * 86400000).toISOString()
      },
      { scroll: false }
    );
  }

  if (window.location.hash === "#create") {
    window.setTimeout(() => urlInput?.focus(), 180);
  }
}

function normalizeUrlInput(value) {
  if (!value) return "";
  if (/^[a-zA-Z][a-zA-Z\d+.-]*:/.test(value)) return value;
  return `https://${value}`;
}

function isValidHttpUrl(value) {
  try {
    const url = new URL(value);
    return (url.protocol === "http:" || url.protocol === "https:") && Boolean(url.host);
  } catch {
    return false;
  }
}

async function handleCreate(event) {
  event.preventDefault();
  clearAllHints();

  const urlInput = document.getElementById("longUrl");
  const codeInput = document.getElementById("customCode");
  const expireSelect = document.getElementById("expireDays");
  const button = document.getElementById("createBtn");

  let url = urlInput.value.trim();
  const code = codeInput.value.trim();

  if (!url) {
    return showHint("longUrlHint", "请先粘贴一个长链接");
  }

  url = normalizeUrlInput(url);
  if (!isValidHttpUrl(url)) {
    return showHint("longUrlHint", "请输入以 http:// 或 https:// 开头的链接");
  }

  if (code && !/^[0-9A-Za-z_-]{1,16}$/.test(code)) {
    return showHint("customCodeHint", "限 1–16 位字母、数字、下划线或短横线");
  }

  if (code && RESERVED_CODES.includes(code.toLowerCase())) {
    return showHint("customCodeHint", "这个短码是系统保留字，请换一个");
  }

  let expireDays = parseInt(expireSelect?.value ?? "0", 10);
  if (Number.isNaN(expireDays)) expireDays = 0;

  const body = {
    url,
    custom_code: code,
    expire_in: expireDays === -1 ? -1 : expireDays > 0 ? expireDays * 86400 : 0
  };

  setButtonLoading(button, true, "生成中…");

  try {
    const response = await apiRequest("/links", {
      method: "POST",
      body: JSON.stringify(body)
    });
    const data = await response.json().catch(() => ({}));

    if (!response.ok) {
      const errorCode = data.error || "";
      const message = translateError(errorCode);
      if (errorCode.includes("url")) {
        showHint("longUrlHint", message);
      } else if (errorCode.includes("custom") || errorCode === "code is reserved") {
        showHint("customCodeHint", message);
      } else {
        showToast(message, "error");
      }
      return;
    }

    urlInput.value = "";
    codeInput.value = "";
    showCreateResult(data);
    showToast("短链已生成。");
    await loadMyLinks();
  } catch (error) {
    if (error && error.status === 401) return;
    showToast("网络请求失败，请确认后端服务已启动。", "error");
  } finally {
    setButtonLoading(button, false);
  }
}

function showCreateResult(data, { scroll = true } = {}) {
  const result = document.getElementById("createResult");
  if (!result) return;

  const shortUrl = data.short_url || `${siteOrigin()}/${data.code}`;
  const display = stripProtocol(shortUrl);
  const expiry = data.expires_at ? `有效期至 ${formatDate(data.expires_at)}` : "永久有效";

  result.innerHTML = `<div class="ticket-head">
      <span class="ticket-kicker">短链已生成</span>
      <span class="ticket-expiry">${escapeHTML(expiry)}</span>
    </div>
    <div class="ticket-link">
      <a href="${escapeHTML(shortUrl)}" target="_blank" rel="noopener noreferrer" title="${escapeHTML(shortUrl)}">${escapeHTML(display)}</a>
      <button class="icon-btn ticket-copy" type="button" data-copy="${escapeHTML(shortUrl)}" data-copy-icon="true" aria-label="复制短链" title="复制短链">${icon("copy")}</button>
    </div>
    <div class="ticket-actions">
      <button class="btn btn--ghost btn--sm" type="button" data-copy="${escapeHTML(shortUrl)}">${icon("copy")}<span>复制短链</span></button>
      <a class="btn btn--ghost btn--sm" href="${escapeHTML(shortUrl)}" target="_blank" rel="noopener noreferrer">${icon("external")}<span>打开</span></a>
    </div>`;

  result.hidden = false;
  result.classList.remove("is-entering");
  void result.offsetWidth;
  result.classList.add("is-entering");

  if (scroll) {
    const reduceMotion = window.matchMedia("(prefers-reduced-motion: reduce)").matches;
    result.scrollIntoView({
      behavior: reduceMotion ? "auto" : "smooth",
      block: "nearest"
    });
  }
}

/* --------------------------------------------------------------------------
   Links page toolbar
   -------------------------------------------------------------------------- */

function updateFilterButtons() {
  document.querySelectorAll(".filter-btn").forEach((button) => {
    const active = button.dataset.filter === state.filter;
    button.classList.toggle("is-active", active);
    button.setAttribute("aria-pressed", String(active));
  });
}

function clearFilters() {
  state.search = "";
  state.filter = "all";
  state.sort = "newest";

  const search = document.getElementById("linkSearch");
  const clear = document.getElementById("clearSearch");
  const sort = document.getElementById("linkSort");
  if (search) search.value = "";
  if (clear) clear.hidden = true;
  if (sort) sort.value = "newest";

  updateFilterButtons();
  renderLibrary();
}

function initLinksToolbar() {
  const search = document.getElementById("linkSearch");
  const clear = document.getElementById("clearSearch");
  const sort = document.getElementById("linkSort");
  if (!search || !document.getElementById("allLinks")) return;

  search.addEventListener("input", () => {
    state.search = search.value;
    if (clear) clear.hidden = !search.value;
    renderLibrary();
  });

  clear?.addEventListener("click", () => {
    search.value = "";
    state.search = "";
    clear.hidden = true;
    search.focus();
    renderLibrary();
  });

  document.querySelectorAll(".filter-btn").forEach((button) => {
    button.addEventListener("click", () => {
      state.filter = button.dataset.filter;
      updateFilterButtons();
      renderLibrary();
    });
  });

  sort?.addEventListener("change", () => {
    state.sort = sort.value;
    renderLibrary();
  });

  document.addEventListener("keydown", (event) => {
    const tag = document.activeElement?.tagName;
    if (
      event.key === "/" &&
      tag !== "INPUT" &&
      tag !== "TEXTAREA" &&
      tag !== "SELECT"
    ) {
      event.preventDefault();
      search.focus();
    }
  });

  updateFilterButtons();
  initDeleteDialog();
}

/* --------------------------------------------------------------------------
   Delete dialog
   -------------------------------------------------------------------------- */

function initDeleteDialog() {
  const dialog = document.getElementById("deleteDialog");
  const list = document.getElementById("allLinks");
  if (!dialog || !list) return;

  list.addEventListener("click", (event) => {
    const button = event.target.closest("[data-delete]");
    if (!button) return;
    event.preventDefault();
    pendingDelete = button.dataset.delete;
    document.getElementById("deleteCode").textContent = pendingDelete;
    dialog.returnValue = "";
    dialog.showModal();
    document.getElementById("cancelDelete")?.focus();
  });

  dialog.addEventListener("close", async () => {
    if (dialog.returnValue !== "confirm" || !pendingDelete) {
      pendingDelete = null;
      return;
    }

    const code = pendingDelete;
    pendingDelete = null;

    try {
      const response = await apiRequest(`/links/${encodeURIComponent(code)}`, {
        method: "DELETE"
      });
      if (response.status === 204 || response.ok) {
        showToast("短链已删除。");
        await loadMyLinks();
        return;
      }
      const data = await response.json().catch(() => ({}));
      showToast(translateError(data.error), "error");
    } catch (error) {
      if (error && error.status === 401) return;
      showToast("删除失败，请稍后再试。", "error");
    }
  });
}

/* --------------------------------------------------------------------------
   Page boot
   -------------------------------------------------------------------------- */

function initDashboardPage() {
  const greeting = document.getElementById("greeting");
  if (greeting) greeting.textContent = `${getGreeting()}，${getUsername() || "朋友"}`;
  initCreateForm();
  loadMyLinks();
}

function initLinksPage() {
  initLinksToolbar();
  loadMyLinks();
}

document.addEventListener("click", (event) => {
  if (event.target.closest("[data-retry]")) {
    event.preventDefault();
    loadMyLinks();
    return;
  }

  if (event.target.closest("[data-clear-filters]")) {
    event.preventDefault();
    clearFilters();
    return;
  }

  if (event.target.closest("[data-focus-create]")) {
    event.preventDefault();
    document.getElementById("create")?.scrollIntoView({
      behavior: window.matchMedia("(prefers-reduced-motion: reduce)").matches
        ? "auto"
        : "smooth",
      block: "start"
    });
    window.setTimeout(() => document.getElementById("longUrl")?.focus(), 220);
  }
});
