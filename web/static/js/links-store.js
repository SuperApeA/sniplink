// links-store.js — 短链数据层：加载、行模板、骨架屏、删除对话框。
// 控制台与链接库共用；数据变化通过 "links:updated" 事件广播。

const LINKS_UPDATED_EVENT = "links:updated";

const linksState = {
  links: [],
  loaded: false
};

/* --------------------------------------------------------------------------
   数据加载
   -------------------------------------------------------------------------- */

// fetchMyLinks 请求服务端分页列表。query 为已编码的查询串（可为空），
// 服务端完成 status/search/sort 筛选排序后返回当前页 + 总数 + 标签计数。
async function fetchMyLinks(query = "") {
	const response = await apiRequest(`/links/my_links${query ? `?${query}` : ""}`);
	const data = await response.json().catch(() => ({}));
	if (!response.ok) {
		const error = new Error(data.error || "load failed");
		error.status = response.status;
		throw error;
	}
	return data;
}

// fetchOverview 请求聚合概览：标签计数、总点击与"最受欢迎"榜。
async function fetchOverview() {
	const response = await apiRequest("/links/overview");
	const data = await response.json().catch(() => ({}));
	if (!response.ok) {
		const error = new Error(data.error || "load failed");
		error.status = response.status;
		throw error;
	}
	return data;
}

// 页面注册各自的加载器：链接库=分页列表，控制台=概览+最近短链。
// links-store 的既有调用点（删除后重拉、错误态重试、手动刷新）统一走 loadMyLinks，
// 无需感知页面差异。
let linksLoader = null;

function setLinksLoader(fn) {
	linksLoader = fn;
}

function loadMyLinks() {
	if (linksLoader) linksLoader();
}

// totalClicks / activeLinks 已随服务端分页下线：
// 计数口径统一由 /links/overview 与 my_links 的 counts 聚合提供，本地不再全量计算。

/* --------------------------------------------------------------------------
   行模板
   -------------------------------------------------------------------------- */

function linkRowTemplate(link, compact = false) {
  const shortUrl = `${siteOrigin()}/${link.code}`;
  const shortFull = escapeHTML(shortUrl);
  const code = escapeHTML(link.code);
  const url = escapeHTML(link.url);
  // 状态优先级：已过期 > 已禁用 > 有效
  const disabled = isDisabled(link);
  const expired = isExpired(link);
  const status = expired ? "已过期" : disabled ? "已禁用" : "有效";
  const expiry = escapeHTML(expiryLabel(link));
  const created = escapeHTML(formatRelative(link.created_at));
  const clicks = formatNumber(link.click_count);
  const rowClass = ["link-row", compact ? "link-row--compact" : "", disabled ? "link-row--disabled" : ""]
    .filter(Boolean)
    .join(" ");

  return `<article class="${rowClass}" data-code="${code}">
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
    <div class="link-status ${expired ? "is-expired" : disabled ? "is-disabled" : "is-active"}">
      <span class="status-line"><span class="status-dot"></span>${status}</span>
      <span class="status-expiry" title="创建于 ${created}">${expiry}</span>
    </div>
    ${
      compact
        ? ""
        : `<div class="link-actions">
            <button class="toggle-btn ${disabled ? "toggle-btn--on" : "toggle-btn--off"}" type="button" data-toggle="${code}" data-enabled="${disabled ? "true" : "false"}" aria-label="${disabled ? "启用" : "禁用"}短链 ${code}" title="${disabled ? "恢复跳转" : "停用后访问将提示不存在"}">${icon("power")}<span>${disabled ? "启用" : "禁用"}</span></button>
            <button class="icon-btn icon-btn--danger" type="button" data-delete="${code}" aria-label="删除短链 ${code}" title="删除">${icon("trash")}</button>
          </div>`
    }
  </article>`;
}

/* --------------------------------------------------------------------------
   加载态与错误态
   -------------------------------------------------------------------------- */

function renderSkeleton(container, rows = 5, cols = 5) {
  if (!container) return;
  container.innerHTML = Array.from(
    { length: rows },
    () => `<div class="skeleton-row" aria-hidden="true">${Array.from(
      { length: cols },
      (_, index) => `<span class="skeleton-line${index % 2 === 1 ? " skeleton-line--short" : ""}"></span>`
    ).join("")}</div>`
  ).join("");
}

function renderLoadError(container) {
  if (!container) return;
  container.innerHTML = `<div class="empty-state empty-state--quiet">
    <div class="empty-mark">${icon("refresh")}</div>
    <h3>链接加载失败。</h3>
    <p>请检查网络连接，稍后再试。</p>
    <button class="btn btn--ghost btn--sm" type="button" data-retry>${icon("refresh")}<span>重新加载</span></button>
  </div>`;
}

/* --------------------------------------------------------------------------
   启用 / 禁用
   -------------------------------------------------------------------------- */

async function setLinkEnabled(code, enabled) {
  try {
    const response = await apiRequest(`/links/${encodeURIComponent(code)}/enabled`, {
      method: "PATCH",
      body: JSON.stringify({ enabled })
    });
    const data = await response.json().catch(() => ({}));

    if (!response.ok) {
      showToast(translateError(data.error), "error");
      return false;
    }

    // 成功后本地同步状态并广播重绘，避免整表重新拉取
    const link = linksState.links.find((item) => item.code === code);
    if (link) link.enabled = enabled;
    document.dispatchEvent(new CustomEvent(LINKS_UPDATED_EVENT));
    showToast(enabled ? "短链已启用，跳转恢复。" : "短链已禁用，跳转立即失效。");
    return true;
  } catch (error) {
    if (error && error.status === 401) return false;
    showToast("操作失败，请稍后再试。", "error");
    return false;
  }
}

/* --------------------------------------------------------------------------
   删除对话框
   -------------------------------------------------------------------------- */

let pendingDelete = null;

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

// 全局：错误态重试、启停切换
document.addEventListener("click", (event) => {
  const toggleButton = event.target.closest("[data-toggle]");
  if (toggleButton) {
    event.preventDefault();
    setLinkEnabled(toggleButton.dataset.toggle, toggleButton.dataset.enabled === "true");
    return;
  }

  if (event.target.closest("[data-retry]")) {
    event.preventDefault();
    loadMyLinks();
  }
});
