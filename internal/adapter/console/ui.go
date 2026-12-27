package console

const consoleHTML = `<!DOCTYPE html>
<html lang="vi">
<head>
  <meta charset="UTF-8" />
  <meta name="viewport" content="width=device-width, initial-scale=1.0" />
  <title>File &amp; Media Service Console</title>
  <style>
    :root {
      --bg: #0b0f19; --surface: #121826; --surface-2: #1a2235;
      --border: #263149; --text: #e6edf7; --muted: #8b9bb4;
      --accent: #3b82f6; --accent-hover: #2563eb;
      --green: #10b981; --amber: #f59e0b; --red: #ef4444;
    }
    * { box-sizing: border-box; margin: 0; padding: 0; }
    body { font-family: -apple-system, BlinkMacSystemFont, "Segoe UI", Roboto, Inter, sans-serif; background: var(--bg); color: var(--text); line-height: 1.5; min-height: 100vh; }
    .hidden { display: none !important; }
    button { cursor: pointer; border: none; border-radius: 8px; font-weight: 600; font-size: 13px; padding: 8px 14px; transition: background 0.15s; }
    .btn-primary { background: var(--accent); color: #fff; }
    .btn-primary:hover { background: var(--accent-hover); }
    .btn-secondary { background: var(--surface-2); color: var(--text); border: 1px solid var(--border); }
    .btn-secondary:hover { background: #232d45; }
    .btn-danger { background: rgba(239,68,68,0.15); color: #fca5a5; border: 1px solid rgba(239,68,68,0.35); }
    .btn-sm { padding: 5px 10px; font-size: 12px; }
    input, select { width: 100%; background: #0d1320; color: var(--text); border: 1px solid var(--border); border-radius: 8px; padding: 9px 12px; font-size: 13px; outline: none; }
    input:focus, select:focus { border-color: var(--accent); }

    #login-screen { display: flex; align-items: center; justify-content: center; min-height: 100vh; padding: 20px; }
    .login-card { width: 100%; max-width: 420px; background: var(--surface); border: 1px solid var(--border); border-radius: 14px; padding: 32px; box-shadow: 0 20px 50px rgba(0,0,0,0.4); }
    .login-card h1 { font-size: 20px; margin-bottom: 6px; }
    .login-card p { color: var(--muted); font-size: 13px; margin-bottom: 20px; }
    .form-group { margin-bottom: 13px; }
    .form-group label { display: block; font-size: 12px; color: var(--muted); margin-bottom: 5px; font-weight: 500; }

    header { background: var(--surface); border-bottom: 1px solid var(--border); padding: 14px 24px; display: flex; align-items: center; justify-content: space-between; gap: 16px; flex-wrap: wrap; }
    .brand { display: flex; align-items: center; gap: 10px; font-weight: 700; font-size: 16px; }
    .brand-dot { width: 10px; height: 10px; border-radius: 50%; background: var(--green); box-shadow: 0 0 10px var(--green); }
    .nav-tabs { display: flex; gap: 8px; flex-wrap: wrap; }
    .nav-tab { background: transparent; color: var(--muted); padding: 8px 14px; border-radius: 8px; }
    .nav-tab.active { background: var(--surface-2); color: var(--text); border: 1px solid var(--border); }
    main { max-width: 1280px; margin: 0 auto; padding: 24px; }

    .kpi-grid { display: grid; grid-template-columns: repeat(auto-fit, minmax(190px, 1fr)); gap: 14px; margin-bottom: 22px; }
    .kpi-card { background: var(--surface); border: 1px solid var(--border); border-radius: 12px; padding: 16px 18px; }
    .kpi-label { font-size: 12px; color: var(--muted); margin-bottom: 6px; }
    .kpi-val { font-size: 24px; font-weight: 700; }

    .panel { background: var(--surface); border: 1px solid var(--border); border-radius: 12px; padding: 18px; margin-bottom: 20px; }
    .toolbar { display: flex; gap: 10px; flex-wrap: wrap; align-items: center; justify-content: space-between; margin-bottom: 16px; }
    .toolbar-left { display: flex; gap: 10px; flex-wrap: wrap; flex: 1; }
    .toolbar-left input { max-width: 260px; }
    .toolbar-left select { max-width: 150px; }

    table { width: 100%; border-collapse: collapse; font-size: 13px; }
    th, td { text-align: left; padding: 11px 12px; border-bottom: 1px solid var(--border); }
    th { color: var(--muted); font-weight: 600; font-size: 12px; text-transform: uppercase; letter-spacing: 0.04em; }
    tr:hover td { background: rgba(255,255,255,0.02); }
    .mono { font-family: ui-monospace, SFMono-Regular, Menlo, Consolas, monospace; font-size: 12px; }

    .badge { display: inline-block; padding: 3px 8px; border-radius: 999px; font-size: 11px; font-weight: 700; }
    .st-READY { background: rgba(16,185,129,0.16); color: #34d399; }
    .st-PENDING { background: rgba(245,158,11,0.16); color: #fbbf24; }
    .st-EXPIRED, .st-DELETED { background: rgba(239,68,68,0.16); color: #f87171; }

    .provider-grid { display: grid; grid-template-columns: repeat(auto-fit, minmax(380px, 1fr)); gap: 18px; }
    .provider-card { background: var(--surface); border: 1px solid var(--border); border-radius: 12px; padding: 20px; }
    .provider-head { display: flex; align-items: center; justify-content: space-between; margin-bottom: 14px; flex-wrap: wrap; gap: 8px; }
    .provider-title { font-size: 16px; font-weight: 700; }
    .toggle-row { display: flex; align-items: center; gap: 8px; font-size: 13px; }
    .toggle-row input[type=checkbox] { width: 16px; height: 16px; }

    .modal-backdrop { position: fixed; inset: 0; background: rgba(0,0,0,0.65); display: flex; align-items: center; justify-content: center; padding: 20px; z-index: 50; }
    .modal { width: 100%; max-width: 580px; max-height: 90vh; overflow-y: auto; background: var(--surface); border: 1px solid var(--border); border-radius: 14px; padding: 22px; }
    .modal-head { display: flex; justify-content: space-between; align-items: center; margin-bottom: 16px; }
    pre { background: #0d1320; border: 1px solid var(--border); border-radius: 8px; padding: 12px; overflow-x: auto; font-size: 12px; color: #cbd5e1; }
    .toast { position: fixed; right: 20px; bottom: 20px; background: var(--surface-2); border: 1px solid var(--border); color: var(--text); padding: 11px 16px; border-radius: 10px; font-size: 13px; box-shadow: 0 10px 30px rgba(0,0,0,0.4); z-index: 100; }
  </style>
</head>
<body>
  <div id="login-screen">
    <div class="login-card">
      <h1>File &amp; Media Console</h1>
      <p>Đăng nhập bằng <code>X-API-Key</code> để quản lý files, test Presigned Upload và cấu hình <strong>Cloudflare R2</strong> / <strong>Supabase Storage</strong>.</p>
      <div class="form-group">
        <label>API Key (từ biến môi trường API_KEYS)</label>
        <input id="login-key" type="password" placeholder="Nhập API key..." />
      </div>
      <div id="login-err" style="color:#f87171;font-size:12px;margin-bottom:10px;" class="hidden"></div>
      <button class="btn-primary" style="width:100%" onclick="login()">Đăng nhập Console</button>
    </div>
  </div>

  <div id="app-shell" class="hidden">
    <header>
      <div class="brand">
        <span class="brand-dot"></span>
        <span>File &amp; Media Console</span>
        <span id="schema-badge" class="badge st-READY" style="font-weight:600">schema: files</span>
      </div>
      <div class="nav-tabs">
        <button class="nav-tab active" data-tab="files" onclick="switchTab('files')">Quản lý Files</button>
        <button class="nav-tab" data-tab="providers" onclick="switchTab('providers')">Cổng nhập Key Storage</button>
        <button class="nav-tab" data-tab="mcp" onclick="switchTab('mcp')">MCP &amp; Tích hợp</button>
      </div>
      <button class="btn-secondary btn-sm" onclick="logout()">Đăng xuất</button>
    </header>

    <main>
      <!-- TAB 1: Files -->
      <section id="tab-files">
        <div class="kpi-grid">
          <div class="kpi-card"><div class="kpi-label">Tổng Files</div><div class="kpi-val" id="kpi-total">0</div></div>
          <div class="kpi-card"><div class="kpi-label">Sẵn sàng (READY)</div><div class="kpi-val" style="color:var(--green)" id="kpi-ready">0</div></div>
          <div class="kpi-card"><div class="kpi-label">Đang chờ (PENDING)</div><div class="kpi-val" style="color:var(--amber)" id="kpi-pending">0</div></div>
          <div class="kpi-card"><div class="kpi-label">Hết hạn / Đã xóa</div><div class="kpi-val" style="color:var(--red)" id="kpi-dead">0</div></div>
          <div class="kpi-card"><div class="kpi-label">Tổng dung lượng READY</div><div class="kpi-val" style="font-size:18px" id="kpi-size">0 KB</div></div>
        </div>

        <div class="panel">
          <div class="toolbar">
            <div class="toolbar-left">
              <input id="f-search" placeholder="Tìm theo File ID, tên file, object key..." onkeydown="if(event.key==='Enter') loadFiles()" />
              <select id="f-status" onchange="loadFiles()">
                <option value="">Tất cả trạng thái</option>
                <option value="READY">READY</option>
                <option value="PENDING">PENDING</option>
                <option value="EXPIRED">EXPIRED</option>
                <option value="DELETED">DELETED</option>
              </select>
              <select id="f-provider" onchange="loadFiles()">
                <option value="">Tất cả Storage</option>
                <option value="r2">Cloudflare R2</option>
                <option value="supabase">Supabase Storage</option>
              </select>
              <button class="btn-secondary" onclick="loadFiles()">Làm mới</button>
              <button class="btn-secondary" onclick="runCleanup()">Dọn file PENDING &gt; 24h</button>
            </div>
            <button class="btn-primary" onclick="openUploadModal()">+ Upload Direct-to-Storage</button>
          </div>
          <div style="overflow-x:auto">
            <table>
              <thead>
                <tr>
                  <th>File ID</th>
                  <th>Tên gốc</th>
                  <th>Storage / Bucket</th>
                  <th>MIME / Size</th>
                  <th>Visibility</th>
                  <th>Trạng thái</th>
                  <th>Thao tác</th>
                </tr>
              </thead>
              <tbody id="files-tbody">
                <tr><td colspan="7" style="text-align:center;color:var(--muted)">Đang tải...</td></tr>
              </tbody>
            </table>
          </div>
        </div>
      </section>

      <!-- TAB 2: Storage Providers -->
      <section id="tab-providers" class="hidden">
        <div style="margin-bottom:16px;color:var(--muted);font-size:13px;">
          Cấu hình <strong>Cloudflare R2</strong> (S3-compatible, region <code>auto</code>) và <strong>Supabase Storage</strong> (REST API với Service Role Key). Bạn có thể bật cả 2 cùng lúc để file cũ trên Supabase và file mới trên R2 chạy song song, và chuyển Default Provider ngay lập tức không cần restart Render.
        </div>
        <div id="provider-grid" class="provider-grid"></div>
      </section>

      <!-- TAB 3: MCP -->
      <section id="tab-mcp" class="hidden">
        <div class="panel">
          <h3 style="margin-bottom:10px;">Kết nối AI Agent qua Streamable HTTP MCP</h3>
          <pre id="mcp-snippet"></pre>
        </div>
        <div class="panel">
          <h3 style="margin-bottom:10px;">Luồng Upload Direct-to-Storage (Presign → PUT → Confirm)</h3>
          <pre id="curl-snippet"></pre>
        </div>
      </section>
    </main>
  </div>

  <!-- Direct Upload Modal -->
  <div id="upload-modal" class="modal-backdrop hidden">
    <div class="modal">
      <div class="modal-head">
        <h3>Test Direct Upload (Presigned URL)</h3>
        <button class="btn-secondary btn-sm" onclick="closeModal('upload-modal')">Đóng</button>
      </div>
      <div class="form-group">
        <label>Chọn File</label>
        <input id="up-file" type="file" />
      </div>
      <div class="form-group">
        <label>Storage Provider</label>
        <select id="up-provider">
          <option value="">Mặc định (Default Provider)</option>
          <option value="supabase">Supabase Storage</option>
          <option value="r2">Cloudflare R2</option>
        </select>
      </div>
      <div class="form-group">
        <label>Visibility</label>
        <select id="up-visibility">
          <option value="PUBLIC">PUBLIC</option>
          <option value="PRIVATE">PRIVATE (Signed Download URL)</option>
        </select>
      </div>
      <div class="form-group">
        <label>Tenant ID</label>
        <input id="up-tenant" value="default" />
      </div>
      <button class="btn-primary" style="width:100%" onclick="doDirectUpload()">1. Presign → 2. PUT trực tiếp → 3. Confirm</button>
    </div>
  </div>

  <div id="toast" class="toast hidden"></div>

  <script>
    const PROVIDER_META = {
      r2: {
        title: "Cloudflare R2 (S3-Compatible, region=auto)",
        fields: [
          { key: "account_id", label: "Cloudflare Account ID", secret: false },
          { key: "endpoint", label: "Custom Endpoint (tuỳ chọn, mặc định https://<account_id>.r2.cloudflarestorage.com)", secret: false },
          { key: "access_key_id", label: "R2 Access Key ID", secret: false },
          { key: "secret_access_key", label: "R2 Secret Access Key", secret: true },
          { key: "bucket", label: "Default Bucket Name", secret: false },
          { key: "public_base_url", label: "Public CDN Custom Domain (e.g. https://cdn.example.com)", secret: false }
        ]
      },
      supabase: {
        title: "Supabase Storage (Native REST API)",
        fields: [
          { key: "project_url", label: "Supabase Project URL (https://<ref>.supabase.co)", secret: false },
          { key: "service_role_key", label: "Supabase Service Role Key", secret: true },
          { key: "bucket", label: "Default Bucket Name (e.g. media)", secret: false }
        ]
      }
    };

    let apiKey = sessionStorage.getItem("file_api_key") || "";
    let overviewData = null;

    function toast(msg) {
      const el = document.getElementById("toast");
      el.textContent = msg;
      el.classList.remove("hidden");
      setTimeout(() => el.classList.add("hidden"), 3500);
    }

    function escHTML(s) {
      return String(s ?? "")
        .replace(/&/g, "&amp;")
        .replace(/</g, "&lt;")
        .replace(/>/g, "&gt;")
        .replace(/"/g, "&quot;")
        .replace(/'/g, "&#39;");
    }

    function fmtBytes(b) {
      if (!b) return "0 B";
      const units = ["B", "KB", "MB", "GB"];
      let i = 0; let v = b;
      while (v >= 1024 && i < units.length - 1) { v /= 1024; i++; }
      return v.toFixed(i === 0 ? 0 : 1) + " " + units[i];
    }

    async function apiFetch(url, opts = {}) {
      const headers = Object.assign({ "X-API-Key": apiKey }, opts.headers || {});
      const res = await fetch(url, Object.assign({}, opts, { headers }));
      const data = await res.json().catch(() => ({}));
      if (!res.ok) throw new Error(data.error?.message || data.error || ("HTTP " + res.status));
      return data;
    }

    async function login() {
      const key = document.getElementById("login-key").value.trim();
      const errEl = document.getElementById("login-err");
      errEl.classList.add("hidden");
      if (!key) { errEl.textContent = "Vui lòng nhập API Key"; errEl.classList.remove("hidden"); return; }
      apiKey = key;
      try {
        await loadOverview();
        sessionStorage.setItem("file_api_key", apiKey);
        document.getElementById("login-screen").classList.add("hidden");
        document.getElementById("app-shell").classList.remove("hidden");
        loadFiles(); loadProviders();
      } catch (e) {
        apiKey = "";
        errEl.textContent = "Đăng nhập thất bại: " + e.message;
        errEl.classList.remove("hidden");
      }
    }

    function logout() { sessionStorage.removeItem("file_api_key"); location.reload(); }

    function switchTab(name) {
      ["files", "providers", "mcp"].forEach(t => document.getElementById("tab-" + t).classList.toggle("hidden", t !== name));
      document.querySelectorAll(".nav-tab").forEach(btn => btn.classList.toggle("active", btn.dataset.tab === name));
      if (name === "files") { loadOverview(); loadFiles(); }
      if (name === "providers") loadProviders();
      if (name === "mcp") renderMCPSnippets();
    }

    async function loadOverview() {
      overviewData = await apiFetch("/console/api/overview");
      document.getElementById("schema-badge").textContent = "schema: " + (overviewData.db_schema || "files");
      const st = overviewData.stats || {};
      document.getElementById("kpi-total").textContent = st.total_count || 0;
      document.getElementById("kpi-ready").textContent = st.ready_count || 0;
      document.getElementById("kpi-pending").textContent = st.pending_count || 0;
      document.getElementById("kpi-dead").textContent = (st.expired_count || 0) + (st.deleted_count || 0);
      document.getElementById("kpi-size").textContent = fmtBytes(st.total_size_bytes || 0);
      renderMCPSnippets();
    }

    async function loadFiles() {
      const qs = new URLSearchParams();
      const s = document.getElementById("f-search").value.trim();
      const st = document.getElementById("f-status").value;
      const p = document.getElementById("f-provider").value;
      if (s) qs.set("search", s);
      if (st) qs.set("status", st);
      if (p) qs.set("provider", p);
      try {
        const data = await apiFetch("/console/api/files?" + qs.toString());
        const tbody = document.getElementById("files-tbody");
        if (!data.items || data.items.length === 0) {
          tbody.innerHTML = '<tr><td colspan="7" style="text-align:center;color:var(--muted);padding:24px;">Chưa có file nào.</td></tr>';
          return;
        }
        tbody.innerHTML = data.items.map(f => ` + "`" + `<tr>
          <td class="mono">${escHTML(f.id)}</td>
          <td><div>${escHTML(f.original_filename)}</div><div class="mono" style="color:var(--muted);font-size:11px">${escHTML(f.object_key)}</div></td>
          <td><strong style="text-transform:uppercase">${escHTML(f.provider)}</strong> / ${escHTML(f.bucket)}</td>
          <td><div>${escHTML(f.mime_type)}</div><div style="color:var(--muted);font-size:12px">${fmtBytes(f.actual_size_bytes || f.size_bytes)}</div></td>
          <td>${escHTML(f.visibility)}</td>
          <td><span class="badge st-${escHTML(f.status)}">${escHTML(f.status)}</span></td>
          <td style="display:flex;gap:6px;flex-wrap:wrap">
            ${f.status === "READY" ? ` + "`<button class=\"btn-secondary btn-sm\" data-action=\"open\" data-id=\"${escHTML(f.id)}\">Lấy URL</button>`" + ` : ""}
            ${f.status !== "DELETED" ? ` + "`<button class=\"btn-danger btn-sm\" data-action=\"delete\" data-id=\"${escHTML(f.id)}\">Xóa</button>`" + ` : ""}
          </td>
        </tr>` + "`" + `).join("");
      } catch (e) { toast("Lỗi tải files: " + e.message); }
    }

    document.getElementById("files-tbody").addEventListener("click", (ev) => {
      const btn = ev.target.closest("button[data-action][data-id]");
      if (!btn) return;
      if (btn.dataset.action === "open") openFileURL(btn.dataset.id);
      if (btn.dataset.action === "delete") deleteFile(btn.dataset.id);
    });

    async function openFileURL(id) {
      try {
        const res = await apiFetch("/api/v1/files/" + encodeURIComponent(id) + "/url");
        window.open(res.url, "_blank", "noopener,noreferrer");
      } catch (e) { toast("Lỗi lấy URL: " + e.message); }
    }

    async function deleteFile(id) {
      if (!confirm("Xóa file " + id + " khỏi storage và soft-delete trong DB?")) return;
      try {
        await apiFetch("/api/v1/files/" + encodeURIComponent(id), { method: "DELETE" });
        toast("Đã xóa file " + id);
        loadOverview(); loadFiles();
      } catch (e) { toast("Xóa lỗi: " + e.message); }
    }

    async function runCleanup() {
      try {
        const res = await apiFetch("/api/v1/internal/cleanup-pending", { method: "POST" });
        toast("Cleanup xong: quét " + res.scanned + ", đánh dấu EXPIRED " + res.expired);
        loadOverview(); loadFiles();
      } catch (e) { toast("Cleanup lỗi: " + e.message); }
    }

    async function loadProviders() {
      try {
        const data = await apiFetch("/console/api/providers");
        const grid = document.getElementById("provider-grid");
        grid.innerHTML = (data.providers || []).map(p => {
          const meta = PROVIDER_META[p.provider] || { title: p.provider, fields: [] };
          const fieldsHTML = meta.fields.map(f => {
            const val = (p.config && p.config[f.key]) || "";
            return ` + "`" + `<div class="form-group">
              <label>${escHTML(f.label)}</label>
              <input id="prov-${escHTML(p.provider)}-${escHTML(f.key)}" type="${f.secret ? "password" : "text"}" value="${escHTML(val)}" placeholder="${f.secret ? "Nhập secret mới (để trống nếu giữ nguyên)" : ""}" />
            </div>` + "`" + `;
          }).join("");
          return ` + "`" + `<div class="provider-card">
            <div class="provider-head">
              <div class="provider-title">${escHTML(meta.title)}</div>
              <div style="display:flex;gap:14px">
                <label class="toggle-row"><input id="prov-${escHTML(p.provider)}-enabled" type="checkbox" ${p.enabled ? "checked" : ""} /><span>Bật</span></label>
                <label class="toggle-row"><input id="prov-${escHTML(p.provider)}-default" type="checkbox" ${p.is_default ? "checked" : ""} /><span>Mặc định</span></label>
              </div>
            </div>
            ${fieldsHTML}
            <button class="btn-primary" style="width:100%" data-save-provider="${escHTML(p.provider)}">Lưu &amp; Hot-Reload ${escHTML(p.provider.toUpperCase())}</button>
          </div>` + "`" + `;
        }).join("");
      } catch (e) { toast("Lỗi tải storage providers: " + e.message); }
    }

    document.getElementById("provider-grid").addEventListener("click", (ev) => {
      const btn = ev.target.closest("button[data-save-provider]");
      if (!btn) return;
      saveProvider(btn.dataset.saveProvider);
    });

    async function saveProvider(name) {
      const meta = PROVIDER_META[name];
      const enabled = document.getElementById("prov-" + name + "-enabled").checked;
      const is_default = document.getElementById("prov-" + name + "-default").checked;
      const cfg = {};
      meta.fields.forEach(f => { cfg[f.key] = document.getElementById("prov-" + name + "-" + f.key).value.trim(); });
      try {
        await apiFetch("/console/api/providers/" + name, {
          method: "PUT",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify({ enabled, is_default, config: cfg })
        });
        toast("Đã lưu & hot-reload " + name.toUpperCase() + " thành công!");
        loadProviders(); loadOverview();
      } catch (e) { toast("Lỗi lưu " + name + ": " + e.message); }
    }

    function openUploadModal() { document.getElementById("upload-modal").classList.remove("hidden"); }
    function closeModal(id) { document.getElementById(id).classList.add("hidden"); }

    async function doDirectUpload() {
      const fileInput = document.getElementById("up-file");
      const file = fileInput.files[0];
      if (!file) { toast("Vui lòng chọn file"); return; }
      try {
        const presign = await apiFetch("/api/v1/files/presign-upload", {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify({
            filename: file.name,
            mime_type: file.type || "application/octet-stream",
            size_bytes: file.size,
            visibility: document.getElementById("up-visibility").value,
            provider: document.getElementById("up-provider").value,
            tenant_id: document.getElementById("up-tenant").value.trim() || "default"
          })
        });
        const putRes = await fetch(presign.upload_url, {
          method: presign.method || "PUT",
          headers: presign.headers || {},
          body: file
        });
        if (!putRes.ok) throw new Error("Direct upload HTTP " + putRes.status);
        await apiFetch("/api/v1/files/" + encodeURIComponent(presign.file_id) + "/confirm", { method: "POST" });
        closeModal("upload-modal");
        toast("Upload & Confirm thành công: " + presign.file_id);
        loadOverview(); loadFiles();
      } catch (e) { toast("Upload lỗi: " + e.message); }
    }

    function renderMCPSnippets() {
      const base = (overviewData && overviewData.app_url) || location.origin;
      document.getElementById("mcp-snippet").textContent = JSON.stringify({
        mcpServers: { "file-service": { url: base + "/mcp", headers: { "X-API-Key": apiKey || "<YOUR_API_KEY>" } } }
      }, null, 2);
      document.getElementById("curl-snippet").textContent =
        "# 1. Request Presigned Upload URL\n" +
        "curl -X POST " + base + "/api/v1/files/presign-upload \\\n" +
        "  -H 'Content-Type: application/json' -H 'X-API-Key: <YOUR_API_KEY>' \\\n" +
        "  -d '{\"filename\":\"avatar.png\",\"mime_type\":\"image/png\",\"size_bytes\":12345,\"visibility\":\"PUBLIC\"}'\n\n" +
        "# 2. Client PUTs bytes directly to upload_url (zero server RAM overhead)\n" +
        "# 3. Confirm upload -> server runs HeadObject & marks READY\n" +
        "curl -X POST " + base + "/api/v1/files/<file_id>/confirm -H 'X-API-Key: <YOUR_API_KEY>'";
    }

    if (apiKey) {
      document.getElementById("login-key").value = apiKey;
      login();
    }
  </script>
</body>
</html>
`
