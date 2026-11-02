// index.js —— 登录页入口

window.addEventListener("load", () => {
    checkAuthState();
    // 已登录用户直接进入控制台，避免重复登录
    if (getToken()) {
        window.location.href = "/dashboard.html";
    }
});
