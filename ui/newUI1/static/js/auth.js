// auth.js — sign in, registration, and the auth panel's small states.

let authMode = "login";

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

  updateAuthButton();
  clearAllHints();

  if (focus) document.getElementById("username")?.focus();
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

async function handleAuth(event) {
  event.preventDefault();
  clearAllHints();

  const usernameInput = document.getElementById("username");
  const passwordInput = document.getElementById("password");
  const username = usernameInput.value.trim();
  const password = passwordInput.value;

  if (!username) return showHint("usernameHint", "请输入用户名");
  if (username.length < 3 || username.length > 20) {
    return showHint("usernameHint", "用户名需要 3–20 位字符");
  }
  if (!password) return showHint("passwordHint", "请输入密码");
  if (password.length < 6) return showHint("passwordHint", "密码至少需要 6 位");

  setAuthBusy(true);

  try {
    const endpoint = authMode === "register" ? "/register" : "/login";
    const response = await apiRequest(endpoint, {
      method: "POST",
      body: JSON.stringify({ username, password })
    });
    const data = await response.json().catch(() => ({}));

    if (response.ok) {
      if (authMode === "register") {
        showToast("账号已创建，请登录。");
        setAuthMode("login", { focus: true });
        return;
      }

      setAuth(data.token, username);
      showToast("登录成功，正在进入控制台。");
      window.setTimeout(() => {
        window.location.href = DEMO ? "dashboard.html?demo=1" : "dashboard.html";
      }, 420);
      return;
    }

    const message = translateError(data.error);
    if (data.error === "username already exists") {
      showHint("usernameHint", message);
    } else if (data.error === "invalid username or password") {
      showHint("passwordHint", message);
    } else {
      showToast(message, "error");
    }
  } catch (error) {
    if (error && error.status === 401) return;
    showToast("网络请求失败，请确认后端服务已启动。", "error");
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
    ["password", "passwordHint"]
  ].forEach(([inputId, hintId]) => {
    document.getElementById(inputId)?.addEventListener("input", () => clearHint(hintId));
  });
}

document.addEventListener("DOMContentLoaded", initAuthPage);
