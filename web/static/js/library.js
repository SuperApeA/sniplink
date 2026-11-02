// library.js — 链接库：搜索、筛选、排序与删除。

const libraryState = {
  search: "",
  filter: "all",
  sort: "newest"
};

/* --------------------------------------------------------------------------
   列表渲染
   -------------------------------------------------------------------------- */

function renderLibrary() {
  const container = document.getElementById("allLinks");
  if (!container) return;

  const all = linksState.links;
  const active = activeLinks();
  const disabled = all.filter(isDisabled);
  const expired = all.filter(isExpired);
  const ledger = document.getElementById("ledger");
  const foot = document.getElementById("listFoot");

  const countAll = document.getElementById("countAll");
  const countActive = document.getElementById("countActive");
  const countDisabled = document.getElementById("countDisabled");
  const countExpired = document.getElementById("countExpired");
  if (countAll) countAll.textContent = all.length;
  if (countActive) countActive.textContent = active.length;
  if (countDisabled) countDisabled.textContent = disabled.length;
  if (countExpired) countExpired.textContent = expired.length;

  const subtitle = document.getElementById("librarySubtitle");
  if (subtitle) {
    subtitle.textContent = all.length
      ? `共 ${all.length} 条链接，${active.length} 条有效。`
      : "所有短链、点击与有效期，都在这一页。";
  }

  const countMeta = document.getElementById("libraryCount");
  if (countMeta) countMeta.textContent = all.length ? `${all.length} LINKS` : "";

  if (!all.length) {
    ledger?.classList.add("is-empty");
    container.innerHTML = `<div class="empty-state">
      <div class="empty-mark">${icon("cut")}</div>
      <h3>还没有链接。</h3>
      <p>生成第一条短链，让分享轻一点。</p>
      <a class="btn btn--primary btn--sm" href="dashboard.html#create">${icon("plus")}<span>创建短链</span></a>
    </div>`;
    if (foot) foot.innerHTML = "";
    return;
  }

  const query = libraryState.search.trim().toLowerCase();
  let filtered = all.slice();

  if (libraryState.filter === "active") filtered = filtered.filter((link) => !isExpired(link) && !isDisabled(link));
  if (libraryState.filter === "disabled") filtered = filtered.filter(isDisabled);
  if (libraryState.filter === "expired") filtered = filtered.filter(isExpired);
  if (query) {
    filtered = filtered.filter(
      (link) =>
        link.code.toLowerCase().includes(query) ||
        link.url.toLowerCase().includes(query)
    );
  }

  if (libraryState.sort === "clicks") {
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
      <button class="btn btn--ghost btn--sm" type="button" data-clear-filters>清除筛选</button>
    </div>`;
  } else {
    ledger?.classList.remove("is-empty");
    container.innerHTML = filtered.map((link) => linkRowTemplate(link, false)).join("");
  }

  if (foot) {
    const isFiltered = Boolean(query) || libraryState.filter !== "all";
    foot.innerHTML = `<span>显示 ${filtered.length} 条链接${isFiltered ? "（已筛选）" : ""}</span>${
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

  const search = document.getElementById("linkSearch");
  const clear = document.getElementById("clearSearch");
  const sort = document.getElementById("linkSort");
  const searchBox = document.getElementById("searchBox");
  if (search) search.value = "";
  if (clear) clear.hidden = true;
  if (searchBox) searchBox.classList.remove("has-value");
  if (sort) sort.value = "newest";

  updateFilterButtons();
  renderLibrary();
}

function initLibraryToolbar() {
  const search = document.getElementById("linkSearch");
  const clear = document.getElementById("clearSearch");
  const sort = document.getElementById("linkSort");
  const searchBox = document.getElementById("searchBox");
  if (!search) return;

  search.addEventListener("input", () => {
    libraryState.search = search.value;
    if (clear) clear.hidden = !search.value;
    searchBox?.classList.toggle("has-value", Boolean(search.value));
    renderLibrary();
  });

  clear?.addEventListener("click", () => {
    search.value = "";
    libraryState.search = "";
    if (clear) clear.hidden = true;
    searchBox?.classList.remove("has-value");
    search.focus();
    renderLibrary();
  });

  document.querySelectorAll(".filter-btn").forEach((button) => {
    button.addEventListener("click", () => {
      libraryState.filter = button.dataset.filter;
      updateFilterButtons();
      renderLibrary();
    });
  });

  sort?.addEventListener("change", () => {
    libraryState.sort = sort.value;
    renderLibrary();
  });

  document.getElementById("refreshBtn")?.addEventListener("click", () => {
    renderSkeleton(document.getElementById("allLinks"), 5, 5);
    loadMyLinks();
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

  document.addEventListener(LINKS_UPDATED_EVENT, (event) => {
    if (event.detail && event.detail.error) {
      renderLibraryError();
      return;
    }
    renderLibrary();
  });

  loadMyLinks();
}

document.addEventListener("DOMContentLoaded", () => {
  if (!getToken()) {
    window.location.href = DEMO ? "index.html?demo=1" : "index.html";
    return;
  }
  initLibraryPage();
});
