// guest.js — 游客创建临时短链：无需登录，固定 24 小时有效期，随机短码。
// 创建成功页是该链接的唯一管理入口，因此结果票上做强提示。

function setUrlInvalid(message) {
  document.getElementById("urlRow")?.classList.add("is-invalid");
  showHint("longUrlHint", message);
}

function clearUrlInvalid() {
  document.getElementById("urlRow")?.classList.remove("is-invalid");
  clearHint("longUrlHint");
}

async function handleGuestCreate(event) {
  event.preventDefault();
  clearUrlInvalid();

  const urlInput = document.getElementById("longUrl");
  const button = document.getElementById("guestBtn");

  let url = urlInput.value.trim();
  if (!url) return setUrlInvalid("请先粘贴一个长链接");

  url = normalizeUrlInput(url);
  if (!isValidHttpUrl(url)) {
    return setUrlInvalid("请输入有效的网址，例如 https://example.com");
  }

  setButtonLoading(button, true, "生成中…");

  try {
    const response = await apiRequest("/links/guest", {
      method: "POST",
      body: JSON.stringify({ url })
    });
    const data = await response.json().catch(() => ({}));

    if (!response.ok) {
      const errorCode = data.error || "";
      if (errorCode.includes("url") || errorCode.includes("forbidden target")) {
        setUrlInvalid(translateError(errorCode));
      } else {
        showToast(translateError(errorCode), "error");
      }
      return;
    }

    showGuestResult(data);
  } catch (error) {
    if (error && error.status === 401) return;
    showToast("网络请求失败，请检查网络后重试。", "error");
  } finally {
    setButtonLoading(button, false);
  }
}

function showGuestResult(data, { scroll = true } = {}) {
  const result = document.getElementById("guestResult");
  if (!result) return;

  const shortUrl = data.short_url || `${siteOrigin()}/${data.code}`;
  const display = stripProtocol(shortUrl);
  const expiry = data.expires_at ? `有效期至 ${formatDate(data.expires_at)}` : "24 小时有效";

  result.innerHTML = `<div class="ticket-head">
      <span class="ticket-kicker">临时短链已生成</span>
      <span class="ticket-expiry ticket-expiry--danger">${escapeHTML(expiry)}</span>
    </div>
    <div class="ticket-link">
      <a href="${escapeHTML(shortUrl)}" target="_blank" rel="noopener noreferrer" title="${escapeHTML(shortUrl)}">${escapeHTML(display)}</a>
      <button class="icon-btn ticket-copy" type="button" data-copy="${escapeHTML(shortUrl)}" data-copy-icon="true" aria-label="复制短链" title="复制短链">${icon("copy")}</button>
    </div>
    <div class="ticket-actions">
      <button class="btn btn--ghost btn--sm" type="button" data-copy="${escapeHTML(shortUrl)}">${icon("copy")}<span>复制短链</span></button>
      <a class="btn btn--ghost btn--sm" href="${escapeHTML(shortUrl)}" target="_blank" rel="noopener noreferrer">${icon("external")}<span>打开</span></a>
    </div>
    <p class="ticket-warn">${icon("lock")}<span>请立即复制保存：这是该链接的唯一展示机会，<b>24 小时后自动失效</b>，无法找回或在链接库中管理。</span></p>`;

  result.hidden = false;
  result.classList.remove("is-entering");
  void result.offsetWidth;
  result.classList.add("is-entering");

  const copyButton = result.querySelector(".ticket-copy");
  if (copyButton) copyButton.focus({ preventScroll: true });

  if (scroll) {
    const reduceMotion = window.matchMedia("(prefers-reduced-motion: reduce)").matches;
    result.scrollIntoView({ behavior: reduceMotion ? "auto" : "smooth", block: "nearest" });
  }

  // 清空输入，方便连续创建
  const urlInput = document.getElementById("longUrl");
  if (urlInput) urlInput.value = "";
  clearUrlInvalid();
}

function initGuestPage() {
  const form = document.getElementById("guestForm");
  if (!form) return;

  const urlInput = document.getElementById("longUrl");
  form.addEventListener("submit", handleGuestCreate);
  urlInput?.addEventListener("input", clearUrlInvalid);

  document.getElementById("pasteBtn")?.addEventListener("click", async () => {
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
    showGuestResult(
      {
        code: "snip",
        short_url: `${siteOrigin()}/snip`,
        url: "https://bilibili.com/video/BV1GJ411x7h7?share_source=copy_web",
        expires_at: new Date(Date.now() + 24 * 3600 * 1000).toISOString()
      },
      { scroll: false }
    );
  }
}

document.addEventListener("DOMContentLoaded", initGuestPage);
