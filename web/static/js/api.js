// api.js —— 全局配置与请求封装（需最先加载）

// 后端 API 前缀（相对路径，效果是 域名/api/v1）
const API_BASE = "/api/v1";

// 系统保留字黑名单，防止用户自定义短码时与系统路由冲突
const RESERVED_CODES = [
    "api", "login", "register", "healthz",
    "favicon.ico", "static", "robots.txt", "index.html", "dashboard.html"
];

// 后端错误码 -> 前端友好文案
const ERROR_DICT = {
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

function translateError(errMsg) {
    return ERROR_DICT[errMsg] || errMsg || "未知错误";
}

// 统一请求封装：自动携带 Token；遇到 401 自动登出并跳回登录页。
// 返回 fetch 的 Response；2xx/4xx 失败交由调用方解析，401 会抛出 {status:401}。
async function apiRequest(path, options = {}) {
    const token = getToken();
    const headers = Object.assign({ "Content-Type": "application/json" }, options.headers || {});
    if (token) headers["Authorization"] = "Bearer " + token;

    const res = await fetch(API_BASE + path, Object.assign({ headers }, options));

    if (res.status === 401) {
        clearAuth();
        const onLoginPage = window.location.pathname.endsWith("index.html") || window.location.pathname === "/";
        if (!onLoginPage) window.location.href = "/index.html";
        throw { status: 401, error: "unauthorized" };
    }
    return res;
}
