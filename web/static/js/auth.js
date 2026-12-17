// auth.js — 登录、注册与表单小状态。
//
// 注册走"邮箱验证码"两阶段：先 POST /auth/email/code 发码，再带 code 调 /register。
// 登录只用一个标识符字段，用户名或邮箱都行（后端按 identifier 统一查找）。

let authMode = "login";
let codeTimer = null; // 发码倒计时句柄
let codeCooldown = 0; // 剩余秒数
let emailDomains = []; // 服务端下发的允许注册的邮箱后缀
let emailPickerActive = false; // 是否已切换为"前缀 + @ + 后缀"输入模式

const CODE_COOLDOWN_SECONDS = 60;

function updateAuthButton() {
  const button = document.getElementById("authBtn");
  if (!button) return;
  button.classList.remove("is-loading");
  button.disabled = false;
  button.textContent = authMode === "register" ? "创建账号" : "登录";
}

function setAuthMode(mode, { focus = false } = {}) {
  authMode = mode === "register" ? "register" : "login";
  const isRegister = authMode === "register";

  document.querySelectorAll(".auth-tab").forEach((tab) => {
    const active = tab.dataset.authMode === authMode;
    tab.classList.toggle("is-active", active);
    tab.setAttribute("aria-pressed", String(active));
  });

  const heading = document.getElementById("authHeading");
  if (heading) heading.textContent = isRegister ? "创建账号。" : "欢迎回来。";

  const copy = document.getElementById("authCopy");
  if (copy) {
    copy.textContent = isRegister
      ? "用一个账号，管理你分享出去的每一条链接。"
      : "登录后继续管理你的短链。";
  }

  const switchText = document.getElementById("authSwitchText");
  const switchButton = document.getElementById("authSwitchBtn");
  if (switchText) switchText.textContent = isRegister ? "已经有账号？" : "还没有账号？";
  if (switchButton) {
    switchButton.textContent = isRegister ? "去登录" : "创建一个";
    switchButton.dataset.authMode = isRegister ? "login" : "register";
  }

  // 邮箱与验证码两组字段只在注册时出现；切回登录时清空，
  // 避免残留值被误带进下一次提交。
  const emailField = document.getElementById("emailField");
  const codeField = document.getElementById("codeField");
  if (emailField) emailField.hidden = !isRegister;
  if (codeField) codeField.hidden = !isRegister;

  // "忘记密码"只在登录态下有意义：注册流程里出现会让人以为注册失败要重置。
  const forgotEntry = document.getElementById("forgotEntry");
  if (forgotEntry) forgotEntry.hidden = isRegister;

  if (!isRegister) {
    const emailInput = document.getElementById("email");
    if (emailInput) emailInput.value = "";
    const localInput = document.getElementById("emailLocal");
    if (localInput) localInput.value = "";
    const codeInput = document.getElementById("code");
    if (codeInput) codeInput.value = "";
  }

  // 登录时用户名输入框兼作"用户名或邮箱"，标签与占位同步换说法。
  const label = document.getElementById("identifierLabel");
  const usernameInput = document.getElementById("username");
  if (label) label.textContent = isRegister ? "用户名" : "用户名或邮箱";
  if (usernameInput) {
    usernameInput.autocomplete = "username";
    usernameInput.placeholder = isRegister ? "3–20 位字符" : "用户名或邮箱";
  }

  const password = document.getElementById("password");
  if (password) {
    password.value = "";
    password.type = "password";
    password.setAttribute("autocomplete", isRegister ? "new-password" : "current-password");
  }

  const toggle = document.getElementById("passwordToggle");
  if (toggle) {
    toggle.innerHTML = icon("eye");
    toggle.setAttribute("aria-label", "显示密码");
    toggle.setAttribute("aria-pressed", "false");
  }

  // 切回登录时重置发码按钮，避免倒计时状态带到另一种模式。
  if (!isRegister) resetSendCodeButton();

  updateAuthButton();
  clearAllHints();

  if (focus) {
    (isRegister ? document.getElementById("email") : document.getElementById("username"))?.focus();
  }
}

function setAuthBusy(busy) {
  const button = document.getElementById("authBtn");
  if (!button) return;
  button.disabled = busy;
  button.classList.toggle("is-loading", busy);
  if (busy) {
    button.innerHTML = `<span class="spinner" aria-hidden="true"></span><span>${
      authMode === "register" ? "创建中…" : "登录中…"
    }</span>`;
  } else {
    updateAuthButton();
  }
}

/* --------------------------------------------------------------------------
   发验证码
   -------------------------------------------------------------------------- */

function isValidEmail(value) {
  // 前端只做粗筛，真正的格式校验在服务端（net/mail）。这里拦掉明显错输，
  // 避免为一次必然失败的请求占用发码配额。
  return /^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(value) && value.length <= 254;
}

// isEmailDomainAllowed 判断邮箱后缀是否在服务端下发的白名单内。
//
// 这一层只是即时反馈，不是防线：下拉选项本来就来自白名单，正常情况下选不出
// 名单外的地址，但 F12 改 DOM 可以塞进任意值。真正的拦截必须由服务端完成
// （返回 400 email domain not allowed），否则改前端就能绕过。
// 白名单为空表示服务端没配置限制，此时一律放行。
function isEmailDomainAllowed(email) {
  if (!emailDomains.length) return true;
  const at = email.lastIndexOf("@");
  if (at < 0) return false;
  return emailDomains.includes(email.slice(at + 1).toLowerCase());
}

// 邮箱不在白名单内时的统一提示，两处取值路径共用一个文案。
const DOMAIN_NOT_ALLOWED_HINT = "该邮箱后缀暂不支持注册";

/* --------------------------------------------------------------------------
   邮箱后缀选择
   -------------------------------------------------------------------------- */

// loadEmailDomains 向服务端要允许注册的邮箱后缀。
//
// 为什么要请求而不是写死：白名单在 config.yaml 里，改动不需要发版；
// 前端硬编码一份必然与后端漂移，最后变成"下拉里能选、提交却被拒"。
// 拿不到就退回完整邮箱输入框——注册不该因为这个附加接口失败而不可用。
async function loadEmailDomains() {
  if (!document.getElementById("emailField")) return;
  try {
    const response = await apiRequest("/auth/email/domains");
    if (!response.ok) return;
    const data = await response.json().catch(() => ({}));
    const domains = Array.isArray(data.domains) ? data.domains.filter(Boolean) : [];
    if (domains.length === 0) return; // 未配置白名单：保持完整输入
    emailDomains = domains;
    renderEmailPicker();
  } catch {
    // 网络异常同样退回完整输入，不向用户暴露错误
  }
}

// renderEmailPicker 把邮箱输入切成"前缀 + @ + 后缀下拉"。
function renderEmailPicker() {
  const select = document.getElementById("emailDomain");
  const picker = document.getElementById("emailPicker");
  const full = document.getElementById("email");
  if (!select || !picker || !full) return;

  // 选项只写域名，不写 "@域名"——左侧已有 @ 分隔符，再加一个会显示成 "@ @qq.com"
  select.innerHTML = emailDomains
    .map((domain) => `<option value="${escapeHTML(domain)}">${escapeHTML(domain)}</option>`)
    .join("");

  full.hidden = true;
  picker.hidden = false;
  emailPickerActive = true;

  // 提示条原本聚焦 #email，切换后指向可见的前缀输入框
  const hint = document.getElementById("emailHint");
  if (hint) hint.dataset.for = "emailLocal";
}

// readEmail 按当前输入模式取完整邮箱；返回 { value } 或 { error }。
function readEmail() {
  if (!emailPickerActive) {
    const value = (document.getElementById("email")?.value || "").trim();
    if (!value) return { error: "请先填写邮箱" };
    if (!isValidEmail(value)) return { error: "邮箱格式不正确" };
    // 正常情况下不会走到这里（有白名单就用下拉），但如果加载白名单的请求失败、
    // 页面退回完整输入框，这一层仍能挡住明显不支持的域名。
    if (!isEmailDomainAllowed(value)) return { error: DOMAIN_NOT_ALLOWED_HINT };
    return { value };
  }

  const local = (document.getElementById("emailLocal")?.value || "").trim();
  if (!local) return { error: "请填写邮箱前缀" };
  // 前缀里带 @ 会拼出两个 @，服务端必然拒绝，这里提前拦掉
  if (local.includes("@")) return { error: "邮箱前缀不能包含 @" };
  const domain = document.getElementById("emailDomain")?.value || "";
  if (!domain) return { error: "请选择邮箱后缀" };
  // 下拉选项来自白名单，但 F12 可以往 DOM 里塞任意 option，所以仍要复核
  if (!isEmailDomainAllowed(`x@${domain}`)) return { error: DOMAIN_NOT_ALLOWED_HINT };
  return { value: `${local}@${domain}` };
}

function resetSendCodeButton() {
  window.clearInterval(codeTimer);
  codeTimer = null;
  codeCooldown = 0;
  const button = document.getElementById("sendCodeBtn");
  if (!button) return;
  button.disabled = false;
  button.classList.remove("is-loading");
  button.textContent = "发送验证码";
}

function startCodeCooldown(seconds) {
  const button = document.getElementById("sendCodeBtn");
  if (!button) return;
  codeCooldown = seconds;
  button.disabled = true;
  button.textContent = `${codeCooldown} 秒后重发`;

  window.clearInterval(codeTimer);
  codeTimer = window.setInterval(() => {
    codeCooldown -= 1;
    if (codeCooldown <= 0) {
      resetSendCodeButton();
      return;
    }
    button.textContent = `${codeCooldown} 秒后重发`;
  }, 1000);
}

async function handleSendCode() {
  if (codeCooldown > 0) return;

  const emailResult = readEmail();
  if (emailResult.error) return showHint("emailHint", emailResult.error);
  const email = emailResult.value;

  const button = document.getElementById("sendCodeBtn");
  button.disabled = true;
  button.classList.add("is-loading");
  button.innerHTML = `<span class="spinner" aria-hidden="true"></span>`;

  try {
    const response = await apiRequest("/auth/email/code", {
      method: "POST",
      body: JSON.stringify({ email })
    });
    const data = await response.json().catch(() => ({}));

    button.classList.remove("is-loading");

    if (response.ok) {
      showToast("验证码已发送，请查看邮箱。");
      startCodeCooldown(CODE_COOLDOWN_SECONDS);
      document.getElementById("code")?.focus();
      return;
    }

    button.disabled = false;
    button.textContent = "发送验证码";

    const message = translateError(data.error);
    if (data.error === "email already exists") {
      // 邮箱已被注册是高信息量错误，直接标在邮箱字段上。
      showHint("emailHint", message);
    } else {
      showToast(message, "error");
    }
  } catch {
    button.classList.remove("is-loading");
    button.disabled = false;
    button.textContent = "发送验证码";
    showToast("网络请求失败，请检查网络后重试。", "error");
  }
}

/* --------------------------------------------------------------------------
   提交登录/注册
   -------------------------------------------------------------------------- */

async function handleAuth(event) {
  event.preventDefault();
  clearAllHints();

  const isRegister = authMode === "register";
  const identifierInput = document.getElementById("username");
  const passwordInput = document.getElementById("password");
  const identifier = identifierInput.value.trim();
  const password = passwordInput.value;

  if (!identifier) return showHint("usernameHint", isRegister ? "请输入用户名" : "请输入用户名或邮箱");
  if (isRegister && (identifier.length < 3 || identifier.length > 20)) {
    return showHint("usernameHint", "用户名需要 3–20 位字符");
  }
  if (isRegister && identifier.includes("@")) {
    return showHint("usernameHint", "用户名不能包含 @，请改用其他字符");
  }
  if (!password) return showHint("passwordHint", "请输入密码");
  if (password.length < 6) return showHint("passwordHint", "密码至少需要 6 位");

  let email = "";
  let code = "";
  if (isRegister) {
    const emailResult = readEmail();
    if (emailResult.error) return showHint("emailHint", emailResult.error);
    email = emailResult.value;
    code = document.getElementById("code").value.trim();
    if (!code) return showHint("codeHint", "请输入邮箱验证码");
    if (!/^\d{6}$/.test(code)) return showHint("codeHint", "验证码是 6 位数字");
  }

  setAuthBusy(true);

  try {
    const endpoint = isRegister ? "/register" : "/login";
    const payload = isRegister
      ? { username: identifier, email, password, code }
      : { identifier, password };

    const response = await apiRequest(endpoint, {
      method: "POST",
      body: JSON.stringify(payload)
    });
    const data = await response.json().catch(() => ({}));

    if (response.ok) {
      if (isRegister) {
        showToast("账号已创建，请登录。");
        setAuthMode("login", { focus: true });
        return;
      }

      // 优先用后端返回的真实用户名：用邮箱登录时，顶栏不该显示整串邮箱。
      setAuth(data.token, data.username || identifier);
      showToast("登录成功，正在进入控制台。");
      window.setTimeout(() => {
        window.location.href = DEMO ? "dashboard.html?demo=1" : "dashboard.html";
      }, 420);
      return;
    }

    const message = translateError(data.error);
    switch (data.error) {
      case "username already exists":
        showHint("usernameHint", message);
        break;
      case "email already exists":
        showHint("emailHint", message);
        break;
      case "invalid email":
        showHint("emailHint", message);
        break;
      case "invalid or expired email code":
        showHint("codeHint", message);
        break;
      case "invalid username or password":
        showHint("passwordHint", message);
        break;
      default:
        showToast(message, "error");
    }
  } catch {
    // 凭证错误已在上方按响应处理；能走到这里只剩网络异常。
    showToast("网络请求失败，请检查网络后重试。", "error");
  } finally {
    setAuthBusy(false);
  }
}

function initAuthPage() {
  const form = document.getElementById("authForm");
  if (!form) return;

  if (getToken()) {
    window.location.href = DEMO ? "dashboard.html?demo=1" : "dashboard.html";
    return;
  }

  setAuthMode("login");
  form.addEventListener("submit", handleAuth);

  document.querySelectorAll("[data-auth-mode]").forEach((button) => {
    button.addEventListener("click", () => {
      setAuthMode(button.dataset.authMode, { focus: true });
    });
  });

  document.getElementById("sendCodeBtn")?.addEventListener("click", handleSendCode);

  const passwordInput = document.getElementById("password");
  const passwordToggle = document.getElementById("passwordToggle");
  if (passwordInput && passwordToggle) {
    passwordToggle.addEventListener("click", () => {
      const show = passwordInput.type === "password";
      passwordInput.type = show ? "text" : "password";
      passwordToggle.innerHTML = icon(show ? "eyeOff" : "eye");
      passwordToggle.setAttribute("aria-label", show ? "隐藏密码" : "显示密码");
      passwordToggle.setAttribute("aria-pressed", String(show));
      passwordInput.focus();
    });
  }

  [
    ["username", "usernameHint"],
    ["email", "emailHint"],
    ["emailLocal", "emailHint"],
    ["code", "codeHint"],
    ["password", "passwordHint"]
  ].forEach(([inputId, hintId]) => {
    document.getElementById(inputId)?.addEventListener("input", () => clearHint(hintId));
  });

  // 拉取允许注册的邮箱后缀。失败或为空都不影响注册，只是退回完整输入框。
  loadEmailDomains();

  // 验证码只允许数字：粘贴带空格或短横线的验证码时自动清理，
  // 避免用户因格式不符合而莫名报错。
  document.getElementById("code")?.addEventListener("input", (event) => {
    event.target.value = event.target.value.replace(/\D/g, "").slice(0, 6);
  });
}

document.addEventListener("DOMContentLoaded", initAuthPage);