// dashboard.js — dashboard entry.

document.addEventListener("DOMContentLoaded", () => {
  if (!getToken()) {
    window.location.href = DEMO ? "index.html?demo=1" : "index.html";
    return;
  }
  initDashboardPage();
});
