// api.js — API configuration, error language, and demo transport.
// Loaded first on every page.

const API_BASE = "/api/v1";

// Codes that must never become a short link because they collide with the app.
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

// Backend error -> human language. Keep the keys in sync with internal/handler/error.go.
const ERROR_DICT = {
  "invalid url, must be http/https": "链接格式不正确，必须以 http 或 https 开头",
  "invalid url": "链接格式不正确，必须以 http 或 https 开头",
  "invalid custom_code, must match [0-9A-Za-z_-]{1,16}": "自定义短码限 1–16 位字母、数字、下划线或短横线",
  "invalid custom code": "自定义短码格式不正确",
  "code is reserved": "这个短码是系统保留字，请换一个",
  "custom code already taken": "这个短码已经被占用，换一个试试",
  "link not found": "短链不存在或已过期",
  "invalid parameters": "提交的内容不完整，请检查后重试",
  "username already exists": "这个用户名已经被注册",
  "invalid username or password": "用户名或密码不正确",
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

// Demo mode is only available from a local file or localhost. It lets the UI be
// reviewed without MySQL/Redis running. It never activates on a real domain.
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
      created_at: new Date(now - 2 * day).toISOString(),
      expires_at: null
    },
    {
      code: "design",
      url: "https://www.figma.com/community/file/1234567890/design-system-starter",
      click_count: 312,
      created_at: new Date(now - 5 * day).toISOString(),
      expires_at: new Date(now + 85 * day).toISOString()
    },
    {
      code: "blog",
      url: "https://github.com/SuperApeA/sniplink/blob/main/README.md",
      click_count: 207,
      created_at: new Date(now - 8 * day).toISOString(),
      expires_at: new Date(now + 22 * day).toISOString()
    },
    {
      code: "notes",
      url: "https://developer.mozilla.org/zh-CN/docs/Web/API/Clipboard_API",
      click_count: 96,
      created_at: new Date(now - 12 * day).toISOString(),
      expires_at: new Date(now + 7 * day).toISOString()
    },
    {
      code: "team",
      url: "https://example.com/handbook/onboarding?source=email&section=first-week",
      click_count: 41,
      created_at: new Date(now - 20 * day).toISOString(),
      expires_at: null
    },
    {
      code: "old",
      url: "https://example.com/archive/2025",
      click_count: 18,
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
    if (!body?.username || !body?.password) {
      return demoJson({ error: "invalid parameters" }, 400);
    }
    return demoJson({ message: "login successful", token: "demo-token" });
  }

  if (path === "/register" && method === "POST") {
    return demoJson({ message: "user created successfully" }, 201);
  }

  if (path === "/links/my_links" && method === "GET") {
    return demoJson({ links: demoStore.links });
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
      created_at: now.toISOString(),
      expires_at: expiresAt
    });

    return demoJson(
      {
        code,
        short_url: `https://sniplink.app/${code}`,
        url: body.url,
        expires_at: expiresAt
      },
      201
    );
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

// All requests go through here. In production this carries the JWT and handles
// a 401 by clearing local auth and returning to the sign-in screen.
async function apiRequest(path, options = {}) {
  if (DEMO) return demoRequest(path, options);

  const token = getToken();
  const headers = Object.assign(
    { "Content-Type": "application/json" },
    options.headers || {}
  );
  if (token) headers.Authorization = `Bearer ${token}`;

  const response = await fetch(API_BASE + path, Object.assign({ headers }, options));

  if (response.status === 401) {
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
