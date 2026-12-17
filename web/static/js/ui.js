// ui.js — 本地存储、图标、格式化、反馈与共享外壳。

const TOKEN_KEY = "snip_token";
const USER_KEY = "snip_username";

function getToken() {
  if (DEMO && document.body.dataset.page !== "auth") return "demo-token";
  return localStorage.getItem(TOKEN_KEY);
}

function getUsername() {
  if (DEMO && document.body.dataset.page !== "auth") return "Aaj";
  return localStorage.getItem(USER_KEY) || "";
}

function setAuth(token, username) {
  localStorage.setItem(TOKEN_KEY, token);
  localStorage.setItem(USER_KEY, username);
}

function clearAuth() {
  localStorage.removeItem(TOKEN_KEY);
  localStorage.removeItem(USER_KEY);
}

function logout() {
  clearAuth();
  window.location.href = DEMO ? "index.html?demo=1" : "index.html";
}

/* --------------------------------------------------------------------------
   图标 — 统一 1.6 描边，一套视觉语言。
   -------------------------------------------------------------------------- */

const ICON_PATHS = {
  copy: '<rect x="8" y="8" width="11" height="11" rx="1.5"/><path d="M16 8V5.5A1.5 1.5 0 0 0 14.5 4h-9A1.5 1.5 0 0 0 4 5.5v9A1.5 1.5 0 0 0 5.5 16H8"/>',
  check: '<path d="m5 12 4.2 4.2L19 6.5"/>',
  external:
    '<path d="M14 4h6v6"/><path d="M20 4 11 13"/><path d="M18 14v4.5A1.5 1.5 0 0 1 16.5 20h-11A1.5 1.5 0 0 1 4 18.5v-11A1.5 1.5 0 0 1 5.5 6H10"/>',
  trash:
    '<path d="M4 7h16"/><path d="M9 7V4.5h6V7"/><path d="m6 7 1 13h10l1-13"/><path d="M10 11v5M14 11v5"/>',
  search: '<circle cx="11" cy="11" r="6.5"/><path d="m16 16 4 4"/>',
  eye: '<path d="M2.5 12S6 5.5 12 5.5 21.5 12 21.5 12 18 18.5 12 18.5 2.5 12 2.5 12Z"/><circle cx="12" cy="12" r="3"/>',
  eyeOff:
    '<path d="M3 3l18 18"/><path d="M10.6 5.8A9.7 9.7 0 0 1 12 5.7c6 0 9.5 6.3 9.5 6.3a17.8 17.8 0 0 1-3.1 4.1"/><path d="M6.2 6.2A17.5 17.5 0 0 0 2.5 12S6 18.3 12 18.3c1.2 0 2.3-.2 3.3-.6"/><path d="M9.9 9.9a3 3 0 0 0 4.2 4.2"/>',
  chevron: '<path d="m6 9 6 6 6-6"/>',
  link: '<path d="M10.6 13.4a4.1 4.1 0 0 0 5.8 0l2.2-2.2a4.1 4.1 0 0 0-5.8-5.8l-1.2 1.2"/><path d="M13.4 10.6a4.1 4.1 0 0 0-5.8 0l-2.2 2.2a4.1 4.1 0 0 0 5.8 5.8l1.2-1.2"/>',
  cut: '<circle cx="6" cy="6" r="2.4"/><circle cx="6" cy="18" r="2.4"/><path d="m8.1 7.3 11.9 9.4M8.1 16.7 20 7.3"/>',
  close: '<path d="m6 6 12 12M18 6 6 18"/>',
  logout: '<path d="M10 5H5.5A1.5 1.5 0 0 0 4 6.5v11A1.5 1.5 0 0 0 5.5 19H10"/><path d="m14 8 4 4-4 4"/><path d="M9 12h9"/>',
  arrow: '<path d="M5 12h14"/><path d="m13 6 6 6-6 6"/>',
  lock: '<rect x="5" y="10" width="14" height="10" rx="1.5"/><path d="M8 10V7.5a4 4 0 0 1 8 0V10"/>',
  plus: '<path d="M12 5v14M5 12h14"/>',
  refresh: '<path d="M20 11a8 8 0 0 0-14-4L4 9"/><path d="M4 4v5h5"/><path d="M4 13a8 8 0 0 0 14 4l2-2"/><path d="M20 20v-5h-5"/>',
  power: '<path d="M12 3v8"/><path d="M6.2 6.6a8 8 0 1 0 11.6 0"/>'
};

function icon(name, className = "") {
  return `<svg class="icon ${className}" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true" focusable="false">${ICON_PATHS[name] || ""}</svg>`;
}

/* --------------------------------------------------------------------------
   格式化工具
   -------------------------------------------------------------------------- */

function escapeHTML(value) {
  return String(value ?? "").replace(/[&<>"']/g, (character) => {
    switch (character) {
      case "&":
        return "&" + "amp;";
      case "<":
        return "&" + "lt;";
      case ">":
        return "&" + "gt;";
      case '"':
        return "&" + "quot;";
      case "'":
        return "&" + "#39;";
      default:
        return character;
    }
  });
}

function formatNumber(value) {
  return new Intl.NumberFormat("zh-CN").format(Number(value) || 0);
}

function formatDate(value) {
  if (!value) return "";
  const date = new Date(value);
  if (Number.isNaN(date.getTime())) return "";
  const now = new Date();
  const options = { month: "long", day: "numeric" };
  if (date.getFullYear() !== now.getFullYear()) options.year = "numeric";
  return new Intl.DateTimeFormat("zh-CN", options).format(date);
}

function formatRelative(value) {
  const date = new Date(value);
  if (Number.isNaN(date.getTime())) return "";
  const diff = Date.now() - date.getTime();
  if (diff < 60 * 1000) return "刚刚";
  if (diff < 60 * 60 * 1000) return `${Math.floor(diff / (60 * 1000))} 分钟前`;
  if (diff < 24 * 60 * 60 * 1000) return `${Math.floor(diff / (60 * 60 * 1000))} 小时前`;
  if (diff < 7 * 24 * 60 * 60 * 1000) return `${Math.floor(diff / (24 * 60 * 60 * 1000))} 天前`;
  return formatDate(value);
}

function isExpired(link) {
  return Boolean(link.expires_at) && new Date(link.expires_at).getTime() <= Date.now();
}

function isDisabled(link) {
  return link.enabled === false;
}

function normalizeUrlInput(value) {
  if (!value) return "";
  if (/^[a-zA-Z][a-zA-Z\d+.-]*:/.test(value)) return value;
  return `https://${value}`;
}

function isValidHttpUrl(value) {
  try {
    const url = new URL(value);
    if (url.protocol !== "http:" && url.protocol !== "https:") return false;
    if (!url.host) return false;
    // 拒绝单标签主机名（如 https://abc）：URL 规范允许解析，但公网不可访问，
    // 会被用来生成"看起来合法"的垃圾短链。有效的目标只有三种：
    // 带点的域名、localhost（本地调试）、含冒号的 IPv6 字面量。
    const host = url.hostname;
    if (host !== "localhost" && !host.includes(".") && !host.includes(":")) return false;
    return true;
  } catch {
    return false;
  }
}

function expiryLabel(link) {
  if (!link.expires_at) return "永久有效";
  if (isExpired(link)) return `${formatDate(link.expires_at)}过期`;
  const days = Math.ceil((new Date(link.expires_at).getTime() - Date.now()) / 86400000);
  if (days <= 1) return "今天到期";
  if (days <= 3) return `${days} 天后到期`;
  return `${formatDate(link.expires_at)}到期`;
}

function prettyUrl(value) {
  try {
    const url = new URL(value);
    const host = url.host.replace(/^www\./, "");
    const path = url.pathname === "/" ? "" : url.pathname;
    return `${host}${path}${url.search}`;
  } catch {
    return value;
  }
}

function stripProtocol(value) {
  return String(value || "").replace(/^https?:\/\//i, "");
}

function siteHost() {
  // 直接取当前访问域名：演示与生产表现一致，短链展示永远跟着真实域名走
  return window.location.host;
}

function siteOrigin() {
  return window.location.origin;
}

function getGreeting() {
  const hour = new Date().getHours();
  if (hour < 6) return "夜深了";
  if (hour < 11) return "早上好";
  if (hour < 14) return "中午好";
  if (hour < 18) return "下午好";
  return "晚上好";
}

function formatToday() {
  const now = new Date();
  const date = new Intl.DateTimeFormat("zh-CN", {
    year: "numeric",
    month: "long",
    day: "numeric"
  }).format(now);
  const weekday = new Intl.DateTimeFormat("zh-CN", { weekday: "short" }).format(now);
  return `${date} · ${weekday}`;
}

/* --------------------------------------------------------------------------
   反馈
   -------------------------------------------------------------------------- */

let toastTimer;

function showToast(message, type = "success") {
  const toast = document.getElementById("toast");
  if (!toast) return;
  toast.textContent = message;
  toast.dataset.type = type;
  toast.classList.add("is-visible");
  window.clearTimeout(toastTimer);
  toastTimer = window.setTimeout(() => {
    toast.classList.remove("is-visible");
  }, 3200);
}

function showHint(hintId, message) {
  const hint = document.getElementById(hintId);
  if (!hint) return;
  hint.textContent = message;
  hint.classList.add("is-visible");
  const input = hint.dataset.for ? document.getElementById(hint.dataset.for) : null;
  if (input) {
    input.setAttribute("aria-invalid", "true");
    input.focus({ preventScroll: false });
  }
}

function clearHint(hintId) {
  const hint = document.getElementById(hintId);
  if (!hint) return;
  hint.textContent = "";
  hint.classList.remove("is-visible");
  const input = hint.dataset.for ? document.getElementById(hint.dataset.for) : null;
  if (input) input.removeAttribute("aria-invalid");
}

function clearAllHints() {
  document.querySelectorAll(".field-hint").forEach((hint) => {
    hint.textContent = "";
    hint.classList.remove("is-visible");
  });
  document.querySelectorAll("[aria-invalid]").forEach((input) => {
    input.removeAttribute("aria-invalid");
  });
  document.querySelectorAll(".url-row.is-invalid, .code-field.is-invalid").forEach((el) => {
    el.classList.remove("is-invalid");
  });
}

function setButtonLoading(button, loading, loadingText = "处理中…") {
  if (!button) return;
  if (loading) {
    button.dataset.idleHtml = button.innerHTML;
    button.classList.add("is-loading");
    button.disabled = true;
    button.innerHTML = `<span class="spinner" aria-hidden="true"></span><span>${escapeHTML(loadingText)}</span>`;
    return;
  }
  button.classList.remove("is-loading");
  button.disabled = false;
  if (button.dataset.idleHtml) button.innerHTML = button.dataset.idleHtml;
}

async function copyText(text, button) {
  try {
    await navigator.clipboard.writeText(text);
  } catch {
    const textarea = document.createElement("textarea");
    textarea.value = text;
    textarea.setAttribute("readonly", "");
    textarea.style.position = "fixed";
    textarea.style.opacity = "0";
    document.body.appendChild(textarea);
    textarea.select();
    try {
      document.execCommand("copy");
    } catch {
      showToast("复制失败，请手动选择链接。", "error");
      textarea.remove();
      return;
    }
    textarea.remove();
  }

  if (!button) {
    showToast("短链已复制。");
    return;
  }

  if (!button.dataset.originalHtml) {
    button.dataset.originalHtml = button.innerHTML;
  }
  const iconOnly = button.dataset.copyIcon === "true";
  button.innerHTML = iconOnly
    ? icon("check")
    : `${icon("check")}<span>已复制</span>`;
  button.classList.add("is-copied");
  window.clearTimeout(button._copyTimer);
  button._copyTimer = window.setTimeout(() => {
    button.innerHTML = button.dataset.originalHtml;
    button.classList.remove("is-copied");
  }, 1700);
}

/* --------------------------------------------------------------------------
   共享外壳
   -------------------------------------------------------------------------- */

function initUserMenu() {
  const trigger = document.getElementById("userTrigger");
  const menu = document.getElementById("userDropdown");
  if (!trigger || !menu) return;

  const closeMenu = () => {
    menu.hidden = true;
    trigger.setAttribute("aria-expanded", "false");
    trigger.closest(".user-menu")?.classList.remove("is-open");
  };

  trigger.addEventListener("click", () => {
    const open = menu.hidden;
    menu.hidden = !open;
    trigger.setAttribute("aria-expanded", String(open));
    trigger.closest(".user-menu")?.classList.toggle("is-open", open);
  });

  document.addEventListener("click", (event) => {
    if (!event.target.closest(".user-menu")) closeMenu();
  });

  document.addEventListener("keydown", (event) => {
    if (event.key === "Escape") closeMenu();
  });

  document.getElementById("logoutBtn")?.addEventListener("click", logout);
}

function initGlobalUI() {
  const username = getUsername();
  const display = document.getElementById("displayUsername");
  const dropdownName = document.getElementById("dropdownUsername");
  const avatar = document.getElementById("avatar");

  if (username) {
    if (display) display.textContent = username;
    if (dropdownName) dropdownName.textContent = username;
    if (avatar) avatar.textContent = Array.from(username)[0].toUpperCase();
  }

  const today = document.getElementById("today");
  if (today) today.textContent = formatToday();

  // 首页剪断动画：短链域名跟随当前访问地址（本地/线上自动适配）
  const snapHost = document.getElementById("snapHost");
  if (snapHost) snapHost.textContent = window.location.host || "localhost";

  initUserMenu();

  document.addEventListener("click", (event) => {
    const copyButton = event.target.closest("[data-copy]");
    if (!copyButton) return;
    event.preventDefault();
    copyText(copyButton.dataset.copy, copyButton);
  });
}

document.addEventListener("DOMContentLoaded", initGlobalUI);
