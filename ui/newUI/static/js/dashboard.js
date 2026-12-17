// dashboard.js —— 控制台入口

window.addEventListener("load", () => {
    // 未登录直接回登录页
    if (!getToken()) {
        window.location.href = "/index.html";
        return;
    }
    checkAuthState();
    loadMyLinks();
});
