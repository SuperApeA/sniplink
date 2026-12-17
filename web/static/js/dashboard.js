// dashboard.js — 控制台：创建短链、数据概览、最近创建。

/* --------------------------------------------------------------------------
   创建表单
   -------------------------------------------------------------------------- */

function showUrlHint(message) {
  document.getElementById("urlRow")?.classList.add("is-invalid");
  showHint("longUrlHint", message);
}

function showCodeHint(message) {
  document.getElementById("codeField")?.classList.add("is-invalid");
  showHint("customCodeHint", message);
}

function showExpireHint(message) {
  showHint("expireHint", message);
}

function clearCreateHints() {
  document.getElementById("urlRow")?.classList.remove("is-invalid");
  document.getElementById("codeField")?.classList.remove("is-invalid");
  clearHint("longUrlHint");
  clearHint("customCodeHint");
  clearHint("expireHint");
}

function updateSnapPreview() {
  const urlInput = document.getElementById("longUrl");
  const codeInput = document.getElementById("customCode");
  const preview = document.getElementById("snapPreview");
  const previewUrl = document.getElementById("snapPreviewUrl");
  const previewCode = document.getElementById("snapPreviewCode");
  if (!urlInput || !preview) return;

  const raw = urlInput.value.trim();
  if (!raw) {
    preview.hidden = true;
    return;
  }

  const normalized = normalizeUrlInput(raw);
  if (!isValidHttpUrl(normalized)) {
    preview.hidden = true;
    return;
  }

  const code = codeInput ? codeInput.value.trim() : "";
  if (previewUrl) previewUrl.textContent = prettyUrl(normalized);
  if (previewCode) {
    previewCode.innerHTML = code
      ? escapeHTML(code)
      : "<small>随机短码</small>";
  }
  preview.hidden = false;
}

async function handleCreate(event) {
  event.preventDefault();
  clearCreateHints();

  const urlInput = document.getElementById("longUrl");
  const codeInput = document.getElementById("customCode");
  const expireSelect = document.getElementById("expireDays");
  const button = document.getElementById("createBtn");

  let url = urlInput.value.trim();
  const code = codeInput.value.trim();

  if (!url) {
    return showUrlHint("请先粘贴一个长链接");
  }

  url = normalizeUrlInput(url);
  if (!isValidHttpUrl(url)) {
    return showUrlHint("请输入有效的网址，例如 https://example.com");
  }

  if (code && !/^[0-9A-Za-z_-]{1,16}$/.test(code)) {
    return showCodeHint("限 1–16 位字母、数字、下划线或短横线");
  }

  if (code && RESERVED_CODES.includes(code.toLowerCase())) {
    return showCodeHint("这个短码是系统保留字，请换一个");
  }

  let expireIn = 0;
  if (expireSelect?.value === "custom") {
    // 自定义天数：1–365 的整数，换算成秒（后端上限 365 天）
    const customInput = document.getElementById("customExpireDays");
    const raw = customInput?.value.trim() ?? "";
    const days = Number.parseInt(raw, 10);
    if (!raw || Number.isNaN(days) || days < 1 || days > 365) {
      return showExpireHint("请输入 1–365 之间的整数天数");
    }
    expireIn = days * 86400;
  } else {
    let expireDays = parseInt(expireSelect?.value ?? "0", 10);
    if (Number.isNaN(expireDays)) expireDays = 0;
    expireIn = expireDays === -1 ? -1 : expireDays > 0 ? expireDays * 86400 : 0;
  }

  const body = {
    url,
    custom_code: code,
    expire_in: expireIn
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
      if (errorCode.includes("url") || errorCode.includes("forbidden target")) {
        showUrlHint(message);
      } else if (errorCode.includes("custom") || errorCode === "code is reserved") {
        showCodeHint(message);
      } else {
        showToast(message, "error");
      }
      return;
    }

    urlInput.value = "";
    if (codeInput) codeInput.value = "";
    updateSnapPreview();
    showCreateResult(data);
    showToast("短链已生成。");
    await loadMyLinks();
  } catch (error) {
    if (error && error.status === 401) return;
    showToast("网络请求失败，请检查网络后重试。", "error");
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

  const copyButton = result.querySelector(".ticket-copy");
  if (copyButton) copyButton.focus({ preventScroll: true });

  if (scroll) {
    const reduceMotion = window.matchMedia("(prefers-reduced-motion: reduce)").matches;
    result.scrollIntoView({
      behavior: reduceMotion ? "auto" : "smooth",
      block: "nearest"
    });
  }
}

/* --------------------------------------------------------------------------
   数据概览
   -------------------------------------------------------------------------- */

// loadDashboardData 拉取控制台两块数据：聚合概览（含"最受欢迎"榜）与最近短链。
// 创建/启停/删除后经 LINKS_UPDATED_EVENT 或 loader 回到这里重新拉取。
async function loadDashboardData() {
  try {
    const [overview, recent] = await Promise.all([
      fetchOverview(),
      fetchMyLinks("page=1&page_size=5&sort=newest")
    ]);
    linksState.counts = overview; // {all, active, disabled, expired, clicks, top}
    linksState.links = Array.isArray(recent.links) ? recent.links : [];
    linksState.loaded = true;
    renderOverview();
    renderRecent();
  } catch (error) {
    if (error && error.status === 401) return;
    renderDashboardError();
  }
}

function renderOverview() {
  // 概览数字来自服务端聚合（/links/overview），不再由前端全量计算
  const counts = linksState.counts || {};
  const clicks = Number(counts.clicks) || 0;
  const total = Number(counts.all) || 0;
  const active = Number(counts.active) || 0;
  const average = total ? Math.round(clicks / total) : 0;

  const clicksEl = document.getElementById("overviewClicks");
  const totalEl = document.getElementById("ovTotal");
  const activeEl = document.getElementById("ovActive");
  const avgEl = document.getElementById("ovAvg");
  if (clicksEl) clicksEl.textContent = formatNumber(clicks);
  if (totalEl) totalEl.textContent = formatNumber(total);
  if (activeEl) activeEl.textContent = formatNumber(active);
  if (avgEl) avgEl.textContent = formatNumber(average);

  const container = document.getElementById("topLinks");
  if (!container) return;

  // "最受欢迎"榜由服务端排序返回（overview.top），不依赖当前页数据
  const top = (counts.top || [])
    .filter((link) => (Number(link.click_count) || 0) > 0)
    .slice(0, 3);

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

/* --------------------------------------------------------------------------
   最近创建
   -------------------------------------------------------------------------- */

function renderRecent() {
  const container = document.getElementById("recentList");
  if (!container) return;

  if (!linksState.links.length) {
    container.innerHTML = `<div class="empty-state">
      <div class="empty-mark">${icon("cut")}</div>
      <h3>还没有短链。</h3>
      <p>用上面的表单生成第一条，分享会变得更轻一点。</p>
      <button class="btn btn--ghost btn--sm" type="button" data-focus-create>${icon("plus")}<span>开始创建</span></button>
    </div>`;
    return;
  }

  const recent = linksState.links
    .slice()
    .sort((a, b) => new Date(b.created_at) - new Date(a.created_at))
    .slice(0, 4);

  container.innerHTML = recent.map((link) => linkRowTemplate(link, true)).join("");
}

function renderDashboardError() {
  renderLoadError(document.getElementById("recentList"));
  const clicks = document.getElementById("overviewClicks");
  const totalEl = document.getElementById("ovTotal");
  const activeEl = document.getElementById("ovActive");
  const avgEl = document.getElementById("ovAvg");
  if (clicks) clicks.textContent = "0";
  if (totalEl) totalEl.textContent = "0";
  if (activeEl) activeEl.textContent = "0";
  if (avgEl) avgEl.textContent = "0";
  const top = document.getElementById("topLinks");
  if (top) top.innerHTML = '<p class="overview-empty">数据加载失败。</p>';
}

/* --------------------------------------------------------------------------
   初始化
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
  urlInput?.addEventListener("input", () => {
    clearCreateHints();
    updateSnapPreview();
  });
  codeInput?.addEventListener("input", () => {
    clearCreateHints();
    updateSnapPreview();
  });

  const expireSelect = document.getElementById("expireDays");
  const customExpireInput = document.getElementById("customExpireDays");
  expireSelect?.addEventListener("change", () => {
    if (!customExpireInput) return;
    customExpireInput.hidden = expireSelect.value !== "custom";
    clearHint("expireHint");
    if (!customExpireInput.hidden) customExpireInput.focus();
  });
  customExpireInput?.addEventListener("input", () => clearHint("expireHint"));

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
      "https://bilibili.com/video/BV1GJ411x7h7?share_source=copy_web";
    urlInput.value = sampleUrl;
    if (codeInput) codeInput.value = "snip";
    updateSnapPreview();
    showCreateResult(
      {
        code: "snip",
        short_url: `${siteOrigin()}/snip`,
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

function initShortcuts() {
  // 空状态"开始创建"按钮：滚动已由锚点完成，这里只负责聚焦输入框
  document.addEventListener("click", (event) => {
    if (!event.target.closest("[data-focus-create]")) return;
    event.preventDefault();
    document.getElementById("longUrl")?.focus();
  });
}

function initDashboardPage() {
  const greeting = document.getElementById("greeting");
  if (greeting) greeting.textContent = `${getGreeting()}，${getUsername() || "朋友"}`;

  renderSkeleton(document.getElementById("recentList"), 3, 4);
  initCreateForm();
  initShortcuts();

  document.addEventListener(LINKS_UPDATED_EVENT, (event) => {
    if (event.detail && event.detail.error) {
      renderDashboardError();
      return;
    }
    // 创建/启停/删除后重新拉取：概览数字与最近列表都以服务端为准
    loadDashboardData();
  });

  setLinksLoader(loadDashboardData); // 删除/重试等 links-store 内部操作经此重拉
  loadDashboardData();
}

document.addEventListener("DOMContentLoaded", () => {
  if (!getToken()) {
    window.location.href = DEMO ? "index.html?demo=1" : "index.html";
    return;
  }
  initDashboardPage();
});
