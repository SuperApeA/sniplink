// reset-password.js — 一个页面承载两种改密场景。
//
//   已登录（浏览器里有 token）：当前密码 + 新密码  → PUT  /auth/password
//   未登录（忘记密码）        ：邮箱 + 验证码 + 新密码 → POST /auth/password/reset
//
// 两种模式共用表单与提交按钮，靠 setMode 切换显隐，避免维护两份几乎相同的页面。

let mode = "forgot"; // forgot | change
let codeTimer = null;
let codeCooldown = 0;

const CODE_COOLDOWN_SECONDS = 60;

function isValidEmail(value) {
  // 前端只做粗筛，真正的格式校验在服务端（net/mail）。
  return /^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(value) && value.length <= 254;
}

function updateSubmitLabel() {
  const button = document.getElementById("submitBtn");
  if (!button) return;
  button.classList.remove("is-loading");
  button.disabled = false;
  button.textContent = mode === "change" ? "修改密码" : "重置密码";
}

function setMode(next, { focus = false } = {}) {
  mode = next === "change" ? "change" : "forgot";
  const isChange = mode === "change";

  const forgotFields = document.getElementById("forgotFields");
  const oldPasswordField = document.getElementById("oldPasswordField");
  if (forgotFields) forgotFields.hidden = isChange;
  if (oldPasswordField) oldPasswordField.hidden = !isChange;

  const heading = document.getElementById("pageHeading");
  const copy = document.getElementById("pageCopy");
  if (heading) heading.textContent = isChange ? "修改密码。" : "重置密码。";
  if (copy) {
    copy.textContent = isChange
      ? "输入当前密码与新密码。改完后所有设备都需要重新登录。"
      : "用注册邮箱收一条验证码，设置新密码。";
  }

  const switchBtn = document.getElementById("modeSwitchBtn");
  if (switchBtn) {
    switchBtn.textContent = isChange ? "忘记原密码？改用邮箱重置" : "已登录？用当前密码修改";
  }

  // 切模式时清空所有输入与提示，避免上一模式的残留值被误提交。
  ["email", "code", "oldPassword", "newPassword", "confirmPassword"].forEach((id) => {
    const input = document.getElementById(id);
    if (input) input.value = "";
  });
  clearAllHints();
  resetSendCodeButton();
  updateSubmitLabel();

  if (focus) {
    (isChange ? document.getElementById("oldPassword") : document.getElementById("email"))?.focus();
  }
}

/* --------------------------------------------------------------------------
   发送验证码（仅 forgot 模式）
   -------------------------------------------------------------------------- */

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

  const emailInput = document.getElementById("email");
  const email = emailInput.value.trim();
  if (!email) return showHint("emailHint", "请先填写注册邮箱");
  if (!isValidEmail(email)) return showHint("emailHint", "邮箱格式不正确");

  const button = document.getElementById("sendCodeBtn");
  button.disabled = true;
  button.classList.add("is-loading");
  button.innerHTML = `<span class="spinner" aria-hidden="true"></span>`;

  try {
    const response = await apiRequest("/auth/password/code", {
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
    if (data.error === "email not registered") {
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
   提交
   -------------------------------------------------------------------------- */

function setBusy(busy) {
  const button = document.getElementById("submitBtn");
  if (!button) return;
  button.disabled = busy;
  button.classList.toggle("is-loading", busy);
  if (busy) {
    button.innerHTML = `<span class="spinner" aria-hidden="true"></span><span>${
      mode === "change" ? "修改中…" : "重置中…"
    }</span>`;
  } else {
    updateSubmitLabel();
  }
}

async function handleSubmit(event) {
  event.preventDefault();
  clearAllHints();

  const newPassword = document.getElementById("newPassword").value;
  const confirmPassword = document.getElementById("confirmPassword").value;

  if (!newPassword) return showHint("newPasswordHint", "请输入新密码");
  if (newPassword.length < 6 || newPassword.length > 72) {
    return showHint("newPasswordHint", "密码需要 6–72 位字符");
  }
  if (newPassword !== confirmPassword) {
    return showHint("confirmPasswordHint", "两次输入的密码不一致");
  }

  let endpoint;
  let payload;
  if (mode === "change") {
    const oldPassword = document.getElementById("oldPassword").value;
    if (!oldPassword) return showHint("oldPasswordHint", "请输入当前密码");
    endpoint = "/auth/password";
    payload = { old_password: oldPassword, new_password: newPassword };
  } else {
    const email = document.getElementById("email").value.trim();
    const code = document.getElementById("code").value.trim();
    if (!email) return showHint("emailHint", "请输入注册邮箱");
    if (!isValidEmail(email)) return showHint("emailHint", "邮箱格式不正确");
    if (!code) return showHint("codeHint", "请输入邮箱验证码");
    if (!/^\d{6}$/.test(code)) return showHint("codeHint", "验证码是 6 位数字");
    endpoint = "/auth/password/reset";
    payload = { email, code, new_password: newPassword };
  }

  setBusy(true);

  try {
    const response = await apiRequest(endpoint, {
      method: mode === "change" ? "PUT" : "POST",
      body: JSON.stringify(payload)
    });
    const data = await response.json().catch(() => ({}));

    if (response.ok) {
      // 两种模式成功后都要重新登录：改密已经作废了该用户的全部令牌，
      // 当前这个 token 也失效了，继续留在页面只会得到一串 401。
      clearAuth();
      showToast(mode === "change" ? "密码已修改，请重新登录。" : "密码已重置，请用新密码登录。");
      window.setTimeout(() => {
        window.location.href = DEMO ? "index.html?demo=1" : "index.html";
      }, 1200);
      return;
    }

    const message = translateError(data.error);
    switch (data.error) {
      case "current password is incorrect":
        showHint("oldPasswordHint", message);
        break;
      case "new password must differ from current password":
      case "password must be 6-72 characters":
        showHint("newPasswordHint", message);
        break;
      case "invalid or expired email code":
        showHint("codeHint", message);
        break;
      case "email not registered":
        showHint("emailHint", message);
        break;
      default:
        showToast(message, "error");
    }
  } catch (err) {
    // 401 已由 apiRequest 统一处理（清凭证 + 跳登录页），这里只兜网络异常。
    if (err?.status !== 401) {
      showToast("网络请求失败，请检查网络后重试。", "error");
    }
  } finally {
    setBusy(false);
  }
}

function initPage() {
  const form = document.getElementById("passwordForm");
  if (!form) return;

  // 有令牌 → 默认进入"已登录改密"；没有 → 默认"忘记密码"。
  setMode(getToken() ? "change" : "forgot");

  form.addEventListener("submit", handleSubmit);
  document.getElementById("sendCodeBtn")?.addEventListener("click", handleSendCode);

  document.getElementById("modeSwitchBtn")?.addEventListener("click", () => {
    setMode(mode === "change" ? "forgot" : "change", { focus: true });
  });

  const newPasswordInput = document.getElementById("newPassword");
  const passwordToggle = document.getElementById("passwordToggle");
  if (newPasswordInput && passwordToggle) {
    passwordToggle.addEventListener("click", () => {
      const show = newPasswordInput.type === "password";
      newPasswordInput.type = show ? "text" : "password";
      passwordToggle.innerHTML = icon(show ? "eyeOff" : "eye");
      passwordToggle.setAttribute("aria-label", show ? "隐藏密码" : "显示密码");
      passwordToggle.setAttribute("aria-pressed", String(show));
      newPasswordInput.focus();
    });
  }

  [
    ["email", "emailHint"],
    ["code", "codeHint"],
    ["oldPassword", "oldPasswordHint"],
    ["newPassword", "newPasswordHint"],
    ["confirmPassword", "confirmPasswordHint"]
  ].forEach(([inputId, hintId]) => {
    document.getElementById(inputId)?.addEventListener("input", () => clearHint(hintId));
  });

  // 验证码只允许数字：粘贴带空格或短横线时自动清理。
  document.getElementById("code")?.addEventListener("input", (event) => {
    event.target.value = event.target.value.replace(/\D/g, "").slice(0, 6);
  });
}

document.addEventListener("DOMContentLoaded", initPage);
