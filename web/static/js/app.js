// 后端跑在 localhost:8080
// 采用相对路径，效果是域名/api/v1
const API_BASE = "/api/v1";

// 标记当前是否是登录模式，用于 Tab 切换
let isLoginMode = true;

// 系统保留字黑名单，防止用户自定义短码时与系统路由冲突
const reservedCodes = ["api", "login", "register", "healthz", "favicon.ico", "static"];

// 优雅的 Toast 提示函数
function showToast(msg, isError = false) {
    const toast = document.getElementById('toast');
    toast.innerText = msg;
    // 错误显示红色，成功显示绿色
    toast.style.background = isError ? '#EF4444' : '#10B981';
    toast.classList.add('show');
    setTimeout(() => toast.classList.remove('show'), 3000);
}

// 在对应输入框下显示错误提示
function showHint(elementId, msg) {
    const el = document.getElementById(elementId);
    if (!el) return;
    if (!msg) {
        el.style.display = 'none';
        el.innerText = '';
        return;
    }
    el.innerText = msg;
    el.style.display = 'block';
}

// 清空所有输入框底部的提示
function clearAllHints() {
    document.querySelectorAll('.input-hint').forEach(el => {
        el.style.display = 'none';
        el.innerText = '';
    });
}

// 清空页面上的所有输入框和结果框
function clearPageData() {
    document.getElementById('longUrl').value = '';
    document.getElementById('customCode').value = '';
    document.getElementById('queryCode').value = '';
    document.getElementById('username').value = '';
    document.getElementById('password').value = '';

    const createRes = document.getElementById('createResult');
    createRes.style.display = 'none';
    createRes.innerHTML = '';

    const queryRes = document.getElementById('queryResult');
    queryRes.style.display = 'none';
    queryRes.innerHTML = '';

    clearAllHints();
}

// 错误码翻译字典
function translateError(errMsg) {
    const dict = {
        "invalid url, must be http/https": "链接格式不正确，必须以 http 或 https 开头",
        "invalid custom_code, must match [0-9A-Za-z_-]{1,16}": "自定义短码格式错误，限 1-16 位字母、数字或下划线",
        "custom code already taken": "该自定义短码已被占用，请换一个吧",
        "link not found": "短链不存在或已过期",
        "code is reserved": "该短码为系统保留字，请更换一个",
        "invalid parameters": "参数格式不正确，请检查输入",
        "username already exists": "该用户名已被注册，请换一个",
        "invalid username or password": "用户名或密码错误",
        "unauthorized": "请先登录后再操作",
        "permission denied": "您无权操作此短链",
        "failed to generate token": "登录失败，服务器凭证生成异常",
        "internal error": "服务器开小差了，请稍后再试"
    };
    return dict[errMsg] || errMsg || "未知错误";
}

// ================= 登录/注册逻辑 =================
function switchTab(mode) {
    isLoginMode = (mode === 'login');
    document.getElementById('tab-login').classList.toggle('active', isLoginMode);
    document.getElementById('tab-register').classList.toggle('active', !isLoginMode);

    const btn = document.getElementById('authBtn');
    btn.innerText = isLoginMode ? "立即登录" : "立即注册";
    btn.className = isLoginMode ? 'btn-login' : 'btn-register';

    clearAllHints();
}

async function handleAuth() {
    const username = document.getElementById('username').value;
    const password = document.getElementById('password').value;

    clearAllHints();

    // 前端基础预校验
    if (!username) return showHint('usernameHint', '请输入用户名');
    if (username.length < 3 || username.length > 20) return showHint('usernameHint', '用户名长度必须在 3 到 20 位之间');
    if (!password) return showHint('passwordHint', '请输入密码');
    if (password.length < 6) return showHint('passwordHint', '密码长度不能少于 6 位');

    const endpoint = isLoginMode ? '/login' : '/register';
    try {
        const res = await fetch(`${API_BASE}${endpoint}`, {
            method: 'POST',
            headers: { 'Content-Type': 'application/json' },
            body: JSON.stringify({ username, password })
        });
        const data = await res.json();

        if (res.ok) {
            if (isLoginMode) {
                localStorage.setItem('token', data.token);
                localStorage.setItem('username', username);
                showToast("登录成功！");
                checkAuthState();
            } else {
                showToast("注册成功，请登录！");
                switchTab('login');
            }
        } else {
            const errorMsg = data.error;
            if (errorMsg === "username already exists") {
                showHint('usernameHint', translateError(errorMsg));
            } else if (errorMsg === "invalid username or password") {
                showHint('passwordHint', translateError(errorMsg));
            } else {
                showToast(translateError(errorMsg), true);
            }
        }
    } catch (e) {
        showToast("网络请求失败", true);
    }
}

function logout() {
    localStorage.removeItem('token');
    localStorage.removeItem('username');
    clearPageData();
    showToast("已退出登录");
    checkAuthState();
}

// ================= 界面状态管理 =================
function checkAuthState() {
    const token = localStorage.getItem('token');
    const username = localStorage.getItem('username');
    const isLogged = !!token;

    document.getElementById('authCard').classList.toggle('active', !isLogged);
    document.getElementById('userBar').style.display = isLogged ? 'flex' : 'none';

    if (isLogged && username) {
        document.getElementById('displayUsername').innerText = username;
    }

    document.getElementById('createCard').classList.toggle('active', isLogged);
    document.getElementById('queryCard').classList.toggle('active', isLogged);
    clearAllHints();
}

window.onload = checkAuthState;

// ================= 业务逻辑 =================
async function createLink() {
    const url = document.getElementById('longUrl').value;
    const customCode = document.getElementById('customCode').value;
    const resultDiv = document.getElementById('createResult');

    clearAllHints();
    resultDiv.style.display = 'none';

    // ===== 前端精准校验拦截区 =====
    if (!url) return showHint('longUrlHint', '请输入长链接');

    try {
        const parsedUrl = new URL(url);
        if (parsedUrl.protocol !== 'http:' && parsedUrl.protocol !== 'https:') {
            return showHint('longUrlHint', '链接格式不正确，必须以 http 或 https 开头');
        }
    } catch (e) {
        return showHint('longUrlHint', '链接格式不正确，请输入合法的 URL');
    }

    if (customCode) {
        const codeRegex = /^[0-9A-Za-z_-]{1,16}$/;
        if (!codeRegex.test(customCode)) {
            return showHint('customCodeHint', '自定义短码格式错误，限 1-16 位字母、数字或下划线');
        }
        if (reservedCodes.includes(customCode.toLowerCase())) {
            return showHint('customCodeHint', '该短码为系统保留字，请更换一个');
        }
    }
    // ===== 前端校验结束 =====

    try {
        const token = localStorage.getItem('token');
        if (!token) {
            showToast("请先登录！", true);
            return;
        }
        const response = await fetch(`${API_BASE}/links`, {
            method: 'POST',
            headers: {
                'Content-Type': 'application/json',
                'Authorization': 'Bearer ' + token
            },
            body: JSON.stringify({
                url: url,
                custom_code: customCode
            })
        });

        const data = await response.json();

        if (response.ok) {
            resultDiv.style.display = 'block';
            resultDiv.className = 'result';
            const shortUrl = data.short_url;
            resultDiv.innerHTML = `
                <div style="margin-bottom: 8px;">🎉 生成成功！你的短链是：</div>
                <div style="word-break: break-all; margin-bottom: 10px;">
                <a href="${shortUrl}" target="_blank">${shortUrl}</a>
                </div>
                <div style="display: flex; justify-content: flex-end; width: 100%;">
                    <button onclick="copyText('${shortUrl}', this)" style="width: auto; padding: 6px 16px; font-size: 0.9rem; background: #10B981; color: white; border: none; border-radius: 6px; cursor: pointer;">复制</button>
                </div>
            `;
            document.getElementById('queryCode').value = data.code;
        } else {
            if (response.status === 401) {
                logout();
                return;
            }
            const errorMsg = data.error;
            if (errorMsg === "invalid url") {
                showHint('longUrlHint', translateError("invalid url, must be http/https"));
                resultDiv.style.display = 'none';
            } else if (errorMsg.includes("custom code") || errorMsg === "custom code already taken") {
                showHint('customCodeHint', translateError("invalid custom_code, must match [0-9A-Za-z_-]{1,16}"));
                resultDiv.style.display = 'none';
            } else {
                showToast(translateError(errorMsg), true);
                resultDiv.style.display = 'block';
                resultDiv.className = 'result error';
                resultDiv.innerHTML = `<div>❌ 生成失败：${translateError(errorMsg)}</div>`;
            }
        }
    } catch (error) {
        console.error(error);
        showToast("网络请求失败，请确保后端服务已启动！", true);
    }
}

async function queryLink() {
    const code = document.getElementById('queryCode').value;
    const resultDiv = document.getElementById('queryResult');

    if (!code) {
        showToast("请输入短码！", true);
        return;
    }

    if (code.includes('http://') || code.includes('https://') || code.includes('/')) {
        showToast("您输入的是长链接，请输入生成过的短码！", true);
        return;
    }

    try {
        const token = localStorage.getItem('token');
        if (!token) {
            showToast("未登录或登录已过期，请重新登录！", true);
            return;
        }
        const response = await fetch(`${API_BASE}/links/${code}`,{
            method: 'GET',
            headers: {
                'Content-Type': 'application/json',
                'Authorization': 'Bearer ' + token
            },
        });

        if (!response.ok) {
            if (response.status === 401) {
                showToast("登录已过期，请重新登录！", true);
                logout();
                return;
            }
            try {
                const errData = await response.json();
                resultDiv.style.display = 'block';
                resultDiv.className = 'result error';
                resultDiv.innerHTML = `<div>❌ 查询失败：${translateError(errData.error)}</div>`;
            } catch(e) {
                showToast("服务器异常或网络错误", true);
            }
            return;
        }

        const data = await response.json();
        resultDiv.style.display = 'block';

        if (response.ok) {
            resultDiv.className = 'result';
            const fullShortUrl = window.location.origin + '/' + data.code;

            // 修改了外层和内侧的 flex 逻辑，完美兼容长短域名
            resultDiv.innerHTML = `
                <div style="display: flex; align-items: flex-start; gap: 8px; margin-bottom: 15px; flex-wrap: wrap;">
                    <!-- 左侧文字：使用 flex: 0 1 auto，让它自适应宽度 -->
                    <div style="flex: 0 1 auto; min-width: 0; word-break: break-all; line-height: 1.6;">
                        <b>完整短链:</b> <a href="${fullShortUrl}" target="_blank" style="font-size: 1.05rem;">${fullShortUrl}</a>
                    </div>
                    <!-- 按钮：保证不缩小，紧跟在文字右侧 -->
                    <button onclick="copyText('${fullShortUrl}', this)" style="flex-shrink: 0; width: auto; padding: 4px 12px; font-size: 0.85rem; background: #10B981; color: white; border: none; border-radius: 4px; cursor: pointer; margin-top: 2px;">复制</button>
                </div>
                <p><b>短码:</b> ${data.code}</p>
                <p><b>原始链接:</b> <a href="${data.url}" target="_blank" style="font-size: 1rem;">${data.url}</a></p>
                <p><b>点击次数:</b> <span style="font-size:1.2rem; color:#E11D48; font-weight:bold;">${data.click_count}</span></p>
                <p><b>创建时间:</b> ${new Date(data.created_at).toLocaleString()}</p>
            `;
        }
    } catch (error) {
        console.error(error);
        showToast("网络请求失败！", true);
    }
}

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
        console.error('复制失败:', err);
        const textArea = document.createElement("textarea");
        textArea.value = text;
        document.body.appendChild(textArea);
        textArea.select();
        document.execCommand("copy");
        document.body.removeChild(textArea);
        showToast("已复制到剪贴板！");
    }
}