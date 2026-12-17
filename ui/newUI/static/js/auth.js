// auth.js —— 登录 / 注册 / 登出 / 鉴权状态

// 标记当前是否是登录模式，用于 Tab 切换
let isLoginMode = true;

function switchTab(mode) {
    isLoginMode = (mode === "login");
    document.getElementById("tab-login").classList.toggle("active", isLoginMode);
    document.getElementById("tab-register").classList.toggle("active", !isLoginMode);

    const btn = document.getElementById("authBtn");
    btn.innerText = isLoginMode ? "立即登录" : "立即注册";
    btn.className = isLoginMode ? "btn-login" : "btn-register";
    clearAllHints();
}

async function handleAuth() {
    const username = document.getElementById("username").value.trim();
    const password = document.getElementById("password").value;

    clearAllHints();

    // 前端基础预校验
    if (!username) return showHint("usernameHint", "请输入用户名");
    if (username.length < 3 || username.length > 20) return showHint("usernameHint", "用户名长度必须在 3 到 20 位之间");
    if (!password) return showHint("passwordHint", "请输入密码");
    if (password.length < 6) return showHint("passwordHint", "密码长度不能少于 6 位");

    const endpoint = isLoginMode ? "/login" : "/register";
    try {
        const res = await apiRequest(endpoint, {
            method: "POST",
            body: JSON.stringify({ username, password })
        });
        const data = await res.json();

        if (res.ok) {
            if (isLoginMode) {
                setAuth(data.token, username);
                showToast("登录成功！");
                window.location.href = "/dashboard.html";
            } else {
                showToast("注册成功，请登录！");
                switchTab("login");
            }
        } else {
            const errorMsg = data.error;
            if (errorMsg === "username already exists") {
                showHint("usernameHint", translateError(errorMsg));
            } else if (errorMsg === "invalid username or password") {
                showHint("passwordHint", translateError(errorMsg));
            } else {
                showToast(translateError(errorMsg), true);
            }
        }
    } catch (e) {
        if (e && e.status === 401) return; // 已在 apiRequest 内处理
        showToast("网络请求失败", true);
    }
}

function logout() {
    clearAuth();
    clearPageData();
    showToast("已退出登录");
    window.location.href = "/index.html";
}

// 根据登录态刷新界面可见区块（登录页与控制台页通用）
function checkAuthState() {
    const token = getToken();
    const username = getUsername();
    const isLogged = !!token;

    const authCard = document.getElementById("authCard");
    if (authCard) authCard.classList.toggle("active", !isLogged);

    const userBar = document.getElementById("userBar");
    if (userBar) userBar.style.display = isLogged ? "flex" : "none";

    if (isLogged && username) {
        const dn = document.getElementById("displayUsername");
        if (dn) dn.innerText = username;
    }

    ["createCard", "queryCard", "listCard"].forEach(id => {
        const el = document.getElementById(id);
        if (el) el.classList.toggle("active", isLogged);
    });
    clearAllHints();
}
