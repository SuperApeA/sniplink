// links.js —— 短链创建 / 查询 / 列表 / 删除

async function createLink() {
    const url = document.getElementById("longUrl").value.trim();
    const customCode = document.getElementById("customCode").value.trim();
    const resultDiv = document.getElementById("createResult");

    clearAllHints();
    resultDiv.style.display = "none";

    // ===== 前端精准校验拦截区 =====
    if (!url) return showHint("longUrlHint", "请输入长链接");
    try {
        const parsedUrl = new URL(url);
        if (parsedUrl.protocol !== "http:" && parsedUrl.protocol !== "https:") {
            return showHint("longUrlHint", "链接格式不正确，必须以 http 或 https 开头");
        }
    } catch (e) {
        return showHint("longUrlHint", "链接格式不正确，请输入合法的 URL");
    }

    if (customCode) {
        const codeRegex = /^[0-9A-Za-z_-]{1,16}$/;
        if (!codeRegex.test(customCode)) {
            return showHint("customCodeHint", "自定义短码格式错误，限 1-16 位字母、数字或下划线");
        }
        if (RESERVED_CODES.includes(customCode.toLowerCase())) {
            return showHint("customCodeHint", "该短码为系统保留字，请更换一个");
        }
    }
    // ===== 前端校验结束 =====

    try {
        const expEl = document.getElementById("expireDays");
        let expireVal = expEl ? parseInt(expEl.value, 10) : 0;
        if (Number.isNaN(expireVal)) expireVal = 0;
        // expire_in 语义：-1 永久；0 用后端默认（30 天）；>0 指定天数
        const body = { url: url, custom_code: customCode };
        body.expire_in = expireVal === -1 ? -1 : (expireVal > 0 ? expireVal * 86400 : 0);

        const response = await apiRequest("/links", {
            method: "POST",
            body: JSON.stringify(body)
        });
        const data = await response.json();

        if (response.ok) {
            resultDiv.style.display = "block";
            resultDiv.className = "result";
            const shortUrl = data.short_url;
            const expTip = data.expires_at ? "有效期至 " + new Date(data.expires_at).toLocaleString() : "永久有效";
            resultDiv.innerHTML = `
                <div style="margin-bottom: 8px;">🎉 生成成功！你的短链是：</div>
                <div style="word-break: break-all; margin-bottom: 10px;">
                <a href="${shortUrl}" target="_blank">${shortUrl}</a>
                </div>
                <div style="margin-bottom: 10px; color: #6B7280; font-size: 0.9rem;">${expTip}</div>
                <div style="display: flex; justify-content: flex-end; width: 100%;">
                    <button onclick="copyText('${shortUrl}', this)" style="width: auto; padding: 6px 16px; font-size: 0.9rem; background: #10B981; color: white; border: none; border-radius: 6px; cursor: pointer;">复制</button>
                </div>`;
            document.getElementById("queryCode").value = data.code;
        } else {
            const errorMsg = data.error;
            if (errorMsg.includes("url")) {
                showHint("longUrlHint", translateError("invalid url, must be http/https"));
                resultDiv.style.display = "none";
            } else if (errorMsg.includes("custom code") || errorMsg === "custom code already taken") {
                showHint("customCodeHint", translateError("invalid custom_code, must match [0-9A-Za-z_-]{1,16}"));
                resultDiv.style.display = "none";
            } else {
                showToast(translateError(errorMsg), true);
                resultDiv.style.display = "block";
                resultDiv.className = "result error";
                resultDiv.innerHTML = `<div>❌ 生成失败：${translateError(errorMsg)}</div>`;
            }
        }
    } catch (e) {
        if (e && e.status === 401) return;
        console.error(e);
        showToast("网络请求失败，请确保后端服务已启动！", true);
    }
}

async function queryLink() {
    const code = document.getElementById("queryCode").value.trim();
    const resultDiv = document.getElementById("queryResult");

    if (!code) {
        showToast("请输入短码！", true);
        return;
    }
    if (code.includes("http://") || code.includes("https://") || code.includes("/")) {
        showToast("您输入的是长链接，请输入生成过的短码！", true);
        return;
    }

    try {
        const response = await apiRequest(`/links/${encodeURIComponent(code)}`, { method: "GET" });
        if (!response.ok) {
            try {
                const errData = await response.json();
                resultDiv.style.display = "block";
                resultDiv.className = "result error";
                resultDiv.innerHTML = `<div>❌ 查询失败：${translateError(errData.error)}</div>`;
            } catch (e) {
                showToast("服务器异常或网络错误", true);
            }
            return;
        }

        const data = await response.json();
        resultDiv.style.display = "block";
        resultDiv.className = "result";
        const fullShortUrl = window.location.origin + "/" + data.code;

        resultDiv.innerHTML = `
            <div style="display: flex; align-items: flex-start; gap: 8px; margin-bottom: 15px; flex-wrap: wrap;">
                <div style="flex: 0 1 auto; min-width: 0; word-break: break-all; line-height: 1.6;">
                    <b>完整短链:</b> <a href="${fullShortUrl}" target="_blank" style="font-size: 1.05rem;">${fullShortUrl}</a>
                </div>
                <button onclick="copyText('${fullShortUrl}', this)" style="flex-shrink: 0; width: auto; padding: 4px 12px; font-size: 0.85rem; background: #10B981; color: white; border: none; border-radius: 4px; cursor: pointer; margin-top: 2px;">复制</button>
            </div>
            <p><b>短码:</b> ${data.code}</p>
            <p><b>原始链接:</b> <a href="${data.url}" target="_blank" style="font-size: 1rem;">${data.url}</a></p>
            <p><b>点击次数:</b> <span style="font-size:1.2rem; color:#E11D48; font-weight:bold;">${data.click_count}</span></p>
            <p><b>创建时间:</b> ${new Date(data.created_at).toLocaleString()}</p>`;
    } catch (e) {
        if (e && e.status === 401) return;
        console.error(e);
        showToast("网络请求失败！", true);
    }
}

// 加载「我的短链」列表
async function loadMyLinks() {
    const wrap = document.getElementById("myLinks");
    if (!wrap) return;
    try {
        const res = await apiRequest("/links/my_links", { method: "GET" });
        const data = await res.json();
        const links = data.links || [];

        if (links.length === 0) {
            wrap.innerHTML = '<p class="empty-tip">你还没有创建任何短链，快去上方生成一个吧～</p>';
            return;
        }

        const rows = links.map(l => {
            const full = window.location.origin + "/" + l.code;
            const exp = l.expires_at ? new Date(l.expires_at).toLocaleString() : "永久";
            const expired = l.expires_at && new Date(l.expires_at).getTime() < Date.now();
            const status = expired
                ? '<span style="color:#EF4444;font-weight:600;">已过期</span>'
                : '<span style="color:#10B981;font-weight:600;">有效</span>';
            return `<tr>
                <td>
                    <a href="${full}" target="_blank" class="short-link">${full}</a>
                    <button class="btn-copy" onclick="copyText('${full}', this)">复制</button>
                </td>
                <td class="url-cell" title="${l.url}"><a href="${l.url}" target="_blank">${l.url}</a></td>
                <td>${l.click_count}</td>
                <td>${new Date(l.created_at).toLocaleString()}</td>
                <td>${exp}</td>
                <td>${status}</td>
                <td><button class="btn-del" onclick="deleteLink('${l.code}', this)">删除</button></td>
            </tr>`;
        }).join("");

        wrap.innerHTML = `<table class="links-table">
            <thead><tr><th>短链</th><th>原始链接</th><th>点击</th><th>创建时间</th><th>过期</th><th>状态</th><th>操作</th></tr></thead>
            <tbody>${rows}</tbody>
        </table>`;
    } catch (e) {
        if (e && e.status === 401) return;
        wrap.innerHTML = '<p class="empty-tip">加载失败，请刷新重试</p>';
    }
}

// 删除一条短链
async function deleteLink(code, btn) {
    if (!confirm(`确定删除短链「${code}」吗？此操作不可恢复。`)) return;
    try {
        const res = await apiRequest(`/links/${encodeURIComponent(code)}`, { method: "DELETE" });
        if (res.status === 204 || res.ok) {
            showToast("删除成功");
            loadMyLinks();
        } else {
            const d = await res.json().catch(() => ({}));
            showToast(translateError(d.error), true);
        }
    } catch (e) {
        if (e && e.status === 401) return;
        showToast("网络请求失败", true);
    }
}
