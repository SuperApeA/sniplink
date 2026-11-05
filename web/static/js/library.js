// library.js — 链接库：服务端分页/筛选/搜索/排序，本地只负责渲染与交互。

const libraryState = {
  search: "",
  filter: "all",
  sort: "newest",
  page: 1,
  pageSize: 10,
  counts: { all: 0, active: 0, disabled: 0, expired: 0 },
  total: 0,
  totalPages: 1
};

/* --------------------------------------------------------------------------
   列表渲染
   -------------------------------------------------------------------------- */

function renderLibrary() {
  const container = document.getElementById("allLinks");
  if (!container) return;

  const ledger = document.getElementById("ledger");
  const foot = document.getElementById("listFoot");
  const counts = linksState.counts || { all: 0, active: 0, disabled: 0, expired: 0 };
  const links = linksState.links;
  const total = linksState.total;

  // 标签计数来自服务端聚合（与搜索关键词无关，与旧版行为一致）
  const countAll = document.getElementById("countAll");
  const countActive = document.getElementById("countActive");
  const countDisabled = document.getElementById("countDisabled");
  const countExpired = document.getElementById("countExpired");
  if (countAll) countAll.textContent = counts.all;
  if (countActive) countActive.textContent = counts.active;
  if (countDisabled) countDisabled.textContent = counts.disabled;
  if (countExpired) countExpired.textContent = counts.expired;

  const subtitle = document.getElementById("librarySubtitle");
  if (subtitle) {
    subtitle.textContent = counts.all
      ? `共 ${counts.all} 条链接，${counts.active} 条有效。`
      : "所有短链、点击与有效期，都在这一页。";
  }

  const countMeta = document.getElementById("libraryCount");
  if (countMeta) countMeta.textContent = counts.all ? `${counts.all} LINKS` : "";

  if (!counts.all) {
    ledger?.classList.add("is-empty");
    container.innerHTML = `<div class="empty-state">
      <div class="empty-mark">${icon("cut")}</div>
      <h3>还没有链接。</h3>
      <p>生成第一条短链，让分享轻一点。</p>
      <a class="btn btn--primary btn--sm" href="dashboard.html#create">${icon("plus")}<span>创建短链</span></a>
    </div>`;
    renderPagination(document.getElementById("pagination"), 0);
    if (foot) foot.innerHTML = "";
    return;
  }

  // 分页条由服务端返回的总页数驱动
  renderPagination(document.getElementById("pagination"), linksState.totalPages);

  if (!links.length) {
    // 页码超出筛选结果（防御性兜底：服务端已钳制，正常不会出现）
    ledger?.classList.add("is-empty");
    container.innerHTML = `<div class="empty-state empty-state--quiet">
      <div class="empty-mark">${icon("search")}</div>
      <h3>没有匹配的链接。</h3>
      <p>换个关键词，或清除筛选后再试。</p>
      <button class="btn btn--ghost btn--sm" type="button" data-clear-filters>清除筛选</button>
    </div>`;
  } else {
    ledger?.classList.remove("is-empty");
    container.innerHTML = links.map((link) => linkRowTemplate(link, false)).join("");
  }

  if (foot) {
    const isFiltered = Boolean(libraryState.search.trim()) || libraryState.filter !== "all";
    const start = (linksState.page - 1) * libraryState.pageSize;
    const end = start + links.length;
    foot.innerHTML = `<span>显示 第 ${start + 1}–${end} 条，共 ${total} 条${isFiltered ? "（已筛选）" : ""}</span>${
      isFiltered
        ? '<button class="text-link" type="button" data-clear-filters>清除筛选</button>'
        : ""
    }`;
  }
}

function renderLibraryError() {
  renderLoadError(document.getElementById("allLinks"));
  const ledger = document.getElementById("ledger");
  ledger?.classList.add("is-empty");
  const foot = document.getElementById("listFoot");
  if (foot) foot.innerHTML = "";
}

/* --------------------------------------------------------------------------
   分页
   -------------------------------------------------------------------------- */

// loadLibraryPage 按当前搜索/筛选/排序/页码请求服务端数据并渲染。
// 筛选、搜索、排序全部在数据库层完成——分页才是真分页。
// 所有会改变结果集的交互（搜索/筛选/排序/翻页/删除）最终都汇聚到这里。
// 请求序号守卫：慢请求晚返回时不允许覆盖新请求的结果。
// 场景：输入 ab（请求1在途）→ 改成 abc（请求2）→ 若请求1后到，列表会显示
// ab 的结果而搜索框是 abc。序号比对让过期响应直接丢弃。
let librarySeq = 0;

async function loadLibraryPage() {
	const seq = ++librarySeq;
	const params = new URLSearchParams({
		status: libraryState.filter,
		sort: libraryState.sort,
		page: String(libraryState.page),
		page_size: String(libraryState.pageSize)
	});
	const search = libraryState.search.trim();
	if (search) params.set("search", search);

	try {
		const data = await fetchMyLinks(params.toString());
		if (seq !== librarySeq) return; // 过期响应：已有更新的请求，丢弃本次结果
		linksState.links = Array.isArray(data.links) ? data.links : [];
		linksState.counts = data.counts || { all: 0, active: 0, disabled: 0, expired: 0 };
		linksState.total = data.total || 0;
		linksState.totalPages = data.total_pages || 1;
		linksState.page = data.page || libraryState.page; // 回显服务端钳制后的页码
		linksState.loaded = true;
		renderLibrary();
	} catch (error) {
		if (error && error.status === 401) return;
		if (seq !== librarySeq) return; // 过期请求的错误同样不覆盖新状态
		renderLibraryError();
	}
}

// pageNumbers 生成分页按钮序列：首页/尾页/当前页±1 常驻，间隔用 "…" 折叠。
function pageNumbers(current, total) {
	if (total <= 7) return Array.from({ length: total }, (_, i) => i + 1);
	const wanted = [...new Set([1, total, current - 1, current, current + 1])].filter(
		(p) => p >= 1 && p <= total
	);
	wanted.sort((a, b) => a - b);

	const out = [];
	let prev = 0;
	for (const p of wanted) {
		if (p - prev > 1) out.push("…");
		out.push(p);
		prev = p;
	}
	return out;
}

// renderPagination 渲染分页条；单页时整体隐藏。
// 点击行为用事件委托绑定（initLibraryPage），这里只负责画。
function renderPagination(container, totalPages) {
	if (!container) return;
	if (totalPages <= 1) {
		container.hidden = true;
		container.innerHTML = "";
		return;
	}
	container.hidden = false;

	const current = libraryState.page;
	const items = pageNumbers(current, totalPages)
		.map((p) =>
			p === "…"
				? '<span class="page-ellipsis" aria-hidden="true">…</span>'
				: `<button class="page-btn${p === current ? " is-current" : ""}" type="button" data-page="${p}" aria-label="第 ${p} 页"${p === current ? ' aria-current="page"' : ""}>${p}</button>`
		)
		.join("");

	container.innerHTML = `
    <button class="page-btn page-btn--nav" type="button" data-page="${current - 1}" aria-label="上一页"${current <= 1 ? " disabled" : ""}>‹</button>
    ${items}
    <button class="page-btn page-btn--nav" type="button" data-page="${current + 1}" aria-label="下一页"${current >= totalPages ? " disabled" : ""}>›</button>`;
}

function changePage(page) {
	if (page === libraryState.page) return;
	libraryState.page = page;
	loadLibraryPage();
	// 翻页后回到列表顶部，避免停留在上一页的滚动位置
	const reduce = window.matchMedia("(prefers-reduced-motion: reduce)").matches;
	document.getElementById("ledger")?.scrollIntoView({
		behavior: reduce ? "auto" : "smooth",
		block: "start"
	});
}

/* --------------------------------------------------------------------------
   工具栏
   -------------------------------------------------------------------------- */

function updateFilterButtons() {
  document.querySelectorAll(".filter-btn").forEach((button) => {
    const isActive = button.dataset.filter === libraryState.filter;
    button.classList.toggle("is-active", isActive);
    button.setAttribute("aria-pressed", String(isActive));
  });
}

function clearFilters() {
  libraryState.search = "";
  libraryState.filter = "all";
  libraryState.sort = "newest";
  libraryState.page = 1;

  const search = document.getElementById("linkSearch");
  const clear = document.getElementById("clearSearch");
  const sort = document.getElementById("linkSort");
  const searchBox = document.getElementById("searchBox");
  if (search) search.value = "";
  if (clear) clear.hidden = true;
  if (searchBox) searchBox.classList.remove("has-value");
  if (sort) sort.value = "newest";

  updateFilterButtons();
  loadLibraryPage();
}

function initLibraryToolbar() {
  const search = document.getElementById("linkSearch");
  const clear = document.getElementById("clearSearch");
  const sort = document.getElementById("linkSort");
  const searchBox = document.getElementById("searchBox");
  const pageSizeSelect = document.getElementById("pageSizeSelect");
  if (!search) return;

  // 每页条数：本地记忆偏好；后端上限 100，非法值回落 10
  const PAGE_SIZES = [10, 20, 50, 100];
  const savedSize = Number(localStorage.getItem("sniplink_page_size"));
  if (PAGE_SIZES.includes(savedSize)) libraryState.pageSize = savedSize;
  if (pageSizeSelect) pageSizeSelect.value = String(libraryState.pageSize);

  pageSizeSelect?.addEventListener("change", () => {
    const size = Number(pageSizeSelect.value);
    if (!PAGE_SIZES.includes(size)) return;
    libraryState.pageSize = size;
    libraryState.page = 1;
    localStorage.setItem("sniplink_page_size", String(size));
    loadLibraryPage();
  });

  search.addEventListener("input", () => {
    libraryState.search = search.value;
    libraryState.page = 1;
    if (clear) clear.hidden = !search.value;
    searchBox?.classList.toggle("has-value", Boolean(search.value));
    // 防抖 300ms：服务端搜索每次都要打一次 DB，键入过程中不逐键请求
    clearTimeout(loadLibraryPage._timer);
    loadLibraryPage._timer = setTimeout(loadLibraryPage, 300);
  });

  clear?.addEventListener("click", () => {
    search.value = "";
    libraryState.search = "";
    libraryState.page = 1;
    if (clear) clear.hidden = true;
    searchBox?.classList.remove("has-value");
    search.focus();
    loadLibraryPage();
  });

  document.querySelectorAll(".filter-btn").forEach((button) => {
    button.addEventListener("click", () => {
      libraryState.filter = button.dataset.filter;
      libraryState.page = 1;
      updateFilterButtons();
      loadLibraryPage();
    });
  });

  sort?.addEventListener("change", () => {
    libraryState.sort = sort.value;
    libraryState.page = 1;
    loadLibraryPage();
  });

  document.getElementById("refreshBtn")?.addEventListener("click", () => {
    renderSkeleton(document.getElementById("allLinks"), 5, 5);
    loadLibraryPage();
  });

  document.addEventListener("keydown", (event) => {
    const tag = document.activeElement?.tagName;
    if (
      event.key === "/" &&
      tag !== "INPUT" &&
      tag !== "TEXTAREA" &&
      tag !== "SELECT" &&
      !document.querySelector("dialog[open]")
    ) {
      event.preventDefault();
      search.focus();
    }
  });

  document.addEventListener("click", (event) => {
    if (!event.target.closest("[data-clear-filters]")) return;
    event.preventDefault();
    clearFilters();
  });

  updateFilterButtons();
  initDeleteDialog();
}

/* --------------------------------------------------------------------------
   初始化
   -------------------------------------------------------------------------- */

function initLibraryPage() {
  renderSkeleton(document.getElementById("allLinks"), 5, 5);
  initLibraryToolbar();
  setLinksLoader(loadLibraryPage); // 删除/重试等 links-store 内部操作经此重拉当前页

  document.addEventListener(LINKS_UPDATED_EVENT, (event) => {
    if (event.detail && event.detail.error) {
      renderLibraryError();
      return;
    }
    // 启停等本地状态变更：直接用 linksState 重渲染，不重新请求
    renderLibrary();
  });

  // 分页点击：事件委托绑定一次，renderPagination 重绘 innerHTML 不影响监听
  document.getElementById("pagination")?.addEventListener("click", (event) => {
    const button = event.target.closest("[data-page]");
    if (!button || button.disabled) return;
    changePage(Number(button.dataset.page));
  });

  loadLibraryPage();
}

document.addEventListener("DOMContentLoaded", () => {
  if (!getToken()) {
    window.location.href = DEMO ? "index.html?demo=1" : "index.html";
    return;
  }
  initLibraryPage();
});
