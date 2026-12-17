// api.js — 传输层：API 基址、错误字典、演示模式。
// 每个页面最先加载本文件。

const API_BASE = "/api/v1";

// 与应用自身冲突、绝不能成为短码的保留字。
const RESERVED_CODES = [
  "api",
  "login",
  "register",
  "healthz",
  "favicon.ico",
  "favicon.svg",
  "static",
  "assets",
  "robots.txt",
  "index.html",
  "dashboard.html",
  "links.html"
];

// 后端错误 → 人话。键名必须与 internal/handler/error.go 逐一对应。
const ERROR_DICT = {
  "invalid url, must be http/https": "链接格式不正确，请输入有效的网址（如 https://example.com）",
  "forbidden target address": "目标地址不允许：不能指向内网或保留地址",
  "invalid url": "链接格式不正确，请输入有效的网址（如 https://example.com）",
  "invalid custom_code, must match [0-9A-Za-z_-]{1,16}": "自定义短码限 1–16 位字母、数字、下划线或短横线",
  "invalid custom code": "自定义短码格式不正确",
  "code is reserved": "这个短码是系统保留字，请换一个",
  "custom code already taken": "这个短码已经被占用，换一个试试",
  "link not found": "短链不存在或已过期",
  "expire_in too large": "有效期最长一年，请调小天数",
  "too many requests": "操作太频繁，请等一分钟再试",
  "guest quota exceeded": "今天的免登录额度已用完，明天再来；注册登录后不限量",
  "invalid parameters": "提交的内容不完整，请检查后重试",
  "username already exists": "这个用户名已经被注册",
  "invalid username or password": "用户名或密码不正确",
  "invalid email": "邮箱格式不正确",
  "email domain not allowed": "该邮箱暂不支持注册，请使用 QQ、163、Gmail 等主流邮箱",
  "email already exists": "这个邮箱已经被注册",
  "invalid or expired email code": "验证码不正确或已过期，请重新获取",
  "email not registered": "这个邮箱还没有注册",
  "current password is incorrect": "当前密码不正确",
  "new password must differ from current password": "新密码不能和当前密码相同",
  "password must be 6-72 characters": "密码需要 6–72 位字符",
  "please wait before requesting another code": "发送太频繁，请稍后再试",
  "email code daily limit reached": "今天的验证码次数已用完，请明天再试",
  "email service not configured": "邮件服务暂未开启，请联系管理员",
  "failed to send email": "验证码发送失败，请稍后重试",
  "unauthorized": "登录已过期，请重新登录",
  "permission denied": "你没有权限操作这条短链",
  "failed to generate token": "登录凭证生成失败，请稍后再试",
  "failed to hash password": "服务暂时不可用，请稍后再试",
  "db error": "服务暂时不可用，请稍后再试",
  "internal error": "服务器开小差了，请稍后再试",
  "invalid request body": "提交的内容格式不正确"
};

function translateError(message) {
  return ERROR_DICT[message] || message || "未知错误";
}

// 演示模式：仅在本地文件或 localhost 下可用，便于不启动 MySQL/Redis 时评审 UI。
// 真实域名下永远不会激活。
const DEMO =
  new URLSearchParams(window.location.search).has("demo") &&
  (window.location.protocol === "file:" ||
    ["localhost", "127.0.0.1"].includes(window.location.hostname));

const demoStore = { links: [] };

function demoSeed() {
  const day = 86400000;
  const now = Date.now();
  demoStore.links = [
    {
      code: "go",
      url: "https://go.dev/doc/effective_go",
      click_count: 428,
      enabled: true,
      created_at: new Date(now - 2 * day).toISOString(),
      expires_at: null
    },
    {
      code: "design",
      url: "https://www.figma.com/community/file/1234567890/design-system-starter",
      click_count: 312,
      enabled: true,
      created_at: new Date(now - 5 * day).toISOString(),
      expires_at: new Date(now + 85 * day).toISOString()
    },
    {
      code: "blog",
      url: "https://en.wikipedia.org/wiki/URL_shortening",
      click_count: 207,
      enabled: true,
      created_at: new Date(now - 8 * day).toISOString(),
      expires_at: new Date(now + 22 * day).toISOString()
    },
    {
      code: "notes",
      url: "https://developer.mozilla.org/zh-CN/docs/Web/API/Clipboard_API",
      click_count: 96,
      enabled: true,
      created_at: new Date(now - 12 * day).toISOString(),
      expires_at: new Date(now + 7 * day).toISOString()
    },
    {
      // 演示"已禁用"状态：跳转立即失效，可随时恢复
      code: "team",
      url: "https://example.com/handbook/onboarding?source=email&section=first-week",
      click_count: 41,
      enabled: false,
      created_at: new Date(now - 20 * day).toISOString(),
      expires_at: null
    },
    {
      code: "old",
      url: "https://example.com/archive/2025",
      click_count: 18,
      enabled: true,
      created_at: new Date(now - 60 * day).toISOString(),
      expires_at: new Date(now - 2 * day).toISOString()
    }
  ];
}

if (DEMO) demoSeed();

function demoJson(data, status = 200) {
  return new Response(JSON.stringify(data), {
    status,
    headers: { "Content-Type": "application/json" }
  });
}

async function demoRequest(path, options = {}) {
  const method = (options.method || "GET").toUpperCase();
  let body = null;
  if (options.body) {
    try {
      body = JSON.parse(options.body);
    } catch {
      body = null;
    }
  }

  if (path === "/login" && method === "POST") {
    // 支持 username 或 identifier 两种字段名（后端两者都收）。
    const identifier = body?.identifier || body?.username;
    if (!identifier || !body?.password) {
      return demoJson({ error: "invalid parameters" }, 400);
    }
    // 演示错误路径：密码输 "wrong" 模拟凭证错误，便于评审错误提示。
    if (body.password === "wrong") {
      return demoJson({ error: "invalid username or password" }, 401);
    }
    // 邮箱形态的登录返回邮箱前缀作为展示名，用户名形态原样返回。
    const username = String(identifier).includes("@")
      ? String(identifier).split("@")[0]
      : String(identifier);
    return demoJson({ message: "login successful", token: "demo-token", username });
  }

  // POST /auth/email/code — 演示模式只校验格式并记录"已发码"，
  // 验证码固定为 123456，方便在不启动后端时也能走完注册流程。
  if (path === "/auth/email/code" && method === "POST") {
    const email = String(body?.email || "").trim();
    if (!/^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(email)) {
      return demoJson({ error: "invalid email" }, 400);
    }
    if (email === "taken@example.com") {
      return demoJson({ error: "email already exists" }, 409);
    }
    demoStore.pendingEmail = email;
    return demoJson({ message: "verification code sent" });
  }

  if (path === "/register" && method === "POST") {
    // 演示错误路径：用户名输 "taken" 模拟重名冲突。
    if (body?.username === "taken") {
      return demoJson({ error: "username already exists" }, 409);
    }
    if (body?.username && String(body.username).includes("@")) {
      return demoJson({ error: "invalid parameters" }, 400);
    }
    if (body?.email === "taken@example.com") {
      return demoJson({ error: "email already exists" }, 409);
    }
    if (!body?.email) {
      return demoJson({ error: "invalid parameters" }, 400);
    }
    // 演示模式接受任意 6 位数字，便于评审；真实校验在服务端。
    if (!/^\d{6}$/.test(String(body?.code || ""))) {
      return demoJson({ error: "invalid or expired email code" }, 400);
    }
    return demoJson({ message: "user created successfully" }, 201);
  }

  // GET /auth/email/domains — 允许注册的邮箱后缀，供注册页渲染下拉框。
  // 演示模式给一份与线上默认配置接近的列表。
  if (path === "/auth/email/domains" && method === "GET") {
    return demoJson({
      domains: [
        "qq.com",
        "foxmail.com",
        "163.com",
        "126.com",
        "gmail.com",
        "outlook.com",
        "icloud.com",
        "v.cd"
      ]
    });
  }

  // POST /auth/password/code — 忘记密码发码。演示模式只校验格式，
  // 未注册邮箱（demo@unregistered.com）用来演示"邮箱未注册"这条错误。
  if (path === "/auth/password/code" && method === "POST") {
    const email = String(body?.email || "").trim();
    if (!/^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(email)) {
      return demoJson({ error: "invalid email" }, 400);
    }
    if (email === "demo@unregistered.com") {
      return demoJson({ error: "email not registered" }, 400);
    }
    return demoJson({ message: "verification code sent" });
  }

  // POST /auth/password/reset — 忘记密码重置。任意 6 位数字都通过，
  // 便于评审；真实校验在服务端。
  if (path === "/auth/password/reset" && method === "POST") {
    if (!body?.email) return demoJson({ error: "invalid parameters" }, 400);
    if (!/^\d{6}$/.test(String(body?.code || ""))) {
      return demoJson({ error: "invalid or expired email code" }, 400);
    }
    if (String(body?.new_password || "").length < 6) {
      return demoJson({ error: "password must be 6-72 characters" }, 400);
    }
    return demoJson({ message: "password reset, please sign in with your new password" });
  }

  // PUT /auth/password — 已登录改密。演示模式固定接受，便于走完流程；
  // 输 "wrong" 作为当前密码可演示错误提示。
  if (path === "/auth/password" && method === "PUT") {
    if (body?.old_password === "wrong") {
      return demoJson({ error: "current password is incorrect" }, 400);
    }
    if (body?.old_password === body?.new_password) {
      return demoJson({ error: "new password must differ from current password" }, 400);
    }
    if (String(body?.new_password || "").length < 6) {
      return demoJson({ error: "password must be 6-72 characters" }, 400);
    }
    return demoJson({ message: "password changed, please sign in again" });
  }

  // POST /links/guest — 游客创建：固定 24 小时，随机码（demo 不模拟按 IP 限流与每日配额）
  if (path === "/links/guest" && method === "POST") {
    if (!body?.url) return demoJson({ error: "invalid request body" }, 400);
    const now = new Date();
    const code = Math.random().toString(36).slice(2, 6);
    const expiresAt = new Date(now.getTime() + 24 * 3600 * 1000).toISOString();
    demoStore.links.unshift({
      code,
      url: body.url,
      click_count: 0,
      enabled: true,
      created_at: now.toISOString(),
      expires_at: expiresAt
    });
    return demoJson(
      {
        code,
        short_url: `${siteOrigin()}/${code}`,
        url: body.url,
        enabled: true,
        expires_at: expiresAt
      },
      201
    );
  }

  // GET /links/my_links?status&search&sort&page&page_size — 服务端分页语义：
  // 筛选/搜索/排序在"库"里完成，返回当前页切片 + 总数 + 标签计数
  if (path.startsWith("/links/my_links") && method === "GET") {
    const query = new URLSearchParams(path.split("?")[1] || "");
    const status = query.get("status") || "all";
    const search = (query.get("search") || "").trim().toLowerCase();
    const sort = query.get("sort") || "newest";
    const page = Math.max(1, parseInt(query.get("page"), 10) || 1);
    const pageSize = Math.min(100, Math.max(1, parseInt(query.get("page_size"), 10) || 10));
    const now = Date.now();

    let list = demoStore.links.slice();
    if (status === "active") list = list.filter((l) => l.enabled && (!l.expires_at || new Date(l.expires_at).getTime() > now));
    if (status === "disabled") list = list.filter((l) => !l.enabled);
    if (status === "expired") list = list.filter((l) => l.expires_at && new Date(l.expires_at).getTime() <= now);
    if (search) {
      list = list.filter(
        (l) => l.code.toLowerCase().includes(search) || l.url.toLowerCase().includes(search)
      );
    }
    if (sort === "clicks") list.sort((a, b) => (b.click_count || 0) - (a.click_count || 0));
    else list.sort((a, b) => new Date(b.created_at) - new Date(a.created_at));

    const total = list.length;
    const start = (page - 1) * pageSize;
    const counts = {
      all: demoStore.links.length,
      active: demoStore.links.filter((l) => l.enabled && (!l.expires_at || new Date(l.expires_at).getTime() > now)).length,
      disabled: demoStore.links.filter((l) => !l.enabled).length,
      expired: demoStore.links.filter((l) => l.expires_at && new Date(l.expires_at).getTime() <= now).length
    };

    return demoJson({
      links: list.slice(start, start + pageSize),
      counts,
      total,
      page,
      page_size: pageSize,
      total_pages: Math.floor((total + pageSize - 1) / pageSize)
    });
  }

  // GET /links/overview — 聚合概览：标签计数、总点击、最受欢迎 TOP3
  if (path === "/links/overview" && method === "GET") {
    const now = Date.now();
    const links = demoStore.links;
    const top = links
      .filter((l) => (l.click_count || 0) > 0)
      .sort((a, b) => (b.click_count || 0) - (a.click_count || 0))
      .slice(0, 3);
    return demoJson({
      all: links.length,
      active: links.filter((l) => l.enabled && (!l.expires_at || new Date(l.expires_at).getTime() > now)).length,
      disabled: links.filter((l) => !l.enabled).length,
      expired: links.filter((l) => l.expires_at && new Date(l.expires_at).getTime() <= now).length,
      clicks: links.reduce((sum, l) => sum + (l.click_count || 0), 0),
      top
    });
  }

  if (path === "/links" && method === "POST") {
    if (!body?.url) return demoJson({ error: "invalid request body" }, 400);
    if (body.custom_code && demoStore.links.some((link) => link.code === body.custom_code)) {
      return demoJson({ error: "custom code already taken" }, 409);
    }

    const now = new Date();
    const code = body.custom_code || Math.random().toString(36).slice(2, 6);
    const expiresAt =
      body.expire_in === -1
        ? null
        : new Date(
            now.getTime() + (body.expire_in > 0 ? body.expire_in * 1000 : 30 * 86400000)
          ).toISOString();

    demoStore.links.unshift({
      code,
      url: body.url,
      click_count: 0,
      enabled: true,
      created_at: now.toISOString(),
      expires_at: expiresAt
    });

    return demoJson(
      {
        code,
        short_url: `${siteOrigin()}/${code}`,
        url: body.url,
        enabled: true,
        expires_at: expiresAt
      },
      201
    );
  }

  // PATCH /links/:code/enabled — 启用/禁用
  const enabledMatch = path.match(/^\/links\/([^/]+)\/enabled$/);
  if (enabledMatch && method === "PATCH") {
    const code = decodeURIComponent(enabledMatch[1]);
    const link = demoStore.links.find((item) => item.code === code);
    if (!link) return demoJson({ error: "link not found" }, 404);
    link.enabled = Boolean(body?.enabled);
    return demoJson({
      code: link.code,
      url: link.url,
      click_count: link.click_count,
      created_at: link.created_at,
      expires_at: link.expires_at,
      enabled: link.enabled
    });
  }

  const match = path.match(/^\/links\/([^/]+)$/);
  if (match) {
    const code = decodeURIComponent(match[1]);
    const index = demoStore.links.findIndex((link) => link.code === code);
    if (index === -1) return demoJson({ error: "link not found" }, 404);

    if (method === "DELETE") {
      demoStore.links.splice(index, 1);
      return new Response(null, { status: 204 });
    }
    if (method === "GET") {
      return demoJson(demoStore.links[index]);
    }
  }

  return demoJson({ error: "not found" }, 404);
}

// 所有请求的统一出口。生产模式携带 JWT；受保护接口的 401 视为会话过期，
// 清除本地凭证并回到登录页。登录/注册接口的 401 是"用户名或密码不正确"
// 这类凭证错误，必须原样返回给调用方，由表单就地提示。
async function apiRequest(path, options = {}) {
  if (DEMO) return demoRequest(path, options);

  const token = getToken();
  const headers = Object.assign(
    { "Content-Type": "application/json" },
    options.headers || {}
  );
  if (token) headers.Authorization = `Bearer ${token}`;

  const response = await fetch(API_BASE + path, Object.assign({ headers }, options));

  // 发码接口的 401/429 都是业务语义（不是会话过期），必须原样交给表单处理；
  // 否则会被下面的"会话过期→跳登录页"逻辑误伤。
  const isAuthEndpoint =
    path === "/login" || path === "/register" || path === "/auth/email/code";
  if (response.status === 401 && !isAuthEndpoint) {
    clearAuth();
    if (document.body.dataset.page !== "auth") {
      showToast("登录已过期，请重新登录。", "error");
      window.setTimeout(() => {
        window.location.href = "index.html";
      }, 700);
    }
    throw { status: 401, error: "unauthorized" };
  }

  return response;
}
