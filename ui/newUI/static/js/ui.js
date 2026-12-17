// ui.js —— 本地存储、提示与通用 UI 辅助

const TOKEN_KEY = "snip_token";
const USER_KEY = "snip_username";

function getToken() { return localStorage.getItem(TOKEN_KEY); }
function getUsername() { return localStorage.getItem(USER_KEY); }
function setAuth(token, username) {
    localStorage.setItem(TOKEN_KEY, token);
    localStorage.setItem(USER_KEY, username);
}
function clearAuth() {
    localStorage.removeItem(TOKEN_KEY);
    localStorage.removeItem(USER_KEY);
}

// 优雅的 Toast 提示
function showToast(msg, isError = false) {
    const toast = document.getElementById("toast");
    if (!toast) return;
    toast.innerText = msg;
    // 错误显示红色，成功显示绿色
    toast.style.background = isError ? "#EF4444" : "#10B981";
    toast.classList.add("show");
    setTimeout(() => toast.classList.remove("show"), 3000);
}

// 在对应输入框下显示错误提示
function showHint(elementId, msg) {
    const el = document.getElementById(elementId);
    if (!el) return;
    el.innerText = msg;
    el.style.display = "block";
}

// 清空所有输入框底部的提示
function clearAllHints() {
    document.querySelectorAll(".input-hint").forEach(el => {
        el.style.display = "none";
        el.innerText = "";
    });
}

// 清空页面上的所有输入框和结果框（登录/注册页使用）
function clearPageData() {
    ["longUrl", "customCode", "queryCode", "username", "password"].forEach(id => {
        const el = document.getElementById(id);
        if (el) el.value = "";
    });
    ["createResult", "queryResult"].forEach(id => {
        const el = document.getElementById(id);
        if (el) { el.style.display = "none"; el.innerHTML = ""; }
    });
    clearAllHints();
}

// 复制文本到剪贴板（兼容旧浏览器）
async function copyText(text, btnElement) {
    try {
        await navigator.clipboard.writeText(text);
        const originalText = btnElement.innerText;
        btnElement.innerText = "✅ 已复制";
        btnElement.style.background = "#059669";
        setTimeout(() => {
            btnElement.innerText = originalText;
            btnElement.style.background = "#10B981";
        }, 2000);
    } catch (err) {
        console.error("复制失败:", err);
        const textArea = document.createElement("textarea");
        textArea.value = text;
        document.body.appendChild(textArea);
        textArea.select();
        document.execCommand("copy");
        document.body.removeChild(textArea);
        showToast("已复制到剪贴板！");
    }
}
