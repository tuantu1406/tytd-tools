// Web điều khiển chung — giao diện (GĐ3). Bảng cài đặt vẽ từ /static/cai_dat.json (lấy từ chính giao diện bot cũ, lay_mau.py).
// Mọi chữ từ máy chủ đưa vào bằng textContent (không innerHTML).
"use strict";
const $ = (id) => document.getElementById(id);
const S = {
  toi: null, mau: null, md: null, acc: {}, cfg: {}, chon: new Set(), loc: "all", tim: "", tab: "hn", loai: "tv", sk_mo: {}, ws: null,
};

// ── tiện ích ──
function el(tag, thuoc = {}, ...con) {
  const e = document.createElement(tag);
  for (const [k, v] of Object.entries(thuoc)) {
    if (k === "class") e.className = v; else if (k === "text") e.textContent = v;
    else if (k.startsWith("on")) e.addEventListener(k.slice(2), v); else if (v !== undefined && v !== null && v !== false) e.setAttribute(k, v === true ? "" : v);
  }
  for (const c of con.flat()) if (c != null) e.append(c instanceof Node ? c : document.createTextNode(String(c)));
  return e;
}
// ── Telegram Mini App (mở từ nút 🌐 Mở Web Bot): initData để vào thẳng / nhớ đăng nhập; phiên dự phòng qua Bearer khi cookie bị chặn ──
const TG = window.Telegram && window.Telegram.WebApp && window.Telegram.WebApp.initData ? window.Telegram.WebApp : null;
if (TG) { try { TG.ready(); TG.expand(); TG.setHeaderColor && TG.setHeaderColor("secondary_bg_color");
  // (11/12) kéo bản đồ / bảng xuống KHÔNG để Telegram hiểu là vuốt thu nhỏ / đóng trang (Bot API 7.7+; bản Telegram cũ không có thì thôi)
  TG.disableVerticalSwipes && TG.disableVerticalSwipes(); } catch (_) {} }
const phien_tg = { lay: () => sessionStorage.getItem("phien_tg"), dat: (t) => t ? sessionStorage.setItem("phien_tg", t) : sessionStorage.removeItem("phien_tg") };
async function api(method, url, body) {
  const h = body !== undefined ? { "Content-Type": "application/json" } : {};
  if (phien_tg.lay()) h.Authorization = "Bearer " + phien_tg.lay();
  if (TG && body !== undefined && /^\/api\/auth\/(login|set-web-pw)$/.test(url)) body = Object.assign({ tg: true, init_data: TG.initData }, body);
  h["X-PD-Local"]="1"; const r = await fetch(url, { method, headers: h, body: body !== undefined ? JSON.stringify(body) : undefined, credentials: "same-origin" });
  let j = {}; try { j = await r.json(); } catch (_) {}
  if (r.status === 401 && !url.startsWith("/api/auth/login") && url !== "/api/auth/tg") { ve_vao(); throw new Error("chưa đăng nhập"); }
  if (!r.ok) throw new Error(j.loi || `lỗi ${r.status}`);
  if (j.phien) phien_tg.dat(j.phien);
  return j;
}
let _bao_t = 0;
function bao(s) { const b = $("bao"); b.textContent = s; b.classList.remove("an"); clearTimeout(_bao_t); _bao_t = setTimeout(() => b.classList.add("an"), 3500); }
function hoi(tieu_de, truong, ok = "OK") {          // hộp nhập: truong [{ma, nhan, kieu, gt, ds}] → Promise<object|null>
  return new Promise((xong) => {
    $("hop_td").textContent = tieu_de; $("hop_ok").textContent = ok;
    const noi = $("hop_noi"); noi.replaceChildren();
    const o = {};
    for (const t of truong) {
      let i;
      if (t.kieu === "chon") { i = el("select"); for (const [v, n] of t.ds) i.append(el("option", { value: v, text: n })); if (t.gt != null) i.value = t.gt; }
      else if (t.kieu === "vung") { i = el("textarea", { rows: "10" }); i.value = t.gt ?? ""; i.spellcheck = false; }
      else if (t.kieu === "ghi") { noi.append(el("div", { class: "ghi", text: t.nhan })); continue; }
      else if (t.kieu === "nhieu") {      // (11/12) dropdown tick nhiều: ds [[giá trị, tên]], gt = mảng giá trị đang chọn → kq là mảng
        const chon = new Set(t.gt || []); const tom = el("summary");
        const ve_tom = () => { const ten = t.ds.filter(([v]) => chon.has(v)).map(([, n]) => n); tom.textContent = ten.length ? `${ten.length} nhóm: ${ten.join(", ")}` : "— chưa chọn nhóm —"; };
        const ds = el("div", { class: "dd_ds" }, ...t.ds.map(([v, n]) => { const c = el("input", { type: "checkbox" }); c.checked = chon.has(v);
          c.onchange = () => { c.checked ? chon.add(v) : chon.delete(v); ve_tom(); };
          const ten = el("span", { text: n }); ten.onclick = () => { c.checked = !c.checked; c.onchange(); }; return el("div", { class: "dd_dong" }, c, ten); }));
        i = el("details", { class: "dd_tick" }, tom, ds); i._gt = () => t.ds.map(([v]) => v).filter((v) => chon.has(v)); ve_tom();
      }
      else i = el("input", { type: t.kieu || "text", value: t.gt ?? "", autocomplete: t.kieu === "password" ? "new-password" : "off" });
      // (12/12, người dùng) dropdown tick bọc trong <label> → bấm chữ phía trên / tên nhóm là trình duyệt tự bấm hộ ô tích ĐẦU TIÊN
      //   (nhóm 1 bị chọn). Dropdown bọc <div> cùng kiểu chữ; bấm ra ngoài thì đóng khung (bộ bắt click cuối file).
      o[t.ma] = i; noi.append(i._gt ? el("div", { class: "o_nhan" }, t.nhan, i) : el("label", {}, t.nhan, i));
    }
    const d = $("hop");
    // (12/12, người dùng: tạo nhóm bấm Enter là thoát) nút Huỷ đứng trước là nút gửi đầu tiên → Enter = Huỷ. Huỷ thành nút thường → Enter = OK.
    $("hop_huy").onclick = () => d.close("huy");
    d.onclose = () => { if (d.returnValue !== "ok") return xong(null); const kq = {}; for (const [k, i] of Object.entries(o)) kq[k] = i._gt ? i._gt() : i.value; xong(kq); };
    d.returnValue = ""; d.showModal();
  });
}
const quan_ly = () => S.toi && S.toi.loai !== "member";

// ── đăng nhập ──
function ve_vao() {
  if (S.ws) { S.ws.onclose = null; S.ws.close(); S.ws = null; }
  $("app").classList.add("an"); $("vao").classList.remove("an"); $("f_vao").classList.remove("an"); $("f_dat").classList.add("an");
  $("v_nho_o").classList.toggle("an", !TG);
}
const nho = () => TG && $("v_nho").checked;
$("f_vao").onsubmit = async (e) => {
  e.preventDefault(); $("v_loi").textContent = "";
  try {
    const j = await api("POST", "/api/auth/login", { user: $("v_user").value.trim(), pw: $("v_pw").value, nho: nho() });
    $("v_pw").value = "";
    if (j.can_dat_mk) { $("f_vao").classList.add("an"); $("f_dat").classList.remove("an"); $("d_pw").focus(); }
    else await mo_app();
  } catch (x) { $("v_loi").textContent = x.message; }
};
$("f_dat").onsubmit = async (e) => {
  e.preventDefault(); $("d_loi").textContent = "";
  if ($("d_pw").value !== $("d_pw2").value) { $("d_loi").textContent = "hai lần không khớp"; return; }
  try { await api("POST", "/api/auth/set-web-pw", { pw_moi: $("d_pw").value, nho: nho() }); $("d_pw").value = $("d_pw2").value = ""; await mo_app(); }
  catch (x) { $("d_loi").textContent = x.message; }
};
$("n_thoat").onclick = async () => {
  if (!confirm("Thoát web? Mọi phiên của tài khoản này bị đăng xuất và Telegram thôi nhớ đăng nhập.")) return;
  try { await api("POST", "/api/auth/logout", {}); } catch (_) {}
  phien_tg.dat(null); sessionStorage.setItem("tg_da_thu", "1"); ve_vao();
};
$("n_doimk").onclick = async () => {
  const kq = await hoi("🔑 Đổi mật khẩu web", [{ ma: "cu", nhan: "Mật khẩu web hiện tại", kieu: "password" }, { ma: "moi", nhan: "Mật khẩu web mới", kieu: "password" },
    { ma: "moi2", nhan: "Nhập lại", kieu: "password" }, { kieu: "ghi", nhan: "Các phiên đăng nhập khác của bạn sẽ bị đăng xuất." }], "Đổi");
  if (!kq) return; if (kq.moi !== kq.moi2) return bao("hai lần không khớp");
  try { await api("POST", "/api/auth/set-web-pw", { pw_cu: kq.cu, pw_moi: kq.moi }); bao("đã đổi mật khẩu web"); } catch (x) { bao(x.message); }
};

async function mo_app() {
  S.toi = await api("GET", "/api/auth/me");
  if (S.toi.can_dat_mk) { $("vao").classList.remove("an"); $("f_vao").classList.add("an"); $("f_dat").classList.remove("an"); return; }
  $("vao").classList.add("an"); $("app").classList.remove("an"); $("app").classList.add("pdready");
  $("t_ten").textContent = "TYTD · Cục bộ" + (false && S.toi.loai === "owner" ? " · Chủ quản" : S.toi.loai === "lead" ? "" : "");
  $("ql").classList.toggle("an", !quan_ly()); $("acc_khung").classList.toggle("an", quan_ly());
  $("nut_qt").classList.toggle("an", S.toi.loai !== "owner"); $("n_ql").classList.toggle("an", !quan_ly());
  $("nut_ba").classList.toggle("an", !quan_ly()); if (quan_ly() && !S._da_mo) { S._da_mo = true; S.tab = "ba"; S.ba.nhom = (cac_the()[0] || [""])[0]; }
  // cửa sổ máy farm: vào bằng mã của exe → không đổi MK / thoát web; có dải trạng thái máy
  $("n_doimk").classList.toggle("an", true); $("n_thoat").classList.toggle("an", true); $("may_tt").classList.toggle("an", !S.toi.may); $("may_bot").classList.toggle("an", !S.toi.may);
  if (S.toi.may) nap_may();
  if (!S.mau) S.mau = localSchema(await (await fetch("/static/cai_dat.json")).json());
  try { S.md = await api("GET", "/api/acc/defaults"); } catch (_) { S.md = { tv: {}, clone: {} }; }
  const lg = $("n_loggap");
  if (lg) {
    try { const g = await api("GET", "/api/login-gap"); if (g && typeof g.sec === "number") lg.value = g.sec; } catch (_) {}
    lg.onchange = async () => {
      const v = parseFloat(lg.value);
      if (isNaN(v) || v < 0.2 || v > 60) { bao("Nhập số giây từ 0.2 đến 60"); return; }
      try {
        const res = await api("PUT", "/api/login-gap", { sec: v });
        if (res && typeof res.sec === "number") lg.value = res.sec;
        bao("Đã đặt giãn cách đăng nhập: " + lg.value + "s/acc");
      } catch (e) { bao(e.message || "Không lưu được giãn cách"); }
    };
  }
  try { S.pdEvents=(await api("GET","/api/su-kien/mo")).details||{}; } catch (_) {}
  const st = await api("GET", "/api/acc/status"); nhan_tt(st.acc);
  if (!quan_ly()) { const tk = Object.keys(S.acc)[0] || S.toi.user; S.chon = new Set([tk]); $("a_tk").value = tk; }
  else {
    if (!S._tich_nap) {            // (12/12) nhóm đang mở + dấu tích từng nhóm lần trước (theo tài khoản web, như Bot Thẳng)
      S._tich_nap = true;
      try { const t = await api("GET", "/api/me/tich"); S.tich_nhom = t.tich || {}; if (t.mo && cac_nhom().includes(t.mo)) S.ba.nhom = t.mo; } catch (_) {}
    }
    dong_bo_nhom();
    if (!S.chon.size && !(S.ba.nhom in S.tich_nhom)) { const dau = (S.thu_tu || []).find((a) => a.nhom_id === S.ba.nhom); if (dau) S.chon.add(dau.tk); }
  }
  noi_ws(); await nap_cfg(); ve_ds(); ve_noi(); chon_tab(S.tab); $("app").classList.remove("pdready");
}

// ── trạng thái trực tiếp ──
let resPending=false
function resSelection(){
 const all=chon_ds(S.loai),ids=all.filter(k=>S.acc[k]?.resourcesReady)
 return {ids,on:ids.filter(k=>S.acc[k].resourcesOn).length,skip:all.length-ids.length}
}
function paintResource(btn){
 if(!btn)return
 const {ids,on,skip}=resSelection()
 btn.disabled=resPending||!ids.length
 btn.className='ct'+(on===0?'':on===ids.length?' bat':' khac')
 btn.setAttribute('aria-checked',String(on>0))
 btn.title=on?'Tắt Tài nguyên cho nhóm đang chọn':'Bật Tài nguyên cho nhóm đang chọn'
 const status=btn.parentElement?.querySelector('.resState')
 if(status)status.textContent=resPending?'Đang gửi…':ids.length?on+'/'+ids.length+' đang bật'+(skip?' · bỏ qua '+skip+' ngoại tuyến':'')+(on?' · Bấm để tắt':''):'Chưa có tài khoản trực tuyến'
}
function syncResource(){paintResource(document.getElementById('pdResToggle'))}
async function flipResource(){
 const {ids,on}=resSelection()
 if(resPending||!ids.length)return
 const enable=on===0
 if(enable&&!confirm('Bật Tài nguyên cho '+ids.length+' tài khoản trực tuyến đã chọn? Dùng lượt và thể lực hiện có, không mua thêm. Chạy ngay và lặp sau 24 giờ trong phiên.'))return
 resPending=true;syncResource()
 try{
 const r=await api('PATCH','/api/acc/config',{tks:ids,patch:{pd_resources:enable}})
 const done=new Set(r.applied)
 for(const k of ids)if(S.acc[k]&&done.has(k))S.acc[k].resourcesOn=enable
 bao((enable?'Đã bật':'Đã tắt')+' Tài nguyên · '+done.size+'/'+ids.length)
 }catch(e){bao(e.message)}
 finally{resPending=false;syncResource()}
}
function nhan_tt(ds) {
  const moi = Object.create(null); for (const a of ds) moi[a.tk] = a; S.acc = moi; S.thu_tu = ds;      // thu_tu: giữ đúng thứ tự dòng như file nhóm (TK toàn số thì Object.values tự xếp lại)
  for (const tk of [...S.chon]) if (!moi[tk]) S.chon.delete(tk);syncResource();
}
function noi_ws() {
  if (S.ws) return;
  const ws = new WebSocket((location.protocol === "https:" ? "wss://" : "ws://") + location.host + "/ws/live" + (phien_tg.lay() ? "?t=" + encodeURIComponent(phien_tg.lay()) : "")); S.ws = ws;
  ws.onmessage = (e) => { const j = JSON.parse(e.data); if (j.loi) { bao(j.loi); ve_vao(); return; } if (j.acc) { nhan_tt(j.acc); ve_ds(); ve_dau(); if (S.tab === "ba") cap_nhat_ba(); } };
  ws.onopen = () => { S.ws_hong = 0; };
  ws.onclose = () => {
    S.ws = null; if ($("app").classList.contains("an")) return;
    // Quick Tunnel đổi link → link cũ chết hẳn: báo lấy link mới ở bot Telegram (nút 🌐 Mở Web Bot / lệnh /web)
    S.ws_hong = (S.ws_hong || 0) + 1;
    if (S.ws_hong === 3 && !/^(localhost|127\.)/.test(location.hostname)) bao("⚠ Mất kết nối — link web có thể đã đổi: mở lại bằng nút 🌐 Mở Web Bot trên Telegram (hoặc gõ /web)");
    setTimeout(noi_ws, 3000);
  };
}
function mau_tt(a) { if (!a) return ""; if (a.loi || /nơi khác|chỗ khác|bị đá|thất bại/i.test(a.trang_thai || "")) return "do"; /* (11/12) bị đăng nhập nơi khác = đỏ như Bot Thẳng */ if (a.online && !a.tam_dung) return "xanh"; if (a.dang_chay) return "vang"; return ""; }
function chu_tt(a) { if (!a) return "chưa chạy"; return a.trang_thai || (a.dang_chay ? (a.tam_dung ? "tạm dừng" : "đang chạy") : "chưa chạy"); }

// ── cột Quản lý ──
document.querySelectorAll(".loc button").forEach((b) => b.onclick = () => {
  S.loc = b.dataset.loc; document.querySelectorAll(".loc button").forEach((x) => x.classList.toggle("bat", x === b)); bo_tich_an();
});
$("ql_tim").oninput = (e) => { S.tim = e.target.value.trim().toLowerCase(); ve_ds(); };
$("n_ql").onclick = (e) => { e.stopPropagation(); $("ql").classList.toggle("mo_ra"); };
$("ql_dong").onclick = () => $("ql").classList.remove("mo_ra");
$("giua").addEventListener("click", () => $("ql").classList.remove("mo_ra"));      // điện thoại: chạm ra ngoài thì đóng danh sách
// (12/12, người dùng — như Bot Thẳng) mỗi lúc mở 1 nhóm (S.ba.nhom, chung cho cột Quản lý + Bảng acc). Dấu tích RIÊNG từng nhóm:
// chỉ acc tích của nhóm đang mở được tính (cài đặt / lệnh / hẹn); chuyển nhóm vẫn nhớ; lưu theo tài khoản web (/api/me/tich).
S.tich_nhom = {};
function cac_nhom() { return cac_the().map((x) => x[0]); }
function dong_bo_nhom() {             // S.ba.nhom vừa đổi (tab / ô chọn nhóm / tạo, xoá nhóm) → cất dấu tích nhóm cũ, lấy dấu tích nhóm mới
  if (!quan_ly()) return;
  const ns = cac_nhom();
  if (!ns.includes(S.ba.nhom)) S.ba.nhom = ns[0] || "";
  if (S._nhom_tich === S.ba.nhom) return;
  const cu = S._nhom_tich;
  if (cu && ns.includes(cu)) {
    const tks = [...S.chon].filter((tk) => S.acc[tk] && S.acc[tk].nhom_id === cu); S.tich_nhom[cu] = tks;
    api("PUT", "/api/me/tich", { nhom: cu, tks }).catch(() => {});
  }
  S._nhom_tich = S.ba.nhom;
  S.chon = new Set((S.tich_nhom[S.ba.nhom] || []).filter((tk) => S.acc[tk] && S.acc[tk].nhom_id === S.ba.nhom));
}
function mo_nhom(id) {
  if (!quan_ly() || id === S.ba.nhom) return;
  S.ba.nhom = id; S.ba.vung = null; S.ba.dang = [0, 0];
  dong_bo_nhom(); luu_tich(true); doi_chon(); if (S.tab === "ba") ve_ba();
}
let _lt_t = 0, _lt_cu = "";
function luu_tich(ngay) {             // nhóm đang mở / dấu tích đổi → lưu máy chủ (gom 0,8 s; không đổi thì không gửi)
  clearTimeout(_lt_t);
  _lt_t = setTimeout(async () => {
    if (!S.toi || !quan_ly() || !S.ba.nhom) return;
    const tks = [...S.chon].filter((tk) => S.acc[tk] && S.acc[tk].nhom_id === S.ba.nhom).sort(), k = S.ba.nhom + "|" + tks.join(",");
    if (k === _lt_cu) return;
    _lt_cu = k; S.tich_nhom[S.ba.nhom] = tks;
    try { await api("PUT", "/api/me/tich", { mo: S.ba.nhom, nhom: S.ba.nhom, tks }); } catch (_) { _lt_cu = ""; }
  }, ngay ? 0 : 800);
}
setInterval(() => { if (S.toi && quan_ly() && S._tich_nap) luu_tich(); }, 1500);    // mọi chỗ đổi dấu tích (cột Quản lý, Bảng acc, kéo vùng…) đều được lưu
// (11/12, người dùng) ẩn nhóm / loại ở bộ lọc = không chọn acc của nhóm / loại đó nữa (như Bảng acc) — ô tìm chữ không bỏ tích
function bo_tich_an() {
  let bo = 0;
  for (const tk of [...S.chon]) { const a = S.acc[tk];
    if (!a || (S.loc !== "all" && a.loai !== S.loc) || (quan_ly() && a.nhom_id !== S.ba.nhom)) { S.chon.delete(tk); bo++; } }
  if (bo) doi_chon(); else ve_ds();
}
function ve_loc_nhom() {              // (12/12) ô chọn 1 nhóm (không còn "tất cả"), dùng chung với tab nhóm của Bảng acc
  const d = $("ql_nhom_ds");
  d.replaceChildren(...cac_the().map(([n, ten]) => el("label", { class: n === S.ba.nhom ? "dang_mo" : "",
    onclick: (e) => { e.preventDefault(); $("ql_nhom").open = false; mo_nhom(n); } }, el("span", { text: (n === S.ba.nhom ? "● " : "○ ") + ten }))));
  $("ql_nhom").querySelector("summary").textContent = "🏯 Nhóm: " + (S.ba.nhom ? ten_nhom(S.ba.nhom) : "—");
}
document.addEventListener("click", (e) => { const q = $("ql_nhom"); if (q && q.open && !q.contains(e.target)) q.open = false; });
function ds_hien() {             // giữ thứ tự dòng như bảng acc (thu_tu); lọc loại / nhóm / tìm
  return (S.thu_tu || Object.values(S.acc)).filter((a) => S.acc[a.tk] && (S.loc === "all" || a.loai === S.loc) && (!quan_ly() || a.nhom_id === S.ba.nhom) &&
    (!S.tim || a.tk.toLowerCase().includes(S.tim) || (a.ten_nv || "").toLowerCase().includes(S.tim)||(a.ten_bang||"").toLowerCase().includes(S.tim)||(a.id_bang||"").includes(S.tim))).map((a) => S.acc[a.tk]);
}
async function tich_nhanh(ds) {      // đã tích hết → bỏ hết; chưa → tích hết
  const het = ds.length && ds.every((a) => S.chon.has(a.tk));
  for (const a of ds) het ? S.chon.delete(a.tk) : S.chon.add(a.tk);
  await doi_chon();
}
function nut_tich(chu, ds, tieu) {
  const het = ds.length && ds.every((a) => S.chon.has(a.tk));
  return el("button", { class: "tich_nhanh" + (het ? " bat" : ""), text: (het ? "☑ " : "☐ ") + chu, title: tieu + (het ? " — bấm để bỏ tích" : " — bấm để tích hết"),
                        onclick: (e) => { e.preventDefault(); e.stopPropagation(); tich_nhanh(ds); } });
}
$("ql_het").onchange = async (e) => { const ds = ds_hien(); if (e.target.checked) ds.forEach((a) => S.chon.add(a.tk)); else ds.forEach((a) => S.chon.delete(a.tk)); await doi_chon(); };
function ve_ds() {
  if (!quan_ly()) { ve_dau(); return; }
  dong_bo_nhom(); ve_loc_nhom();
  const k = $("ql_ds"), ds = ds_hien(); k.replaceChildren();
  const theo = new Map(); for (const a of ds) { if (!theo.has(a.nhom_id)) theo.set(a.nhom_id, { tv: [], clone: [] }); theo.get(a.nhom_id)[a.loai === "tv" ? "tv" : "clone"].push(a); }
  for (const [n, g] of theo) {        // mỗi nhóm: trên Thành viên, dưới Clone; nút tích nhanh cả nhóm / thành viên / clone
    k.append(el("div", { class: "nhom" }, el("span", { class: "ten_n", text: "Nhóm " + ten_nhom(n) }), nut_tich("cả nhóm", [...g.tv, ...g.clone], "tích cả nhóm")));
    for (const [loai, ten] of [["tv", "👤 Thành viên"], ["clone", "🤖 Clone"]]) {
      if (!g[loai].length) continue;
      k.append(el("div", { class: "phan" }, el("span", { class: "ten_n", text: `${ten} (${g[loai].length})` }), nut_tich(loai === "tv" ? "thành viên" : "clone", g[loai], `tích ${ten.slice(3)} của nhóm`)));
      for (const a of g[loai]) ve_dong_ds(k, a);
    }
  }
  $("ql_het").checked = ds.length > 0 && ds.every((a) => S.chon.has(a.tk));
  $("ql_dem").textContent = `(${S.chon.size} đang chọn)`;
  ve_dau();
}
function ve_dong_ds(k, a) {
    const cb = el("input", { type: "checkbox" }); cb.checked = S.chon.has(a.tk);
    cb.onchange = async () => { cb.checked ? S.chon.add(a.tk) : S.chon.delete(a.tk); await doi_chon(); };
    k.append(el("label", { class: S.chon.has(a.tk) ? "chon" : "" }, cb, el("span", { class: "cham " + mau_tt(a) }),
      el("span", { text: a.ten_nv || a.tk }), el("span", { class: "tt " + mau_tt(a), text: chu_tt(a), title: chu_tt(a) })));
}
// (11/12, tối ưu) tích nhanh nhiều ô → chỉ tải cài đặt 1 lần, 0,25 s sau lần tích cuối (danh sách tích vẫn đổi ngay)
let _dc_t = 0, _dc_cho = [];
function doi_chon() {
  ve_ds();
  return new Promise((xong) => { _dc_cho.push(xong); clearTimeout(_dc_t);
    _dc_t = setTimeout(async () => { const cho = _dc_cho; _dc_cho = []; await nap_cfg(); ve_ds(); ve_noi(); cho.forEach((f) => f()); }, 100); });
}
function chon_ds(loai) { return [...S.chon].filter((tk) => S.acc[tk] && (!loai || S.acc[tk].loai === loai)); }

// ── đầu trang: tên + trạng thái ──
function ve_dau() {
  const ds = chon_ds(), a = ds.length === 1 ? S.acc[ds[0]] : null;
  $("t_cham").className = "cham " + mau_tt(a);
  $("t_tt").textContent = a ? chu_tt(a) : ds.length ? `${ds.length} acc đang chọn` : "";
  if (!quan_ly()) {
    const c = $("a_canh"), loi = a && a.loi; c.classList.toggle("an", !loi); if (loi) c.textContent = "⚠ " + a.trang_thai;
    if (a) $("t_ten").textContent = (a.ten_nv || a.tk);
  }
  $("log_ai").textContent = a ? "· " + (a.ten_nv || a.tk) : ds.length ? "· " + (S.acc[ds[0]].ten_nv || ds[0]) : "";
}

// ── cài đặt của các acc đang chọn ──
let _cfg_so = 0;
async function nap_cfg() {
  const so = ++_cfg_so;                 // lần tải mới hơn đã chạy → bỏ kết quả lần cũ về trễ
  const ds = chon_ds(); if (!ds.length) { S.cfg = {}; return; }
  try { const j = (await api("POST", "/api/acc/configs", { tks: ds })).acc; if (so === _cfg_so) S.cfg = j; } catch (x) { bao(x.message); }
}
function gia_tri(ma, loai) {            // → {v, khac}
  const ds = chon_ds(loai); const md = (S.md[loai] || {})[ma];
  if (!ds.length) return { v: md, khac: false };
  const vs = ds.map((tk) => { const c = (S.cfg[tk] || {}).cfg || {}; return ma in c ? c[ma] : md; });
  const dau = JSON.stringify(vs[0]); return { v: vs[0], khac: vs.some((x) => JSON.stringify(x) !== dau) };
}
const pdPending=new Set()
async function dat(ma, v, loai_ds) {
 if(ma==="pd_resolve"&&v&&!confirm("Cho phép phân giải trang bị? Khi thay đồ, món cũ và đồ dư sẽ mất. Nếu chọn Không thay, toàn bộ đồ rơi sẽ bị phân giải. Áp dụng cho các tài khoản đang chỉnh."))return;
 if(ma==="pd_donate"&&v&&!confirm("Tự phát toàn bộ Linh Lộ cho bang trên các acc đang chỉnh khi chạy Thương Minh?"))return;        // patch NGAY khoá vừa đổi cho mọi acc đang chọn (của loại đang xem)
  const tks = loai_ds === "*" ? chon_ds() : chon_ds(loai_ds);
  if (!tks.length) return bao("chưa chọn acc");
  if(pdPending.has(ma))return bao("Đang lưu thay đổi trước")
  pdPending.add(ma)
  const start=performance.now()
  try {
    await api("PATCH", "/api/acc/config", { tks, patch: { [ma]: v } });
    for (const tk of tks) { S.cfg[tk] = S.cfg[tk] || { cfg: {} }; S.cfg[tk].cfg[ma] = v; }
    bao(`Đã lưu cho ${tks.length} tài khoản · ${Math.round(performance.now()-start)} ms`);
  } catch (x) { bao(x.message); } finally { pdPending.delete(ma) }
  ve_noi();
}

// ── vẽ phần tử bảng cài đặt (theo cấu trúc giao diện bot cũ) ──
function ve_pt(pt, loai, ld) {
  const gt = (ma) => gia_tri(ma, loai);
  if (S._um_bo) {           // U Minh (Tool): khung web ve_um_dieu thay cả cụm Dời thành / Xuất chiến cũ → bỏ phần cũ tới dòng chú thích cuối
    if (pt.t === "nhan" && /^🏯 hiện mọi thành/.test(pt.chu || "")) S._um_bo = false; else return null;
  }
  if (S._sk_ve === "ctum" && pt.t === "nhan" && (pt.chu || "").trim() === "🏯 Dời thành") return null;   // tiêu đề cụm cũ — khung web đã có tiêu đề riêng
  switch (pt.t) {
    case "khoi": case "hang": {
      const hen = (pt.con || []).find((c) => c.t === "nhan" && /^(Treo ngọc 22:00|Chạy sự kiện)$/.test(c.chu || ""));
      if (hen) return ve_hen_dong(hen.chu.startsWith("Treo") ? "treo" : "sk", pt);
      const d = el("div", { class: "dong" }); for (const c of pt.con) { const x = ve_pt(c, loai, ld); if (x) d.append(x); }
      if (pt.an) return el("details", { class: "phu_an" }, el("summary", { text: "thêm tuỳ chọn (bot cũ hiện khi chọn chế độ tương ứng)" }), d);
      return d;
    }
    case "nhan": {
      if (pt.chu.length > 70) return el("div", { class: "ghichu", text: pt.chu });
      if (/^\p{Extended_Pictographic}/u.test(pt.chu) && pt.chu.length <= 3) return el("span", { class: "emo", text: pt.chu });
      return el("span", { class: pt.phu ? "phu" : "ten", text: pt.chu });
    }
    case "resources": {
 const button=el("button",{type:"button",id:"pdResToggle",role:"switch","aria-label":"Tài nguyên",onclick:flipResource})
 const row=el("div",{class:"dong"},el("span",{class:"ten",text:"📦 Tài nguyên"}),button,el("span",{class:"phu resState","aria-live":"polite"}))
 paintResource(button);return row
 }
 case "ct": {
      if (!pt.ma) return null; const { v, khac } = gt(pt.ma);
      return el("button", { class: "ct" + (khac ? " khac" : v ? " bat" : ""), title: khac ? "các acc đang khác nhau" : v ? "đang BẬT" : "đang TẮT", onclick: () => dat(pt.ma, khac ? true : !v, ld) });
    }
    case "nut": {
      if (!pt.ma) return null; const { v, khac } = gt(pt.ma);
      return el("button", { class: "nutcn" + (v && !khac ? " bat" : "") + (khac ? " khac" : ""), title: `${pt.ten} — ${khac ? "các acc khác nhau" : v ? "BẬT" : "TẮT"}`, text: pt.chu, onclick: () => dat(pt.ma, khac ? true : !v, ld) });
    }
    case "so": {
      if (!pt.ma) return null; const { v, khac } = gt(pt.ma); const so = Number(v ?? pt.mn);
      const doi = (h) => dat(pt.ma, Math.max(pt.mn, Math.min(pt.mx, so + h * pt.buoc)), ld);
      return el("span", { class: "so" }, pt.nhan ? el("span", { class: "phu", text: pt.nhan }) : null,
        el("button", { text: "−", disabled: !khac && so <= pt.mn, onclick: () => doi(-1) }), el("b", { text: khac ? "≠" : `${so}${pt.dv}` }),
        el("button", { text: "+", disabled: !khac && so >= pt.mx, onclick: () => doi(1) }));
    }
    case "chon": {
      if (!pt.ma) return null; const { v, khac } = gt(pt.ma);
      const k = el("span", { class: "chon" + (khac ? " khac" : "") });
      if (pt.cot) { k.style.gridAutoFlow = "row"; k.style.gridTemplateColumns = `repeat(${pt.cot}, auto)`; }
      for (const [ma, chu] of pt.ds) k.append(el("button", { class: !khac && v === ma ? "bat" : "", text: chu, onclick: () => dat(pt.ma, ma, ld) }));
      return k;
    }
    case "gio": {
      if (!pt.ma) return null; const { v, khac } = gt(pt.ma);
      const i = el("input", { class: "gio", value: khac ? "≠" : (v ?? ""), inputmode: "numeric", placeholder: "hh:mm" });
      i.onchange = () => { const m = /^(\d{1,2})(?::(\d{1,2}))?$/.exec(i.value.trim()); if (!m || +m[1] > 24 || +(m[2] || 0) > 59) return bao("giờ dạng hh:mm");
        dat(pt.ma, `${m[1].padStart(2, "0")}:${(m[2] || "0").padStart(2, "0")}`, ld); };
      return i;
    }
    case "chu": {
      if (!pt.ma) return null; const { v, khac } = gt(pt.ma); const md = (S.md[loai] || {})[pt.ma];
      const i = el("input", { class: "chu_o", value: khac ? "≠" : (v ?? "") });
      i.onchange = () => { const s = i.value.trim(); dat(pt.ma, typeof md === "number" ? (/^\d+$/.test(s) ? +s : 0) : s, ld); };
      return i;
    }
    case "khung_gio": return ve_khung_gio(pt, loai, ld);
    case "lenh": {
      // nút mở bản đồ điều quân của bot cũ → mở trang điều quân web (Lead / Chủ quản; Member không có điều quân → ẩn)
      const dq = /Điều quân|Mở bản đồ/.test(pt.chu || "") && ({ tmcv: "thien-ma", dbm: "bac-minh" }[S._sk_ve] || (S._sk_ve === "" && /Mở bản đồ/.test(pt.chu) ? "cuu-u" : null));
      if (dq) {
        if (!quan_ly()) return null;
        const ten = DQ.find(([k]) => k === dq)[1];
        return el("button", { class: "xanh", text: pt.chu.includes("Điều quân") ? pt.chu : "🗺 " + pt.chu, onclick: () => {
          const ds = S.toi.nhom_ids || [], a = S.acc[chon_ds()[0]];
          mo_dq(S.dq_nhom && ds.includes(S.dq_nhom) ? S.dq_nhom : a && ds.includes(a.nhom_id) ? a.nhom_id : ds[0], dq, ten); } });
      }
      const x = ve_lenh(pt, loai, ld); if (x !== undefined) return x;
      return pt.chu ? el("button", { class: "chua_co", disabled: true, title: "nút này chưa có trên web", text: pt.chu }) : null;
    }
    case "lenh_cu": return pt.chu ? el("button", { class: "chua_co", disabled: true, title: "nút này chưa có trên web", text: pt.chu }) : null;
    case "chon_dong": return ve_chon_dong(loai, ld);
  }
  return null;
}
// ⏰ khung giờ treo chuột — chép luật bot cũ (dang_nhap_ui.gt_*): tối đa 3 khung, không chồng giờ, thêm = 4 giờ đầu khoảng trống dài nhất
function gt_gio([a, b]) { if (a === b || (a === 0 && b === 24)) return [...Array(24).keys()]; const r = []; let i = a % 24; while (i !== b % 24) { r.push(i); i = (i + 1) % 24; } return r; }
function gt_hop_le(g, toi_da) {
  if (!g.length || g.length > toi_da || g.some(([a, b]) => !(a >= 0 && a <= 24 && b >= 0 && b <= 24))) return false;
  if (g.length === 1) return true;
  const dem = Array(24).fill(0);
  for (const k of g) { const gs = gt_gio(k); if (k[0] === k[1] || gs.length >= 24) return false; gs.forEach((i) => dem[i]++); }
  return Math.max(...dem) <= 1;
}
function gt_cho_trong(g, toi_da) {
  if (g.length >= toi_da) return null;
  const dem = Array(24).fill(0); g.forEach((k) => gt_gio(k).forEach((i) => dem[i] = 1));
  let tot = null;
  for (let s = 0; s < 24; s++) { if (dem[s] || !dem[(s + 23) % 24]) continue; let n = 0; while (n < 24 && !dem[(s + n) % 24]) n++; if (!tot || n > tot[1]) tot = [s, n]; }
  return tot ? [tot[0], ((tot[0] + Math.min(tot[1], 4)) % 24) || 24] : null;
}
function ve_khung_gio(pt, loai, ld) {
  const { v, khac } = gia_tri(pt.ma, loai); const g = (v || [[0, 24]]).map((k) => [...k]); const nhieu = g.length > 1;
  const k = el("div", { class: "khung_gio" + (khac ? " khac" : "") });
  const ghi = (m) => dat(pt.ma, m.map((x) => [...x]), ld);
  g.forEach((kh, i) => {
    const h = el("div", { class: "dong_gio" }, el("span", { class: "phu", text: nhieu ? `${i + 1}:` : "từ" }));
    for (const d of [0, 1]) {
      if (d) h.append(el("span", { class: "phu", text: nhieu ? "–" : "đến" }));
      const thu = (b) => { const m = g.map((x) => [...x]); m[i][d] += b; return m; };
      h.append(el("span", { class: "so" }, el("button", { text: "−", disabled: !gt_hop_le(thu(-1), pt.toi_da), onclick: () => ghi(thu(-1)) }),
        el("b", { text: khac ? "≠" : `${kh[d]}h` }), el("button", { text: "+", disabled: !gt_hop_le(thu(1), pt.toi_da), onclick: () => ghi(thu(1)) })));
    }
    if (i === 0) { const moi = gt_cho_trong(g, pt.toi_da); h.append(el("button", { text: "+ khung", disabled: !moi, onclick: () => ghi([...g, moi].sort((x, y) => x[0] - y[0])) })); }
    else h.append(el("button", { text: "✕", title: "xoá khung", onclick: () => ghi(g.filter((_, j) => j !== i)) }));
    k.append(h);
  });
  return k;
}
// ── GĐ5: nút lệnh nhóm (Nhận ngay / Đánh ngay / ↻ / U Minh) + ô chọn Bang / thành đích — như giao diện cũ, chỉ Chủ quản / Lead ──
const SK_CHON = { bc: "kc", ct: "ct", nktp: "nkc", tdtv: "tdc", ttbv: "ttd", tcvu: "vuk" };          // sự kiện → ô chọn Bang
const KHOA_CHON = { kc: ["kc_mt", "kc_bang"], ct: ["ct_mt", "ct_thanh"], vuk: [null, "vuk_bang"], nkc: [null, "nkc_bang"], tdc: [null, "tdc_bang"], ttd: [null, "ttd_bang"] };
S.chon_ngay = {}; S.ds_chon = {};
function nhom_viec() {                              // nhóm của các acc đang chọn (phải cùng 1 nhóm); chưa chọn → nhóm đang mở ở Bảng acc
  const ns = [...new Set(chon_ds().map((tk) => S.acc[tk].nhom_id))];
  if (ns.length > 1) { bao("các acc đang chọn ở nhiều nhóm — chọn acc trong 1 nhóm"); return null; }
  return ns[0] || S.ba.nhom || (S.toi.nhom_ids || [])[0] || null;
}
async function viec(d, im) {
  const g = nhom_viec(); if (!g) return null;
  try { const j = await api("POST", `/api/groups/${encodeURIComponent(g)}/viec`, Object.assign({ tks: chon_ds() }, d)); if (!im && j.bao) bao(j.bao); return j; }
  catch (x) { bao(x.message); return null; }
}
function ve_lenh(pt, loai, ld) {                    // → phần tử / null (ẩn) / undefined (chưa có trên web)
  const sk = S._sk_ve, chu = pt.chu || "";
  if (!quan_ly() && S._sk_ve === "ctum" && /Đọc thành/.test(chu)) { S._um_bo = true; return null; }
  if (!quan_ly()) return /Đổi tên theo|Hủy đổi tên|Nhận ngay|Đánh ngay|^↻$|Càn quét|Rương|Lãnh địa|Dời thành|Xuất chiến|Thủ thành|Hồi sinh|Thu hồi|Đọc thành/.test(chu) ? null : undefined;
  const nut = (lop, f) => el("button", { class: lop, text: chu, onclick: f });
  if (/Đổi tên theo cột/.test(chu)) return nut("xanh", () => viec({ viec: "doi_ten" }));
  if (/Hủy đổi tên/.test(chu)) return nut("", () => viec({ viec: "huy_doi_ten" }));
  if (/Nhận ngay/.test(chu)) return nut("xanh", () => viec({ viec: "nhan", sk }));
  if (/Đánh ngay/.test(chu)) {
    if (["nktp", "tdtv", "ttbv"].includes(sk)) return nut("do", () => viec({ viec: "danh", sk }));
    if (sk === "bc" || sk === "ct") { const ma = SK_CHON[sk]; return nut("do", () => { const b = S.chon_ngay[ma]; if (!b) return bao("chọn thành trong danh sách trước"); viec({ viec: "danh_chon", ma, b }); }); }
    if (sk === "tcvu") return nut("do", () => dat("vuk_ngay", Math.floor(Date.now() / 1000), ld));
    return undefined;
  }
  if (chu === "↻" && SK_CHON[sk]) {
    const ma = SK_CHON[sk];
    return el("button", { class: "nho", text: "↻", title: "lấy lại danh sách Bang / thành (acc đang chọn online đã vào sự kiện)", onclick: async () => {
      const j = await viec({ viec: "lam_moi", ma }); if (j && j.ok) setTimeout(() => nap_chon(ma, true), 3000); } });
  }
  if (sk === "ctum") {
    const v = { "🧹 Càn quét": "cq", "📦 Rương": "ruong", "🏯 Lãnh địa": "ld" }[chu];
    if (v) return nut("xanh", () => viec({ viec: "um_ngay", ma: v }));
    if (/Đọc thành/.test(chu)) { const x = ve_um_dieu(); S._um_bo = true; return x; }      // Tool: cả khung Dời thành / Xuất chiến / Thủ thành vẽ 1 lần ở đây
    if (/Dời thành|Xuất chiến|Thủ thành|Hồi sinh|Thu hồi/.test(chu)) return null;
  }
  return undefined;
}
function dd_mot(ma) {
  // ô chọn 1 giá trị: bấm → danh sách cuộn ngay bên dưới (≤ 10 dòng), gõ để lọc; .dat(ds, chu_trong), .value, .onchange
  const nut = el("button", { class: "dd1_nut", type: "button" }), loc = el("input", { class: "dd1_loc", placeholder: "🔎 gõ để lọc Bang" }),
    ds_ = el("div", { class: "dd1_ds" }), bang = el("div", { class: "dd1_bang an" }, loc, ds_), k = el("span", { class: "dd1", "data-ma": ma }, nut, bang);
  let ds = [], trong = "— chọn —", gt = "";
  const ve_nut = () => { const x = ds.find((y) => y.v === gt); nut.textContent = (x ? x.ten : trong) + "  ▾"; };
  const ve_ds = () => { const q = loc.value.trim().toLowerCase(); ds_.replaceChildren(...ds.filter((x) => !q || x.ten.toLowerCase().includes(q)).map((x) =>
    el("div", { class: "dd1_dong" + (x.v === gt ? " bat" : "") + (x.tat ? " tat" : ""), text: x.ten, onclick: () => { if (x.tat) return bao("Đây là Bang mình — chỉ hiện để xem hạng, không chọn để đánh");
      gt = x.v; ve_nut(); dong(); k.onchange && k.onchange(); } }))); };
  const dong = () => { bang.classList.add("an"); document.removeEventListener("pointerdown", ngoai, true); };
  const ngoai = (e) => { if (!k.contains(e.target)) dong(); };
  nut.onclick = () => { if (!bang.classList.contains("an")) return dong(); if (!ds.length) return; loc.value = ""; ve_ds(); bang.classList.remove("an");
    document.addEventListener("pointerdown", ngoai, true); const b = ds_.querySelector(".bat"); if (b) b.scrollIntoView({ block: "nearest" }); };
  loc.oninput = ve_ds;
  k.dat = (d, t) => { ds = d; trong = t; ve_nut(); if (!bang.classList.contains("an")) ve_ds(); };
  Object.defineProperty(k, "value", { get: () => gt, set: (v) => { gt = v; ve_nut(); } });
  ve_nut(); return k;
}
function ve_chon_dong(loai, ld) {
  if (!quan_ly()) return null;
  const ma = SK_CHON[S._sk_ve]; if (!ma) return null;
  const [k_mt, k_v] = KHOA_CHON[ma], mt = k_mt ? gia_tri(k_mt, loai) : null;
  if (mt && !mt.khac && !["chon", "ngay"].includes(mt.v)) return null;          // như bot cũ: chỉ hiện ở chế độ Chọn trước / Đánh ngay
  // (11/12, người dùng) dropdown thả xuống ngay dưới ô như ô chọn Bang địch của Bot Thẳng — không dùng <select> (điện thoại bung cả màn, khó chọn)
  const o = el("span", { class: "chon_dong" }), cb = dd_mot(ma), canh = el("div", { class: "phu canh_chon" });
  o.append(cb, canh); o.ve_lai = () => {
    const j = S.ds_chon[ma];
    if (!j) { cb.dat([], "… đang đọc danh sách"); return; }
    const ngay = mt && !mt.khac && mt.v === "ngay", hien = ngay ? S.chon_ngay[ma] : gia_tri(k_v, loai);
    cb.dat(j.ds.map((x) => ({ v: String(x.v), ten: (x.minh ? "🏠 " : "") + x.ten + (x.chay ? " 🔥 cháy" : ""), tat: !!x.minh })),
      !j.ds.length ? "(chưa có danh sách — bấm ↻)" : hien && hien.khac ? "≠ các acc khác nhau" : "— chọn —");
    const cur = ngay ? S.chon_ngay[ma] : hien && !hien.khac ? hien.v : null; cb.value = cur != null ? String(cur) : "";
    canh.textContent = (j.lech ? `⚠ ${j.lech} acc khác Bang` : "") + (j.chua ? `${j.lech ? " · " : "⚠ "}${j.chua} acc chưa biết Bang (chưa vào sự kiện)` : "") + (mt && mt.khac ? " · các acc đang khác chế độ" : "");
  };
  cb.onchange = () => {
    const x = (S.ds_chon[ma] || { ds: [] }).ds.find((y) => String(y.v) === cb.value); if (!x) return;
    if (x.minh) return bao("Đây là Bang mình — chỉ hiện để xem hạng, không chọn để đánh");
    if (mt && !mt.khac && mt.v === "ngay") { S.chon_ngay[ma] = x.v; return; }
    dat(k_v, x.v, ld);
  };
  S._o_chon = S._o_chon || {}; S._o_chon[ma] = o; o.ve_lai(); nap_chon(ma);
  return o;
}
async function nap_chon(ma, ep) {
  const ky = ma + "|" + chon_ds().join(",");
  if (!ep && S._ky_chon && S._ky_chon[ma] === ky && S.ds_chon[ma]) return;
  (S._ky_chon = S._ky_chon || {})[ma] = ky;
  const j = await viec({ viec: "ds_chon", ma }, true); if (!j) return;
  S.ds_chon[ma] = j; const o = (S._o_chon || {})[ma]; if (o && o.isConnected) o.ve_lai();
}
// 🌑 U Minh (Tool): đọc thành của acc đang chọn → Dời thành / Xuất chiến / Thủ thành / Hồi sinh / Thu hồi — trạng thái nút giữ RIÊNG từng nhóm
function um_st() { const g = nhom_viec() || ""; S.um = S.um || {}; return (S.um[g] = S.um[g] || { mt: "chon", than: [true, true, true], hs: { free: false, vp: false, tu: false }, ds: null }); }
function ve_um_dieu() {
  const st = um_st(), k = el("div", { class: "um_dieu" });
  const tt = el("div", { class: "phu", text: st.ds ? st.ds.tom : "Bấm ↻ Đọc thành (acc đang chọn, đang online)" });
  const o_chon = (ten, ds) => { const s_ = el("select", {}, el("option", { value: "", text: `— ${ten} —` }), ...(ds || []).map((t, i) => el("option", { value: String(i), text: t[0] }))); return s_; };
  const cb_doi = o_chon("thành dời tới", st.ds && st.ds.doi), cb_xuat = o_chon("thành đánh", st.ds && st.ds.xuat), cb_thu = o_chon("thành thủ", st.ds && st.ds.thu);
  const lay = (cb, ds) => cb.value === "" ? null : ds[+cb.value];
  const than = [0, 1, 2].map((i) => el("button", { class: "nutcn" + (st.than[i] ? " bat" : ""), text: ["Nguyên Thể", "Dương Thân", "Âm Thân"][i], onclick: (e) => { st.than[i] = !st.than[i]; e.target.classList.toggle("bat", st.than[i]); } }));
  const hs = ["free", "vp", "tu"].map((h) => el("button", { class: "ct" + (st.hs[h] ? " bat" : ""), title: { free: "💫 Hồi sinh Free", vp: "💊 Hồi sinh Vật phẩm", tu: "🔁 Tự hồi sinh + xuất lại" }[h], onclick: async (e) => {
    st.hs[h] = !st.hs[h]; e.target.classList.toggle("bat", st.hs[h]); if (h === "tu") viec({ viec: "um_lam", ma: "tu_hs", hs: st.hs }); } }));
  const mt = el("span", { class: "chon" }, ...[["chon", "Theo acc đã chọn"], ["luc", "Theo lực (acc online cả nhóm)"]].map(([v, t]) => el("button", { class: st.mt === v ? "bat" : "", text: t, onclick: (e) => {
    st.mt = v; [...e.target.parentNode.children].forEach((b) => b.classList.toggle("bat", b === e.target)); } })));
  const gui = (ma, cb, ds) => {
    const t = cb ? lay(cb, ds || []) : null; if (cb && !t) return bao("chọn 1 thành trong danh sách (bấm ↻ Đọc thành trước)");
    if (ma === "xuat" && t[0].startsWith("🛡")) return bao("Thành này thuộc Bang mình — bấm 🛡 Thủ thành");
    viec({ viec: "um_lam", ma, thanh: t ? t[2] : null, than: [0, 1, 2].filter((i) => st.than[i]), hs: st.hs, mt: st.mt });
  };
  k.append(el("b", { text: "🏯 Dời thành · ⚔ Xuất chiến · 🛡 Thủ thành" }),
    el("button", { class: "xanh", text: "↻ Đọc thành (acc đang chọn)", onclick: async () => {
      tt.textContent = "… đang đọc"; const j = await viec({ viec: "um_doc" }, true);
      if (!j) { tt.textContent = "không đọc được"; return; }
      st.ds = j; j.tom = `Bang ${j.bang.join(", ") || "-"} · ${j.so} acc · đang đứng: ${j.dung.join(", ") || "-"} · ${j.doi.length} thành Bang · ${j.xuat.length} đánh · ${j.thu.length} bị công` + (j.loi.length ? ` · lỗi: ${j.loi.join("; ")}` : "");
      ve_noi(); } }), tt,
    el("div", { class: "dong" }, cb_doi, mt, el("button", { class: "xanh", text: "🏯 Dời thành", onclick: () => gui("doi", cb_doi, st.ds && st.ds.doi) })),
    el("div", { class: "dong" }, cb_xuat, cb_thu),
    el("div", { class: "dong" }, el("span", { class: "phu", text: "Phân thân" }), ...than),
    // (11/12, người dùng) mỗi công tắc hồi sinh 1 hàng — trước: cả 3 chung 1 hàng, điện thoại xuống dòng làm nhãn "💫 Free" đứng sát công tắc 💊 → bật nhầm vật phẩm
    el("div", { class: "phu", text: "Hồi sinh khi bấm ⚔ / 🛡" }),
    el("div", { class: "dong" }, el("span", { class: "phu", text: "💫 Free" }), hs[0]),
    el("div", { class: "dong" }, el("span", { class: "phu", text: "💊 Vật phẩm" }), hs[1]),
    el("div", { class: "dong" }, el("span", { class: "phu", text: "🔁 Tự hồi sinh + xuất lại" }), hs[2]),
    el("div", { class: "dong" }, el("button", { class: "do", text: "⚔ Xuất chiến", onclick: () => gui("xuat", cb_xuat, st.ds && st.ds.xuat) }),
      el("button", { class: "xanh", text: "🛡 Thủ thành", onclick: () => gui("thu", cb_thu, st.ds && st.ds.thu) })),
    el("div", { class: "dong" }, el("button", { text: "💫 Hồi sinh Free", onclick: () => gui("hs_free") }), el("button", { text: "💊 Hồi sinh VP", onclick: () => gui("hs_vp") }),
      el("button", { text: "↩ Thu hồi phân thân", onclick: () => gui("thu_hoi") })));
  return k;
}
// 👁 acc giám sát đăng nhập nơi khác (như ô 👁 Giám sát Bot Thẳng): acc bị đăng nhập nơi khác mà Bang không hỏi được → acc giám sát tra
//    chủ acc còn online không; Bot Gói ghép tab vào nhóm (dòng "tab N" / UID, MK trống) cũng nhờ acc này. MK không bao giờ trả về trình duyệt.
async function sua_gs(nhom) {
  // (11/12, người dùng) acc giám sát là danh sách CHUNG: 1 acc chọn nhiều nhóm, chỉ đăng nhập 1 lần. Sửa (có MK) chỉ ở cửa sổ máy farm của Chủ quản;
  //    nơi khác nút 👁 chỉ xem acc giám sát của nhóm đang mở + trạng thái.
  if (S.toi && S.toi.may && S.toi.loai === "owner") return sua_gs_chung(nhom);
  const url = `/api/groups/${encodeURIComponent(nhom)}/giam-sat`;
  let cu; try { cu = (await api("GET", url)).gs; } catch (x) { return bao(x.message); }
  const dl = el("dialog", { class: "hop_gs" });
  const tb = el("table", { class: "bang_gs" });
  const ve = (ds) => { tb.replaceChildren(el("tr", {}, ...["#", "Tài khoản", "SV", "Giám sát nhóm", "Trạng thái", "Đang kiểm"].map((t) => el("th", { text: t }))),
    ...(ds.length ? ds.map((x, i) => el("tr", {}, el("td", { text: i + 1, class: "mo" }), el("td", { text: x.ten }), el("td", { text: x.sv ?? "" }),
      el("td", { text: (x.nhom || []).join(", ") }), el("td", { class: "tt_gs " + mau_gs(x.tt), text: x.tt }), el("td", { text: x.n ? `${x.n} acc` : "—" })))
      : [el("tr", {}, el("td", { colspan: "6", class: "mo", text: "Nhóm chưa có acc giám sát — Chủ quản thêm ở cửa sổ máy farm (🛠 Quản trị → 👁 Acc giám sát)." }))])); };
  ve(cu);
  dl.append(el("div", { class: "tieu_de", text: `👁 Acc giám sát · nhóm ${ten_nhom(nhom)}` }),
    el("div", { class: "ghi", text: "Chỉ vào game khi acc của nhóm bị đăng nhập nơi khác mà acc cùng Bang (người chơi + clone) không hỏi được · dòng trên trước, dưới dự phòng" }),
    el("div", { class: "cuon_gs" }, tb), el("div", { class: "hop_nut" }, el("button", { text: "Đóng", onclick: () => dl.close() })));
  document.body.append(dl); dl.showModal();
  const t = setInterval(async () => { try { ve((await api("GET", url)).gs); } catch (_) {} }, 2000);
  dl.addEventListener("close", () => { clearInterval(t); dl.remove(); });
}
// ⏰ 🗓 (11/12, như Tool) hẹn giờ của nhóm — bấm thứ là lưu ngay (không cần nút Lưu); chỉ chạy acc Clone của nhóm
// (11/12) dòng ⏰ Treo ngọc 22:00 / 🗓 Chạy sự kiện ở Hàng ngày (như Tool): hẹn theo NHÓM của các acc đang tích (kho hen.json mỗi nhóm)
const THU_HEN = ["T2", "T3", "T4", "T5", "T6", "T7", "CN"];
function ve_hen_dong(loai_hen, pt) {
  const d = el("div", { class: "dong" });
  for (const c of pt.con) if (c.t === "nhan") d.append(ve_pt(c, "clone"));
  const noi = el("span", { class: "dong_hen_web" }); d.append(noi);
  const nhom = [...new Set(chon_ds("clone").map((tk) => (S.acc[tk] || {}).nhom_id).filter(Boolean))];
  if (!quan_ly()) { noi.append(el("span", { class: "phu", text: "Lead / Chủ quản đặt" })); return d; }
  if (!nhom.length) { noi.append(el("span", { class: "phu", text: "tích acc Clone để đặt hẹn của nhóm" })); return d; }
  S.hen = S.hen || {};
  const ve = () => {
    const ds = nhom.map((n) => S.hen[n]); if (ds.some((h) => !h)) return;
    const lay = (h) => loai_hen === "treo" ? h.treo : h.sk.thu, dau = lay(ds[0]);
    const khac = ds.some((h) => JSON.stringify([...lay(h)].sort()) !== JSON.stringify([...dau].sort()));
    const gio_k = loai_hen === "sk" && ds.some((h) => h.sk.gio !== ds[0].sk.gio);
    const luu = async (thu, gio) => {
      for (const n of nhom) { const h = S.hen[n];
        const moi = loai_hen === "treo" ? { treo: thu } : { sk: { gio: gio || h.sk.gio, thu: thu ?? h.sk.thu } };
        try { S.hen[n] = await api("PUT", `/api/groups/${encodeURIComponent(n)}/hen`, moi); } catch (x) { bao(x.message); } }
      ve();
    };
    const con = [];
    if (loai_hen === "sk") { const g = el("input", { type: "time", class: "o_gio_hen", value: gio_k ? "" : ds[0].sk.gio, title: gio_k ? "các nhóm khác giờ" : "" });
      g.onchange = () => { if (g.value) luu(null, g.value); }; con.push(g); }
    con.push(el("span", { class: "thu_hen" + (khac ? " khac" : "") }, ...THU_HEN.map((t, i) => el("button", { text: t, class: !khac && dau.includes(i) ? "bat" : "",
      onclick: () => luu(khac ? [i] : (dau.includes(i) ? dau.filter((x) => x !== i) : [...dau, i])) }))));
    con.push(el("span", { class: "phu", text: (nhom.length > 1 ? `${nhom.length} nhóm` : `nhóm ${ten_nhom(nhom[0])}`) + (khac ? " · các nhóm khác nhau" : "") }));
    noi.replaceChildren(...con);
  };
  Promise.all(nhom.map(async (n) => { try { S.hen[n] = await api("GET", `/api/groups/${encodeURIComponent(n)}/hen`); } catch (x) { } })).then(ve);
  return d;
}
async function sua_hen(nhom) {
  const url = `/api/groups/${encodeURIComponent(nhom)}/hen`, THU = ["T2", "T3", "T4", "T5", "T6", "T7", "CN"];
  let h; try { h = await api("GET", url); } catch (x) { return bao(x.message); }
  const dl = el("dialog", { class: "hop_hen" }), noi = el("div");
  const luu = async (moi) => { try { h = await api("PUT", url, moi); ve(); } catch (x) { bao(x.message); ve(); } };
  const hang_thu = (ds, doi) => el("span", { class: "thu_hen" }, ...THU.map((t, i) => el("button", { text: t, class: ds.includes(i) ? "bat" : "",
    onclick: () => doi(ds.includes(i) ? ds.filter((x) => x !== i) : [...ds, i]) })));
  const tom = (ds) => ds.length ? ds.slice().sort().map((i) => THU[i]).join(", ") : "chưa chọn thứ";
  const ve = () => {
    const gio = el("input", { type: "time", value: h.sk.gio, class: "o_gio_hen" });
    gio.onchange = () => { if (gio.value && gio.value !== h.sk.gio) luu({ sk: { gio: gio.value, thu: h.sk.thu } }); };
    noi.replaceChildren(
      el("div", { class: "dong_hen" }, el("b", { text: "⏰ Treo ngọc 22:00" }), hang_thu(h.treo, (ds) => luu({ treo: ds }))),
      el("div", { class: "ghi", text: `22:00 tự chạy mọi acc Clone của nhóm: ${tom(h.treo)} · 23:30 làm nốt rồi đăng xuất` }),
      el("div", { class: "dong_hen" }, el("b", { text: "🗓 Chạy sự kiện" }), gio, hang_thu(h.sk.thu, (ds) => luu({ sk: { gio: h.sk.gio, thu: ds } }))),
      el("div", { class: "ghi", text: `${h.sk.gio} chạy acc Clone chưa chạy như bấm ▶ (sự kiện mở chạy hết, Free): ${tom(h.sk.thu)} · giờ đã qua → mai mới chạy` }));
  };
  ve();
  dl.append(el("div", { class: "tieu_de", text: `⏰ Hẹn giờ · nhóm ${ten_nhom(nhom)}` }), noi,
    el("div", { class: "hop_nut" }, el("button", { text: "Đóng", onclick: () => dl.close() })));
  document.body.append(dl); dl.showModal(); dl.addEventListener("close", () => dl.remove());
}
function mau_gs(tt) { return /online|dùng chung phiên acc/.test(tt || "") ? "xanh_chu" : /thất bại|nơi khác|⚠/.test(tt || "") ? "do_chu" : ""; }
function dd_tick(ds, gt, rong) {          // dropdown tick nhiều nhóm: ds [[id, tên]] → phần tử details, ._gt() = mảng id
  const chon = new Set(gt || []); const tom = el("summary");
  const ve_tom = () => { const ten = ds.filter(([v]) => chon.has(v)).map(([, n]) => n); tom.textContent = ten.length ? ten.join(", ") : (rong || "— chưa chọn nhóm —"); };
  const k = el("div", { class: "dd_ds" }, ...ds.map(([v, n]) => { const c = el("input", { type: "checkbox" }); c.checked = chon.has(v);
    c.onchange = () => { c.checked ? chon.add(v) : chon.delete(v); ve_tom(); };
    const ten = el("span", { text: n }); ten.onclick = () => { c.checked = !c.checked; c.onchange(); }; return el("div", { class: "dd_dong" }, c, ten); }));
  const d = el("details", { class: "dd_tick" }, tom, k); d._gt = () => ds.map(([v]) => v).filter((v) => chon.has(v)); ve_tom(); return d;
}
async function sua_gs_chung(nhom_mo) {
  // bảng như khu 👁 Acc giám sát Bot Thẳng: TK | MK | SV | Giám sát nhóm (tick nhiều) | Trạng thái | Đang kiểm — trên = ưu tiên
  const url = "/api/admin/giam-sat";
  let j; try { j = await api("GET", url); } catch (x) { return bao(x.message); }
  const nhom = j.nhom.map((n) => [n.id, n.ten]); const MAX = j.max || 30;
  const dl = el("dialog", { class: "hop_gs" }), o = [];
  const tb = el("table", { class: "bang_gs" },
    el("tr", {}, ...["#", "Tài khoản", "Mật khẩu", "SV", "Giám sát nhóm", "Trạng thái", "Đang kiểm"].map((t) => el("th", { text: t }))));
  const them = (x) => {
    if (o.length >= MAX) return bao(`tối đa ${MAX} acc giám sát`);
    x = x || {};
    const r = { ten: el("input", { value: x.ten || "", placeholder: "tài khoản", autocomplete: "off" }),
      mk: el("input", { type: "password", placeholder: x.co_mk ? "•••• (trống = giữ)" : "mật khẩu", autocomplete: "new-password" }),
      sv: el("input", { value: x.sv ?? "", placeholder: "sv", inputmode: "numeric", class: "o_sv" }),
      nhom: dd_tick(nhom, x.nhom || (x.ten ? [] : nhom_mo && nhom_mo !== "*" ? [nhom_mo] : [])),
      tt: el("td", { class: "tt_gs" }), n: el("td", { class: "n_gs" }) };
    o.push(r); tb.append(el("tr", {}, el("td", { text: o.length, class: "mo" }), el("td", {}, r.ten), el("td", {}, r.mk), el("td", {}, r.sv), el("td", {}, r.nhom), r.tt, r.n));
  };
  for (const x of j.gs) them(x);
  for (let i = j.gs.length; i < Math.max(5, j.gs.length + 1); i++) them();
  const ve_tt = (ds) => ds && o.forEach((r) => {
    const t = r.ten.value.trim().toLowerCase(), x = t && ds.find((d) => d.ten.trim().toLowerCase() === t);
    const tt = !t ? "" : x ? (x.tt || "chưa cần vào") : "chưa lưu";
    if (x) r.mk.placeholder = x.co_mk ? "•••• (trống = giữ)" : "mật khẩu";
    r.tt.textContent = tt; r.n.textContent = x && x.n ? `${x.n} acc` : t ? "—" : ""; r.tt.className = "tt_gs " + mau_gs(tt);
  });
  ve_tt(j.gs);
  const luu = el("button", { class: "chinh", text: "💾 Lưu", onclick: async () => {
    const gs = o.filter((r) => r.ten.value.trim()).map((r) => ({ ten: r.ten.value.trim(), mk: r.mk.value, sv: r.sv.value.trim() ? Number(r.sv.value) : null, nhom: r.nhom._gt() }));
    try { const k = await api("PUT", url, { gs }); bao(`đã lưu ${k.n} acc giám sát`); o.forEach((r) => (r.mk.value = "")); ve_tt((await api("GET", url)).gs); }
    catch (x) { bao(x.message); }
  } });
  dl.append(el("div", { class: "tieu_de", text: "👁 Acc giám sát (chung mọi nhóm)" }),
    el("div", { class: "ghi", text: "1 acc giám sát chọn được nhiều nhóm, chỉ đăng nhập 1 lần · chỉ vào game khi acc của nhóm bị đăng nhập nơi khác mà acc cùng Bang không hỏi được · dòng trên trước, dưới dự phòng · MK trống = giữ MK cũ · xoá TK = bỏ dòng" }),
    el("div", { class: "cuon_gs" }, tb),
    el("div", { class: "hop_nut" }, el("button", { text: "＋ Thêm dòng", onclick: () => them() }), el("button", { text: "Đóng", onclick: () => dl.close() }), luu));
  document.body.append(dl); dl.showModal();
  const t = setInterval(async () => { try { ve_tt((await api("GET", url)).gs); } catch (_) {} }, 2000);
  dl.addEventListener("close", () => { clearInterval(t); dl.remove(); });
}
// dòng ghép tab Bot Gói (như Bot Thẳng): TK "tab N" hoặc UID game 11 số, MK trống → không đăng nhập, chỉ để Bot Gói biết tab / acc thuộc nhóm
function la_ghep(tk) { const t = String(tk || "").trim().toLowerCase().replace(/ /g, ""); return /^tab\d+$/.test(t) || /^7\d{10}$/.test(t); }
function ve_bang(ds, loai, ld) { const k = el("div", { class: "cum" }); for (const pt of ds) { const x = ve_pt(pt, loai, ld); if (x) k.append(x); } return k; }

// (11/12, người dùng: đổi gì đó web giật nhảy) vẽ lại Hàng ngày / Sự kiện mà giữ nguyên mục đang mở / đóng tay + chỗ cuộn
function khoa_dt(ids) {           // khoá từng details: sự kiện = mã (data-k) · mục con = sự kiện chứa + chữ summary + thứ tự
  const ra = []; for (const id of ids) { const dem = {};
    $(id).querySelectorAll("details").forEach((d) => {
      let k = d.dataset.k;
      if (!k) { const cha = d.parentElement && d.parentElement.closest("details[data-k]"); const t = (d.querySelector("summary") || {}).textContent || "";
        k = (cha ? cha.dataset.k : "") + "|" + t; dem[k] = (dem[k] || 0) + 1; k += "|" + dem[k]; }
      ra.push([id + ":" + k, d]); }); }
  return ra;
}
function giu_dt(ids) { const m = new Map(); for (const [k, d] of khoa_dt(ids)) m.set(k, [d.open, d.dataset.mac || "0"]); return m; }
function tra_dt(ids, m) { for (const [k, d] of khoa_dt(ids)) { const x = m.get(k); if (x && x[1] === (d.dataset.mac || "0")) d.open = x[0]; } }
function ve_noi() {
  const giu_mo = giu_dt(["tab_hn", "tab_sk"]), g_ = $("giua"), cuon_g = g_.scrollTop;
  const tv = chon_ds("tv").length, cl = chon_ds("clone").length;
  if (tv && !cl) S.loai = "tv"; else if (cl && !tv) S.loai = "clone";
  const cv = $("chuyen_loai"); cv.replaceChildren(); cv.classList.toggle("an", !(tv && cl) || S.tab !== "hn");
  if (tv && cl) for (const [l, n] of [["tv", `Cài đặt TV (${tv} acc)`], ["clone", `Cài đặt Clone (${cl} acc)`]])
    cv.append(el("button", { class: S.loai === l ? "bat" : "", text: n, onclick: () => { S.loai = l; ve_noi(); } }));
  const n = chon_ds().length;
  $("tieu_de").textContent = !n ? (quan_ly() ? "Chọn acc ở cột Quản lý để chỉnh." : "") :
    S.tab === "sk" && tv && cl ? `Sự kiện: chỉnh chung ${n} acc (TV + Clone)` : quan_ly() ? `Đang chỉnh ${S.tab === "hn" ? chon_ds(S.loai).length : n} acc` : "";
  const mau = S.mau && S.mau[S.loai];
  const hn = $("tab_hn"); hn.replaceChildren(el("div",{class:"phu",text:"Cài đặt áp dụng cho acc đã tích. Dừng chỉ tạm ngưng các mục bên dưới và sự kiện đã nối. Mốc chặt tính theo số lượt yêu cầu mỗi phiên, kể cả nhiệm vụ bang. Đăng xuất để ngắt phiên game."}),el("a",{class:"pdlink",href:"/schedules",text:"Lịch cá nhân ↗"}));
  S._sk_ve = ""; if (mau && n) hn.append(ve_bang(mau.hang_ngay, S.loai, S.loai));
  const sk = $("tab_sk"); sk.replaceChildren();
  const loai_sk = tv && cl ? "tv" : S.loai, mau_sk = S.mau && S.mau[loai_sk];
  if (mau_sk && n) {
    const selected=chon_ds()
    const active=k=>selected.filter(tk=>S.pdEvents?.[tk]?.[k]===true)
    S.sk_mo=Object.fromEntries(mau_sk.su_kien.map(s=>[s.ma,active(s.ma).length>0]))
    sk.append(el("div",{class:"cum"},el("button",{text:"Cập nhật sự kiện",onclick:async()=>{try{S.pdEvents=(await api("GET","/api/su-kien/mo")).details||{};ve_noi()}catch(e){bao(e.message)}}}),el("p",{class:"phu",text:"Dấu xanh gồm giai đoạn đang mở hoặc nhận thưởng của các acc đã tích. Trang nâng cao dùng danh sách riêng, hãy kiểm tra đối tượng trước khi thao tác."})))
    const ds = [...mau_sk.su_kien].sort((a, b) => (!!S.sk_mo[b.ma]) - (!!S.sk_mo[a.ma]));
    for (const s of ds) {
      const mo = !!S.sk_mo[s.ma]; S._sk_ve = s.ma; S._um_bo = false;
      const d = el("details", { class: "sk" + (mo ? " mo_sk" : "") }, el("summary", { text: `${mo ? "🟢 " : ""}${s.emo} ${s.ten}${mo ? "" : ""}` }),
        ve_bang(s.con, loai_sk, tv && cl ? "*" : S.loai));
      const names=active(s.ma)
      const unknown=selected.filter(tk=>!S.pdEvents?.[tk])
      d.append(el("p",{class:"phu",text:(s.ma==="vmtp"?"Trang thường trực":names.length?"Đang mở hoặc nhận thưởng · "+names.join(", "):"Chưa ghi nhận mở")+(unknown.length?" · "+unknown.length+" acc chưa có dữ liệu":"")}))
      const paths={bc:"ev/luanhoi",ct:"ev/congthanh",tmcv:"thienma",nktp:"ev/ngukhoi",tdtv:"ev/thuongdo",tkcd:"ev/tyloo",ttbv:"ev/tuthanh",dbm:"bacminh",sea:"ev/thuongminh",tcvu:"ev/tiencanh",war:"ev/thuongco",heaven:"ev/dainao",vmtp:"ev/peakduel"}
      d.append(el("a",{class:"pdlink",href:"/"+paths[s.ma],target:"_blank",rel:"noopener",text:"Mở trang nâng cao ↗"}))
      d.dataset.k = "sk_" + s.ma; d.dataset.mac = mo ? "1" : "0"; if (mo) d.open = true; sk.append(d);
    }
  }
  if (n) {
 const box=el("details",{class:"cum"},el("summary",{text:"⏱ Lịch hằng ngày · giờ Việt Nam"}),el("p",{class:"phu",text:"Nhập giờ cách nhau bằng dấu phẩy, ví dụ 8:00,18:30. Để trống để bỏ lịch. Áp dụng cho loại acc đang chỉnh."}))
 for (const [key,name] of [["pd_start","Bật chuột"],["pd_stop","Tắt chuột"],["pd_in","Đăng nhập"],["pd_out","Đăng xuất"]]){
 const value=gia_tri(key,S.loai);const f=el("input",{placeholder:value.khac?"Nhiều giá trị":"Giờ:phút",value:value.khac?"":value.v||""})
 box.append(el("div",{class:"linepd"},el("label",{text:name}),f,el("button",{text:"Lưu",onclick:()=>dat(key,f.value,S.loai)})))
 }
 const week=gia_tri("pd_week",S.loai),opts=[]
 const days=el("div",{class:"linepd"})
 days.style.flexWrap="wrap"
 for(let i=1;i<=7;i++){
 const c=document.createElement("input");c.type="checkbox";c.style.width="auto";c.indeterminate=week.khac;c.checked=!week.khac&&(!week.v||week.v.includes(String(i)))
 opts.push(c);days.append(el("label",{},c,i===7?"CN":"T"+(i+1)))
 }
 days.append(el("button",{text:"Lưu thứ",onclick:()=>{
 if(opts.some(x=>x.indeterminate))return alert("Chọn đủ trạng thái cho từng ngày.")
 const v=opts.map((x,i)=>x.checked?String(i+1):"").join("")
 if(!v)return alert("Chọn ít nhất một ngày hoặc xoá giờ đăng nhập và đăng xuất.")
 dat("pd_week",v.length===7?"":v,S.loai)
 }}))
 box.append(el("p",{text:"Ngày áp dụng cho cả giờ đăng nhập và đăng xuất. Tự đăng nhập và lịch chuột chạy độc lập."}),days)
 const rules=el("details",{class:"cum",open:true},el("summary",{text:"Khung giờ và ưu tiên · giờ Việt Nam"}))
 const current=gia_tri("uu",S.loai)
 const pref=el("select",{id:"pd-priority","aria-label":"Ưu tiên chuột",onchange:e=>dat("uu",e.target.value,S.loai)})
 if(current.khac)pref.append(new Option("Nhiều giá trị","mixed",true,true))
 for(const [v,t] of [["","Theo cấu hình cũ"],["none","Ưu tiên cấp cao"],["peach","Đào trước"],["bottle","Bình trước"],["luuly","Lưu Ly trước"]])pref.append(new Option(t,v,false,!current.khac&&(current.v||"")===v))
 if(current.khac)pref.options[0].disabled=true
 rules.append(el("div",{class:"linepd"},el("label",{text:"Chuột"}),pref))
 rules.append(el("p",{class:"phu",text:"Giới hạn thêm trong thời gian tác vụ đang bật. Ví dụ 08:00-10:00,22:00-01:00. Xóa giờ và lưu để bỏ giới hạn."}))
 for(const [key,name] of [["pd_mouse_hours","Chuột · tối đa 3 khung"],["pd_chop_hours","Chặt cây · 1 khung"]]){
 const val=gia_tri(key,S.loai),input=el("input",{id:key,value:val.khac?"":val.v||"",placeholder:val.khac?"Nhiều giá trị":"08:00-12:00"})
 rules.append(el("div",{class:"linepd"},el("label",{text:name}),input,el("button",{text:"Lưu",onclick:()=>{if(val.khac&&!input.value&&!confirm("Xóa khung giờ cho các tài khoản đang chỉnh?"))return;dat(key,input.value,S.loai)}})))
 }
 const pay=gia_tri("pd_jade",S.loai)
 rules.append(el("p",{class:"phu",text:"Cửa hàng chung, phúc lợi chung, Luân Hồi, Vị Ương và Thương Minh · "+(pay.khac?"Nhiều cấu hình":pay.v?"Cho phép mua bằng ngọc":"Chỉ gói có giá 0 rõ ràng")+". Không giới hạn mọi giao dịch trong game."}),el("button",{text:"Chỉ giá 0",onclick:()=>dat("pd_jade",false,S.loai)}),el("button",{text:"Cho phép dùng ngọc…",onclick:()=>{if(confirm("Cho phép các luồng mua đã nêu dùng Tiên Ngọc, không có hạn mức tổng, trên "+chon_ds(S.loai).length+" acc đang chỉnh?"))dat("pd_jade",true,S.loai)}}))
 const evt=gia_tri("pd_event_days",S.loai),checks=[]
 const line=el("div",{class:"linepd",id:"pd-event-days"})
 for(let i=1;i<=7;i++){
 const c=document.createElement("input");c.type="checkbox";c.style.width="auto";c.indeterminate=evt.khac;c.checked=!evt.khac&&(!evt.v||evt.v.includes(String(i)))
 checks.push(c);line.append(el("label",{},c,i===7?"CN":"T"+(i+1)))
 }
 line.append(el("button",{text:"Lưu lịch sự kiện",onclick:()=>{
 if(checks.some(x=>x.indeterminate))return bao("Chọn rõ từng ngày")
 const days=checks.map((c,i)=>c.checked?String(i+1):"").join("")
 if(!days)return bao("Chọn ít nhất một ngày. Tắt công tắc nếu muốn dừng.")
 dat("pd_event_days",days.length===7?"":days,S.loai)
 }}))
 rules.append(el("p",{text:"Ngày chạy 10 sự kiện tự động · không áp dụng lệnh thủ công và bản đồ"}),line)
 rules.append(el("p",{class:"phu",text:"Mặc định giữ đồ. Khi có trang bị chờ, bot ngừng chặt trong phiên này. Kiểm tra đồ trong game trước khi đăng nhập lại."}));hn.prepend(rules)
 hn.append(box)
 }
 if (quan_ly()) sk.prepend(localLinks());
  tra_dt(["tab_hn", "tab_sk"], giu_mo); g_.scrollTop = cuon_g;
  nap_log();
}

// ── GĐ4 Điều quân: trang bản đồ của từng nhóm (/dq/<nhóm>/<sk>/), mở phủ toàn màn hình ──
const DQ = [["thien-ma", "⚔ Thiên Ma Cổ Vực"], ["bac-minh", "🏔 Đỉnh Bắc Minh"], ["cuu-u", "🌑 Cửu U"]];
function ve_dq() {
  const ds = S.toi.nhom_ids || [];
  const chon = el("select", {}, ...ds.map((n) => el("option", { value: n, text: "Nhóm " + ten_nhom(n) })));
  if (S.dq_nhom && ds.includes(S.dq_nhom)) chon.value = S.dq_nhom;
  else { const a = S.acc[chon_ds()[0]]; if (a && ds.includes(a.nhom_id)) chon.value = a.nhom_id; }
  chon.onchange = () => { S.dq_nhom = chon.value; };
  return el("div", { class: "cum dq_cum" }, el("div", { class: "dong" }, el("span", { class: "ten", text: "🗺 Điều quân" }), chon,
    el("span", { class: "phu", text: "acc online của nhóm (cả Clone nối kèm) — mỗi nhóm bản đồ riêng" })),
    el("div", { class: "dong" }, ...DQ.map(([sk, ten]) => el("button", { text: ten, onclick: () => mo_dq(chon.value, sk, ten) }))));
}
function mo_dq(nhom, sk, ten, goi) {
  S.dq_nhom = nhom; S.dq_sk = [sk, ten];
  const url = goi ? `/dq-goi/${sk}/` : `/dq/${encodeURIComponent(nhom)}/${sk}/`;
  $("dq_ten").textContent = goi ? `${ten} · 🎮 Bot Gói` : `${ten} · nhóm ${ten_nhom(nhom)}`; $("dq_tab").onclick = () => {
    // (12/12, người dùng) cửa sổ máy farm mở tab ở trình duyệt khác (Chrome…) không có phiên cửa sổ → "chưa đăng nhập":
    //   xin mã 1 lần (60 s) → trình duyệt đổi mã lấy phiên CHỈ trang điều quân. Web từ xa: mở thẳng như cũ.
    if (S.toi && S.toi.may) api("POST", "/api/may/ve-tab", { duong: url }).then((j) => window.open(j.url, "_blank", "noopener")).catch((e) => bao(e.message));
    else window.open(url, "_blank", "noopener");
  };
  ve_dq_chuyen(nhom, sk, ten, goi);
  const k = $("dq_khung"); k.onload = () => dq_menu(window.innerWidth >= 900); k.src = url; $("dq").classList.remove("an");
}
function ten_nhom(id) { return (S.toi.nhom_ten || {})[id] || id; }
// GĐ5: góc trên màn Điều quân — chuyển nhanh nhóm (cầm ≥ 2 nhóm) · tách theo Bang (nhóm có acc ở ≥ 2 Bang) · 🎮 bản đồ Bot Gói (Chủ quản)
function ve_dq_chuyen(nhom, sk, ten, goi) {
  const o = $("dq_chuyen"); o.replaceChildren();
  const ds = S.toi.nhom_ids || [];
  if (ds.length >= 2) {
    const cb = el("select", { title: "chuyển nhanh sang bản đồ của nhóm khác" }, ...ds.map((n) => el("option", { value: n, text: "Nhóm " + ten_nhom(n) })));
    if (goi) cb.prepend(el("option", { value: "", text: "— nhóm —" }));
    cb.value = goi ? "" : nhom; cb.onchange = () => cb.value && mo_dq(cb.value, sk, ten); o.append(cb);
  }
  if (!goi) {
    const bang = [...new Set(Object.values(S.acc).filter((a) => a.nhom_id === nhom && a.online && a.ten_bang).map((a) => a.ten_bang))].sort();
    if (bang.length >= 2) {
      S.dq_bang = S.dq_bang || {}; const k = nhom + "|" + sk, cur = S.dq_bang[k] || "";
      const chon_b = async (b) => {
        try { const j = await api("POST", `/api/groups/${encodeURIComponent(nhom)}/viec`, { viec: "dq_bang", sk, b }); S.dq_bang[k] = b; bao(j.bao); }
        catch (x) { return bao(x.message); }
        ve_dq_chuyen(nhom, sk, ten); $("dq_khung").contentWindow.location.reload();
      };
      for (const b of ["", ...bang]) o.append(el("button", { class: "dq_bang" + (cur === b ? " bat" : ""), text: b || "Cả nhóm", title: b ? `chỉ acc Bang ${b}` : "mọi acc online của nhóm", onclick: () => chon_b(b) }));
    }
  }
  if (S.toi.loai === "owner" && (sk === "thien-ma" || sk === "bac-minh"))
    o.append(el("button", { class: goi ? "bat" : "", text: goi ? "↩ Bản đồ nhóm" : "🎮 Bot Gói", title: "bản đồ điều quân của Bot Gói đang chạy trên máy (acc = tab giả lập)",
      onclick: () => goi ? mo_dq(nhom || ds[0], sk, ten) : mo_dq(nhom, sk, ten, true) }));
}
$("dq_dong").onclick = () => { $("dq").classList.add("an"); $("dq_khung").src = "about:blank"; };
let _dq_menu = true;
function dq_menu(hien) {           // gập / mở cột điều khiển (cột thứ 2 của .wrap ở cả 3 trang) — không sửa trang gốc, chỉ chèn 1 thẻ style
  _dq_menu = hien;
  try {
    const d = $("dq_khung").contentDocument; if (!d || !d.head) return;
    let st = d.getElementById("_web_menu"); if (!st) { st = d.createElement("style"); st.id = "_web_menu"; d.head.append(st); }
    st.textContent = (window.innerWidth < 900 ?
      ".wrap{grid-template-columns:minmax(0,1fr)!important;grid-template-rows:minmax(0,1fr)!important;height:100vh!important;padding-top:46px!important}.wrap>:nth-child(2){position:fixed!important;right:0;top:0;bottom:0;width:min(92vw,400px);overflow:auto;z-index:50;background:var(--bg,#111);padding:46px 8px 8px;box-shadow:-4px 0 16px #0008}" :
      ".wrap{padding-top:46px!important}") + (hien ? "" : ".wrap{grid-template-columns:minmax(0,1fr)!important}.wrap>:nth-child(2){display:none!important}");
    $("dq_menu").textContent = window.innerWidth < 600 ? "☰" : hien ? "☰ Ẩn menu" : "☰ Hiện menu";
  } catch (_) {}
}
$("dq_menu").onclick = () => dq_menu(!_dq_menu);

// ── tab dưới ──
document.querySelectorAll("#day button").forEach((b) => b.onclick = () => chon_tab(b.dataset.tab));
function chon_tab(t) {
  S.tab = t; document.querySelectorAll("#day button").forEach((x) => x.classList.toggle("bat", x.dataset.tab === t));
  $("tab_hn").classList.toggle("an", t !== "hn"); $("tab_sk").classList.toggle("an", t !== "sk"); $("tab_qt").classList.toggle("an", t !== "qt");
  $("tab_ba").classList.toggle("an", t !== "ba"); $("app").classList.toggle("che_bang", t === "ba");
  $("tieu_de").classList.toggle("an", t === "qt" || t === "ba"); $("mini_log").classList.toggle("an", t === "qt" || t === "ba");
  if (t === "qt") ve_qt(); else if (t === "ba") ve_ba(); else ve_noi();
}

// ── mini log (11/12): log nằm ở máy; chỉ tải khi ô log đang mở + trang đang hiện, mỗi lần chỉ lấy phần mới ──
let _log_t = 0; const LG = { tk: null, dau: 0, cuoi: null, dong: [], dang: false };
function ve_log(day_xuong) {
  const p = $("log_noi"), cuoi_xuong = day_xuong || p.scrollHeight - p.scrollTop - p.clientHeight < 30;
  p.textContent = LG.dong.length ? LG.dong.map((x) => x.replace(/\t/g, "  ")).join("\n") : "(chưa có log)";
  if (cuoi_xuong) p.scrollTop = p.scrollHeight;
}
async function nap_log() {
  clearTimeout(_log_t);
  const tk = chon_ds()[0];
  if (!tk || !$("mini_log").open || $("mini_log").classList.contains("an") || document.hidden) { _log_t = setTimeout(nap_log, 5000); return; }
  try {
    const goc = `/api/acc/${encodeURIComponent(tk)}/logs?limit=80`;
    if (tk !== LG.tk || LG.cuoi == null) {                     // acc mới / lần đầu mở: 80 dòng cuối
      const j = await api("GET", goc);
      Object.assign(LG, { tk, dau: j.dau || 0, cuoi: j.cuoi ?? null, dong: j.log || [] }); ve_log(true);
    } else {                                                    // chỉ phần mới từ lần trước
      const j = await api("GET", `${goc}&sau=${LG.cuoi}`);
      if (j.moi) { LG.dong = []; LG.dau = 0; }
      if ((j.log || []).length) { LG.dong.push(...j.log); if (LG.dong.length > 2000) { LG.dong.splice(0, LG.dong.length - 2000); LG.dau = 1; } ve_log(false); }
      LG.cuoi = j.cuoi ?? LG.cuoi;
    }
  } catch (x) { $("log_noi").textContent = x.message; }
  _log_t = setTimeout(nap_log, 5000);
}
$("log_noi").onscroll = async () => {                       // cuộn lên đầu → tải thêm phần cũ (chỉ khi xem)
  const p = $("log_noi");
  if (p.scrollTop > 20 || LG.dang || !LG.tk || LG.cuoi == null || LG.dau <= 0) return;
  LG.dang = true;
  try {
    const j = await api("GET", `/api/acc/${encodeURIComponent(LG.tk)}/logs?limit=80&truoc=${LG.dau}`);
    const cao = p.scrollHeight; LG.dong.unshift(...(j.log || [])); LG.dau = j.dau || 0; ve_log(false); p.scrollTop = p.scrollHeight - cao;
  } catch (_) {} finally { LG.dang = false; }
};
$("mini_log").ontoggle = () => { LG.cuoi = null; nap_log(); };
document.addEventListener("visibilitychange", () => { if (!document.hidden && $("mini_log").open) nap_log(); });

// ── điều khiển acc ──
async function lenh(action, tks) {
  if (!tks.length) return bao("chưa chọn acc");
  if (action === "logout_acc" && tks.length > 1 && !confirm(`Đăng xuất ${tks.length} acc?`)) return;
  try { const result=await api("POST", "/api/acc/action", { tks, action }); bao(result.bao || { start: "▶ đã gửi lệnh chạy", stop: "⏹ đã tạm dừng các mục đã tích hợp", logout_acc: "⏏ đang đăng xuất" }[action]); }
  catch (x) { bao(x.message); }
}
$("a_chay").onclick = () => lenh("start", chon_ds()); $("a_dung").onclick = () => lenh("stop", chon_ds()); $("a_xuat").onclick = () => lenh("logout_acc", chon_ds());
$("q_chay").onclick = () => lenh("start", chon_ds()); $("q_dung").onclick = () => lenh("stop", chon_ds()); $("q_xuat").onclick = () => lenh("logout_acc", chon_ds());
$("q_chay").title = "▶ Chạy acc đang chọn"; $("q_dung").title = "⏹ Dừng (vẫn online)"; $("q_xuat").title = "⏏ Đăng xuất acc";
$("a_luu_mk").onclick = async () => {
  const mk = $("a_mk").value; if (!mk) return bao("nhập MK game mới");
  try { await api("POST", "/api/acc/game-password", { tk: chon_ds()[0], mk }); $("a_mk").value = ""; bao("đã lưu MK game — dùng ở lần đăng nhập kế tiếp"); } catch (x) { bao(x.message); }
};
function nhom_ql() { return (S.toi.nhom_ids || []).map((x) => [x, (S.toi.nhom_ten || {})[x] || x]); }
$("q_them").onclick = async () => {
  const kq = await hoi("+ Thêm acc", [{ ma: "nhom", nhan: "Nhóm", kieu: "chon", ds: nhom_ql() }, { ma: "loai", nhan: "Loại", kieu: "chon", ds: [["tv", "👤 Người chơi"], ["clone", "🤖 Clone"]] }, { ma: "tk", nhan: "TK game" },
    { ma: "mk", nhan: "MK game", kieu: "password" }, { ma: "sv", nhan: "Server game (bắt buộc)" }], "Thêm");
  if (!kq) return;
  try { const j_ = await api("POST", `/api/groups/${encodeURIComponent(kq.nhom)}/accounts`, { tk: kq.tk, mk: kq.mk, sv: kq.sv || null, loai: kq.loai }); bao(j_ && j_.khoi_phuc ? "đã thêm · lấy lại cài đặt cũ của acc" : "đã thêm"); } catch (x) { bao(x.message); }
};
$("q_sua").onclick = async () => {
  const ds = chon_ds(); if (ds.length !== 1) return bao("chọn đúng 1 acc để sửa");
  const a = S.acc[ds[0]];
  const kq = await hoi("✏ Sửa TK / MK game", [{ ma: "tk", nhan: "TK game", gt: a.tk }, { ma: "mk", nhan: "MK game mới (trống = giữ)", kieu: "password" },
    { ma: "sv", nhan: "Server game (bắt buộc)", gt: a.sv },{ma:"loai",nhan:"Loại",kieu:"chon",ds:[["tv","Người chơi"],["clone","Clone"]],gt:a.loai}, { kieu: "ghi", nhan: "Đăng xuất game trước khi sửa tài khoản." }], "Lưu");
  if (!kq) return; const b = { sv: kq.sv || null, loai:kq.loai }; if (kq.tk && kq.tk !== a.tk) b.tk_moi = kq.tk; if (kq.mk) b.mk = kq.mk;
  try { await api("PUT", `/api/groups/${encodeURIComponent(a.nhom_id)}/accounts/${encodeURIComponent(a.tk)}`, b); bao("đã lưu"); } catch (x) { bao(x.message); }
};
$("q_reset").onclick = async () => {
  const ds = chon_ds("tv"); if (!ds.length) return bao("chọn acc Thành viên");
  if (!confirm(`Reset Member ${ds.length} acc? Chủ cũ bị đăng xuất web ngay, phải kích hoạt lại bằng TK + MK game.`)) return;
  for (const tk of ds) { try { await api("POST", `/api/groups/${encodeURIComponent(S.acc[tk].nhom_id)}/accounts/${encodeURIComponent(tk)}/reset-member`, {}); } catch (x) { bao(x.message); } }
  bao("đã reset");
};
$("q_xoa").onclick = async () => {
  const ds = chon_ds(); if (!ds.length) return bao("chưa chọn acc");
  if (!confirm(`Xoá ${ds.length} acc khỏi nhóm? Acc đang chạy sẽ bị đăng xuất.`)) return;
  for (const tk of ds) { try { await api("DELETE", `/api/groups/${encodeURIComponent(S.acc[tk].nhom_id)}/accounts/${encodeURIComponent(tk)}`); } catch (x) { bao(x.message); } }
  S.chon.clear(); bao("đã xoá");
};
$("q_luu_mau").onclick = async () => {
  const ds = chon_ds(S.loai); if (!ds.length) return bao("chọn acc mẫu");
  const kq = await hoi("💾 Lưu mẫu từ acc đầu tiên đang chọn", [{ ma: "ten", nhan: "Tên mẫu" }], "Lưu"); if (!kq) return;
  const a = S.acc[ds[0]];
  try { await api("POST", `/api/groups/${encodeURIComponent(a.nhom_id)}/presets`, { ten: kq.ten, loai: a.loai, cfg: (S.cfg[ds[0]] || {}).cfg || {} }); bao("đã lưu mẫu"); } catch (x) { bao(x.message); }
};
$("q_mau").onclick = async () => {
  const ds = chon_ds(S.loai); if (!ds.length) return bao("chưa chọn acc");
  const nhom = S.acc[ds[0]].nhom_id; let mau = {};
  try { mau = (await api("GET", `/api/groups/${encodeURIComponent(nhom)}/presets`)).mau; } catch (x) { return bao(x.message); }
  const hop = Object.entries(mau).filter(([, m]) => m.loai === S.loai);
  if (!hop.length) return bao(`nhóm ${nhom} chưa có mẫu ${S.loai === "tv" ? "TV" : "Clone"}`);
  const kq = await hoi(`📋 Áp mẫu cho ${ds.length} acc ${S.loai === "tv" ? "TV" : "Clone"}`, [{ ma: "ten", nhan: "Mẫu", kieu: "chon", ds: hop.map(([t]) => [t, t]) },
    { kieu: "ghi", nhan: "Chỉ ghi các mục có trong mẫu, mục khác của từng acc giữ nguyên." }], "Áp"); if (!kq) return;
  const cfg = {...mau[kq.ten].cfg};delete cfg.pd_jade;delete cfg.pd_donate;delete cfg.pd_resolve; if (!Object.keys(cfg).length) return bao("mẫu rỗng");
  try { await api("PATCH", "/api/acc/config", { tks: ds, patch: cfg }); await nap_cfg(); ve_noi(); bao("đã áp mẫu"); } catch (x) { bao(x.message); }
};

// ── Quản trị (Chủ quản) ──
async function ve_qt() {
  const k = $("tab_qt"), g_ = $("giua"), cuon = g_.scrollTop;
  if (!k.childElementCount) k.replaceChildren(el("div", { class: "phu", text: "đang tải…" }));     // (12/12) làm mới: giữ trang cũ tới khi có dữ liệu → không nhảy về đầu
  let nhom, lead, wk, chu;
  try { [nhom, lead, wk, chu] = await Promise.all([api("GET", "/api/admin/groups"), api("GET", "/api/admin/leads"), api("GET", "/api/admin/workers"), api("GET", "/api/admin/owner")]); }
  catch (x) { k.replaceChildren(el("div", { class: "loi", text: x.message })); return; }
  nhom = nhom.nhom; lead = lead.lead; wk = wk.worker; chu = chu.user;
  const ds_nhom = nhom.map((n) => [n.id, `${n.id} · ${n.ten}`]);
  const tb = el("table", {}, el("tr", {}, el("th", { text: "Nhóm (người chơi + clone ≤ 65)" }), el("th", { text: "Lead cầm" }), el("th", { text: "" })));
  for (const n of nhom) {
    const cam = lead.filter((l) => l.nhom_ids.includes(n.id)).map((l) => l.user);
    tb.append(el("tr", {}, el("td", { text: `${n.id} · ${n.ten}` }), el("td", { text: cam.join(", ") || "—" }),
      el("td", {}, el("button", { text: "Đổi tên", onclick: async () => { const kq = await hoi("Đổi tên nhóm", [{ ma: "ten", nhan: "Tên", gt: n.ten }]); if (kq) { try { await api("PUT", `/api/admin/groups/${encodeURIComponent(n.id)}`, { ten: kq.ten }); } catch (x) { bao(x.message); } ve_qt(); mo_app(); } } }),
        el("button", { class: "do", text: "🗑", title: "xoá nhóm (phải hết acc)", onclick: async () => { if (!confirm(`Xoá nhóm ${n.id}?`)) return; try { await api("DELETE", `/api/admin/groups/${encodeURIComponent(n.id)}`); } catch (x) { bao(x.message); } ve_qt(); } }))));
  }
  const tl = el("table", {}, el("tr", {}, el("th", { text: "Lead" }), el("th", { text: "Web" }), el("th", { text: "Nhóm cầm" }), el("th", { text: "" })));
  for (const l of lead) {
    tl.append(el("tr", {}, el("td", { text: l.user }), el("td", { text: l.on ? "🟢 đang vào" : l.luc ? `⚪ rời ${gio_ngan(l.luc)}` : "⚪ chưa vào" }), el("td", { text: l.nhom_ids.map((i) => { const x = nhom.find((n) => n.id === i); return x ? `${x.ten} (${i})` : i; }).join(", ") || "—" }), el("td", {},
      el("button", { text: "Nhóm", onclick: async () => { const kq = await hoi(`Nhóm cho ${l.user}`, [{ ma: "ids", nhan: "Nhóm cầm (tick chọn)", kieu: "nhieu", ds: nhom.map((x) => [x.id, `${x.ten} (${x.id})`]), gt: l.nhom_ids }]); if (!kq) return;
        try { await api("PUT", `/api/admin/leads/${encodeURIComponent(l.user)}`, { nhom_ids: kq.ids }); } catch (x) { bao(x.message); } ve_qt(); } }),
      el("button", { text: "Đổi MK", onclick: async () => { const kq = await hoi(`Đổi MK web của ${l.user}`, [{ ma: "mk", nhan: "MK mới", kieu: "password" }, { kieu: "ghi", nhan: "Lead bị đăng xuất mọi nơi." }]); if (!kq) return;
        try { await api("POST", `/api/admin/leads/${encodeURIComponent(l.user)}/reset-pw`, { mk: kq.mk }); bao("đã đổi"); } catch (x) { bao(x.message); } } }),
      el("button", { class: "do", text: "🗑", onclick: async () => { if (!confirm(`Xoá Lead ${l.user}?`)) return; try { await api("DELETE", `/api/admin/leads/${encodeURIComponent(l.user)}`); } catch (x) { bao(x.message); } ve_qt(); } }))));
  }
  const tw = el("table", {}, el("tr", {}, el("th", { text: "Worker" }), el("th", { text: "Trạng thái" }), el("th", { text: "Nhân" }), el("th", { text: "CPU" }), el("th", { text: "RAM" }), el("th", { text: "" })));
  for (const w of wk) {
    tw.append(el("tr", {}, el("td", { text: w.nhom.join(" + ") }), el("td", { text: w.song ? `🟢 pid ${w.pid}` : "🔴 không chạy" }), el("td", { text: w.core ?? "—" }),
      el("td", { text: w.cpu == null ? "—" : `${w.cpu}%` }), el("td", { text: w.ram_mb == null ? "—" : `${w.ram_mb} MB` }),
      el("td", {}, el("button", { text: "↻ Khởi động lại", onclick: async () => { if (!confirm(`Khởi động lại Worker ${w.nhom_id}? Acc nhóm này mất kết nối vài giây rồi tự vào lại.`)) return;
        try { await api("POST", `/api/admin/workers/${encodeURIComponent(w.nhom_id)}/restart`, {}); bao("đã khởi động lại"); } catch (x) { bao(x.message); } ve_qt(); } }))));
  }
  k.replaceChildren(
    el("div", { class: "cum" }, el("h3", { text: "Nhóm" }), tb, el("button", { text: "+ Tạo nhóm", onclick: async () => {
      const kq = await hoi("+ Tạo nhóm (chứa cả người chơi + clone, tối đa 65 acc)", [{ ma: "ten", nhan: "Tên nhóm" }], "Tạo");
      if (!kq) return; try { await api("POST", "/api/admin/groups", kq); } catch (x) { bao(x.message); } ve_qt(); mo_app(); } })),
    el("div", { class: "cum" }, el("h3", { text: "👑 Chủ quản (chỉ 1 tài khoản)" }), el("div", { class: "ghi", text: `Tên đăng nhập: ${chu || "—"} — đưa TK / MK này cho người tin cậy quản hộ từ xa. Đổi xong mọi phiên Chủ quản cũ bị đăng xuất.` }),
      el("button", { class: chu ? "" : "xanh", text: chu ? "✏ Đổi tên / MK Chủ quản" : "➕ Tạo tài khoản Chủ quản (để vào từ xa)", onclick: async () => {
        const kq = await hoi(chu ? "Đổi Chủ quản" : "Tạo Chủ quản", [{ ma: "user", nhan: "Tên đăng nhập", gt: chu || "" }, { ma: "mk", nhan: chu ? "MK web mới (trống = giữ)" : "MK web (≥ 8 ký tự)", kieu: "password" }], "Lưu");
        if (!kq) return; try { await api("PUT", "/api/admin/owner", { user: kq.user.trim(), mk: kq.mk || null }); bao("đã đổi Chủ quản"); } catch (x) { bao(x.message); } ve_qt(); } })),
    el("div", { class: "cum" }, el("h3", { text: "Lead (1 Lead cầm nhiều nhóm · 1 nhóm nhiều Lead)" }), tl, el("button", { text: "+ Cấp Lead", onclick: async () => {
      const kq = await hoi("+ Cấp Lead", [{ ma: "user", nhan: "Tên đăng nhập" }, { ma: "mk", nhan: "MK web", kieu: "password" }, { ma: "ids", nhan: "Nhóm cầm (tick chọn)", kieu: "nhieu", ds: nhom.map((x) => [x.id, `${x.ten} (${x.id})`]), gt: [] }], "Cấp");
      if (!kq) return; try { await api("POST", "/api/admin/leads", { user: kq.user, mk: kq.mk, nhom_ids: kq.ids }); } catch (x) { bao(x.message); } ve_qt(); } })),
    el("div", { class: "cum" }, el("h3", { text: "Worker (mỗi nhóm 1 tiến trình)" }), tw, el("button", { text: "↻ Làm mới", onclick: ve_qt })),
    S.toi.may ? el("div", { class: "cum" }, el("h3", { text: "👁 Acc giám sát (chung mọi nhóm)" }),
      el("div", { class: "ghi", text: "1 acc giám sát chọn nhiều nhóm, chỉ đăng nhập 1 lần — chỉ sửa được ở cửa sổ máy farm" }),
      el("button", { text: "👁 Mở bảng acc giám sát", onclick: () => sua_gs_chung() })) : "",
    S.toi.may ? ($("khung_ngoai") || el("div", { class: "cum", id: "khung_ngoai" })) : "");      // giữ khung 🌐 cũ (trang không ngắn lại)          // (11/12) Kết nối Web & Telegram chỉ ở máy farm
  g_.scrollTop = cuon;
  if (S.toi.may) ve_ngoai();
}

// ── 🌐 Kết nối Web & Telegram (Quick Tunnel tự giám sát + Bot Telegram có sẵn — thiết kế mục 6) ──
async function ve_ngoai() {
  const k = $("khung_ngoai"); if (!k) return;
  let n;
  try { n = await api("GET", "/api/admin/ngoai"); }
  catch (x) { k.replaceChildren(el("h3", { text: "🌐 Kết nối Web & Telegram" }), el("div", { class: "ghi", text: x.message })); return; }
  // (12/12, người dùng) bỏ nút 💾: đổi ô nào là LƯU NGAY (chọn / tick: lúc đổi · ô chữ: rời ô hoặc Enter); link + trạng thái tự cập nhật 3 s/lần
  //   mà không vẽ lại các ô đang gõ.
  const chon = el("select", {}, ...[["tat", "Tắt — chỉ dùng trong máy"], ["quick", "Quick Tunnel (0đ, link tự đổi, bot Tele tự cập nhật)"], ["tay", "Link dán tay / tên miền riêng"]].map(([v, t]) => el("option", { value: v, text: t })));
  chon.value = n.che_do;
  const link_tay = el("input", { value: n.link_tay || "", placeholder: "https://ten-mien-cua-ban (tự lưu)" });
  const tu_bat = el("input", { type: "checkbox" }); tu_bat.checked = n.tu_bat !== false;
  const link = el("a", { target: "_blank", rel: "noopener" });
  const dong_tt = el("div", { class: "ghi" });
  const dong_bot = el("div", { class: "ghi" }), dong_loi = el("div", { class: "loi" });
  let cur = n;
  const ve_tt = (m) => {
    cur = m;
    link.href = m.link || "#"; link.textContent = m.link || "(chưa có link)";
    dong_tt.textContent = `Trạng thái: ${m.trang_thai}` + (m.lan_day ? ` · đẩy Tele lúc ${new Date(m.lan_day * 1000).toLocaleTimeString("vi-VN")}` : "") +
      (m.che_do === "quick" && !m.co_cloudflared ? " · ⚠ thiếu cloudflared.exe cạnh exe" : "");
    const bb = m.bots[0];
    dong_bot.textContent = bb && bb.ten_bot ? `Bot: ${bb.ten_bot}` + (bb.nghe ? " · ✅ đang nối Telegram" : " · ❌ chưa nghe được Telegram") : "";
    dong_bot.style.display = dong_bot.textContent ? "" : "none";
    dong_loi.textContent = bb && bb.loi ? "⚠ " + bb.loi : ""; dong_loi.style.display = dong_loi.textContent ? "" : "none";
  };
  ve_tt(n);
  const cap_nhat = async () => { try { ve_tt(await api("GET", "/api/admin/ngoai")); } catch (_) {} };
  clearInterval(S._hen_ngoai);
  S._hen_ngoai = setInterval(() => { if (!document.body.contains(k)) { clearInterval(S._hen_ngoai); return; } cap_nhat(); }, 3000);
  const luu = async (m, u, body, ok) => { try { const j = await api(m, u, body); if (ok) bao(typeof ok === "function" ? ok(j) : ok); cap_nhat(); return j; } catch (x) { bao(x.message); return null; } };
  const goi_ = async (m, u, body, ok) => { const j = await luu(m, u, body, ok); if (j) ve_ngoai(); return j; };   // nút đổi cả khung (thêm / bỏ bot)
  chon.onchange = () => {
    const d = { che_do: chon.value };
    if (chon.value === "tay") { const lt = link_tay.value.trim(); if (lt) d.link_tay = lt; }
    luu("PUT", "/api/admin/ngoai", d, chon.value === "quick" ? "đã bật Quick Tunnel — khoảng 10–30 giây có link" :
      chon.value === "tay" ? (link_tay.value.trim() ? "đã chuyển sang link dán tay" : "dán link vào ô Link dán tay (tự lưu)") : "đã tắt — chỉ dùng trong máy");
  };
  link_tay.onchange = () => {
    const lt = link_tay.value.trim();
    if (lt && !/^https:\/\/[A-Za-z0-9.-]+(:\d+)?\/?$/.test(lt)) { bao("link dán tay phải dạng https://ten-mien"); return; }
    luu("PUT", "/api/admin/ngoai", { link_tay: lt }, "đã lưu link dán tay");
  };
  link_tay.onkeydown = (e) => { if (e.key === "Enter") link_tay.blur(); };
  tu_bat.onchange = () => luu("PUT", "/api/admin/ngoai", { tu_bat: tu_bat.checked }, tu_bat.checked ? "đã bật: mở app là tự chạy lại tunnel" : "đã tắt tự bật lại");
  // 1 app = 1 bot (người dùng 11/12) — cần bot khác thì chép thư mục app ra chạy riêng
  const b = n.bots[0] || null;
  const ten = el("input", { value: b ? b.ten : "", placeholder: "vd Bot Bang A" });
  const tok = el("input", { type: "password", autocomplete: "new-password", placeholder: b && b.co_token ? "•••••• đã lưu (dán token mới để đổi)" : "dán token từ @BotFather — tự lưu" });
  const own = el("input", { value: b ? b.owner_chat_id : "", placeholder: "id chat — bấm 🔍 Tự lấy Chat ID" });
  const nh = el("input", { value: b ? b.nhom_chat_id : "", placeholder: "-100… (tuỳ chọn)" });
  const bat = el("input", { type: "checkbox" }); bat.checked = b ? b.bat : true;
  const than = () => { const d = { ten: ten.value.trim(), owner_chat_id: own.value.trim(), nhom_chat_id: nh.value.trim(), bat: bat.checked }; if (tok.value.trim()) d.bot_token = tok.value.trim(); return d; };
  // lưu bot: đã có bot → sửa tại chỗ (không vẽ lại ô đang gõ); chưa có → cần token, tạo bot rồi vẽ lại khung 1 lần
  const luu_bot = async () => {
    if (b) {
      const co_tok = !!tok.value.trim();
      const j = await luu("PUT", `/api/admin/ngoai/bot/${b.id}`, than(), co_tok ? "đã lưu token mới" : "đã lưu");
      if (j && co_tok) { tok.value = ""; tok.placeholder = "•••••• đã lưu (dán token mới để đổi)"; }
      return j ? b.id : null;
    }
    if (!tok.value.trim()) { bao("dán Bot Token trước — các ô khác tự lưu cùng"); return null; }
    const j = await luu("POST", "/api/admin/ngoai/bot", than(), "đã nối bot — nhắn 1 tin cho bot rồi bấm 🔍 Tự lấy Chat ID");
    if (j) ve_ngoai();
    return j ? (j.bots[0] || {}).id || null : null;
  };
  for (const o of [ten, tok, own, nh]) { o.onchange = luu_bot; o.onkeydown = (e) => { if (e.key === "Enter") o.blur(); }; }
  bat.onchange = luu_bot;
  // 🔍 / 🧪: token đang gõ dở (chưa rời ô) → lưu trước rồi làm tiếp
  const bot_id = async () => (b && !tok.value.trim()) ? b.id : await luu_bot();
  const khung_bot = el("div", { class: "khung_bot" },
    el("div", { class: "luoi_cd" },
      el("label", {}, "Tên gợi nhớ", ten), el("label", {}, "Bot Token", tok),
      el("label", {}, "Chat Chủ quản", own), el("label", {}, "Nhóm Bang (tuỳ chọn)", nh)),
    el("div", { class: "hang_link" },
      el("label", { class: "chk" }, bat, " Bật bot"),
      el("button", { text: "🔍 Tự lấy Chat ID", title: "nhắn 1 tin bất kỳ cho bot (chat riêng) rồi bấm", onclick: async () => { const id = await bot_id(); if (!id) return; const j = await luu("POST", `/api/admin/ngoai/bot/${id}/chat-id`, {}, (j) => `đã điền Chat ID ${j.chat}` + (j.ten ? ` (${j.ten})` : "")); if (j && j.chat) own.value = j.chat; } }),
      el("button", { text: "🧪 Test & Đẩy link ngay", onclick: async () => { const id = await bot_id(); if (id) luu("POST", `/api/admin/ngoai/bot/${id}/thu`, {}, (j) => (j.ok ? "✅ " : "⚠ ") + j.bao); } }),
      b ? el("button", { class: "do", text: "🗑 Bỏ nối bot", onclick: () => { if (confirm("Bỏ nối bot này (xoá token khỏi app)?")) goi_("DELETE", `/api/admin/ngoai/bot/${b.id}`, undefined, "đã bỏ nối bot"); } }) : ""),
    dong_bot, dong_loi);
  k.replaceChildren(el("h3", { text: "🌐 Kết nối Web & Telegram" }),
    el("div", { class: "hang_link" }, el("b", { text: "Link hiện tại: " }), link,
      el("button", { text: "📋 Copy", onclick: async () => { if (!cur.link) return bao("chưa có link"); try { await navigator.clipboard.writeText(cur.link); bao("đã chép link"); } catch (_) { prompt("Chép link:", cur.link); } } }),
      el("button", { text: "⛔ Tắt tunnel", title: "tắt link từ xa (bot vẫn chạy) — bấm 🔄 để mở lại, ra link mới", onclick: async () => { if (!confirm("Tắt tunnel? Link từ xa ngừng hoạt động tới khi bấm 🔄.")) return; luu("POST", "/api/admin/ngoai/tat", {}, "đã tắt tunnel"); } }),
      el("button", { class: "xanh", text: "🔄 Tạo lại Tunnel & Đẩy lên Tele", onclick: async () => { const j = await luu("POST", "/api/admin/ngoai/lam-moi", {}, (j) => (j.ok === false ? "⚠ " : "") + (j.bao || "đang tạo lại — khoảng 10–30 giây sau có link mới")); if (j && j.ok !== false && chon.value === "tat") chon.value = "quick"; } }),
      el("button", { text: "📤 Đẩy lại lên Tele", onclick: () => luu("POST", "/api/admin/ngoai/day-tele", {}, (j) => j.ok ? "đã đẩy lên Telegram" : "Telegram lỗi: " + j.loi) })),
    dong_tt,
    el("div", { class: "hang_link" }, el("label", {}, "Chế độ ", chon), el("label", {}, "Link dán tay ", link_tay),
      el("label", { class: "chk", title: "thay exe / khởi động lại máy rồi mở app: tự chạy lại tunnel + đẩy link lên Telegram, nhắn Chủ quản đã online lại" }, tu_bat, " Tự bật lại khi mở app")),
    el("div", { class: "ghi", text: "Đổi ô nào là tự lưu (ô chữ: bấm ra ngoài hoặc Enter)." }),
    el("h4", { text: "🤖 Bot Telegram (1 app = 1 bot · cần bot khác thì chép thư mục app ra chạy riêng)" }), khung_bot,
    el("div", { class: "ghi", text: "Mở web từ nút Telegram: chat Chủ quản vào thẳng quyền Chủ quản; Lead / Member đăng nhập 1 lần, tích ☑ Nhớ đăng nhập cho Telegram này thì lần sau vào thẳng (Thoát Web / Reset / đổi MK là hết nhớ). Link mới tự đẩy lên bot: nút Menu \"🌐 Mở Web Bot\" (mọi người), tin ghim ở nhóm Bang (bot cần là admin được ghim), nhắn Chủ quản. Lệnh: /web lấy link (Chủ quản, nhóm Bang, người trong nhóm Bang) · /reset_tunnel (chỉ Chủ quản) · /id. Link đổi thì trình duyệt đăng nhập lại 1 lần." }));
}

// ── 🗂 Bảng acc: LƯỚI KIỂU EXCEL như bảng Bot Thẳng / Tool (bang_tk.Bang; người dùng 11/12) ──
// Chọn ô / kéo chọn vùng / Shift+mũi tên · gõ là sửa (F2 / Enter / bấm đúp giữ chữ cũ) · Enter ↓ Tab → Esc thôi · Delete xoá vùng
// Ctrl+A / C / X / V (dán từ Excel nhiều ô) · kéo ô vuông góc vùng để điền xuống (số cuối tự tăng như bot) · cột # bấm = tích acc
// (Shift = tích liền dải), # tiêu đề = tích hết / bỏ hết. Dòng trống cuối nhóm: gõ TK + MK là thêm acc.
const COT_TV = [["tk", "Tài khoản", 1], ["mk", "Mật khẩu", 1], ["sv", "SV", 1], ["uid", "UID"], ["ten_nv", "Nhân vật"], ["ten_bang","Bang hội"], ["cap", "Lv"], ["ngoc", "Tiên Ngọc"], ["dao", "Đào"]];
const COT_CL = [["ten_moi", "Tên mới", 1], ["canh_gioi", "Cảnh giới"], ["yeu_luc", "Yêu Lực"]];
S.ba = { hoan: [], lai: [], nhom: "", loai: "all", tim: "", chi_loi: false, phan: [], moc: null, nhap: {}, vung: null, dang: [0, 0], neo: [0, 0], sua: null, keo: null, fill: null, cot: [], dong: [], khoa: "" };

// thẻ = 1 nhóm (chứa trực tiếp cả người chơi + clone, tối đa 65 acc) · "" = Tất cả
// phần của bảng khoá theo g = "<nhóm>|tv" hoặc "<nhóm>|clone"
const g_nhom = (g) => g.slice(0, g.lastIndexOf("|")), g_loai = (g) => g.slice(g.lastIndexOf("|") + 1), g_cua = (a) => a.nhom_id + "|" + a.loai;
function cac_the() {
  const ten = S.toi.nhom_ten || {};
  return (S.toi.nhom_ids || []).map((id) => [id, ten[id] || id]);
}
function cap_cua(id) {                                     // → [{g, loai}] các phần của thẻ (người chơi trên, clone dưới)
  if (!id) return null;
  return [{ g: id + "|tv", loai: "tv" }, { g: id + "|clone", loai: "clone" }];
}
function ds_ba() {
  const b = S.ba, cap = cap_cua(b.nhom), gs = cap && new Set(cap.map((x) => x.g)), nd = !cap && b.nhom_ds && b.nhom_ds.size ? b.nhom_ds : null;
  return (S.thu_tu || Object.values(S.acc)).filter((a) => (!gs || gs.has(g_cua(a))) && (!nd || nd.has(a.nhom_id)) && (b.loai === "all" || a.loai === b.loai) && (!b.chi_loi || a.loi) &&
    (!b.tim || a.tk.toLowerCase().includes(b.tim) || (a.ten_nv || "").toLowerCase().includes(b.tim) || String(a.uid || "").includes(b.tim)||(a.ten_bang||"").toLowerCase().includes(b.tim)||(a.id_bang||"").includes(b.tim)));
}
function so_dep(v) { return typeof v === "number" ? v.toLocaleString("vi-VN") : (v ?? ""); }
function nhap_cua(g) { const b = S.ba; return (b.nhap[g] = b.nhap[g] || []); }
function gh_the(id) { return (S.toi.gioi_han || {})[id || S.ba.nhom] || { tv: S.toi.toi_da || 65, clone: S.toi.toi_da || 65, tong: S.toi.toi_da || 65 }; }
function dem_loai(g) { return (S.thu_tu || []).filter((a) => g_cua(a) === g).length + nhap_cua(g).length; }
function day_phan(g, loai) {                                // đã đủ? → chữ báo, chưa thì ""
  const gh = gh_the(), td = gh.tong;
  if (dem_the() >= td) return `đã đủ ${td} acc (người + clone)`;
  if (dem_loai(g) >= gh[loai]) return `đã đủ ${gh[loai]} acc ${loai === "tv" ? "người chơi" : "clone"} (Chủ quản đặt)`;
  return "";
}
function dem_the() {                                       // số acc thật + dòng nháp của thẻ (giới hạn 65)
  const cap = cap_cua(S.ba.nhom) || [];
  return cap.reduce((t, x) => t + (S.thu_tu || []).filter((a) => g_cua(a) === x.g).length + nhap_cua(x.g).length, 0);
}
// dòng: {a} acc thật · {g, n} dòng nháp của nhóm g · phần: [{g, loai, ten, tu, den, them}] (tiêu đề + nút thêm dòng)
function dung_dong() {
  const b = S.ba, ds = ds_ba(), dong = [], phan = [], cap = cap_cua(b.nhom), sua_tu_do = !b.tim && !b.chi_loi;
  if (cap) {
    for (const { g, loai } of cap) {
      if (b.loai !== "all" && b.loai !== loai) continue;
      const tu = dong.length;
      ds.filter((a) => g_cua(a) === g).forEach((a) => dong.push({ a }));
      if (sua_tu_do) {
        // (người dùng 11/12) loại đã đặt số tối đa → hiện sẵn đủ ô trống tới số đó; không đặt → có đến đâu thêm đến đó (nút ＋ Thêm dòng)
        const gh = gh_the(), nh = nhap_cua(g);
        if (gh[loai + "_dat"]) while (dem_loai(g) < gh[loai] && dem_the() < gh.tong) nh.push({});
        nh.forEach((x, n) => dong.push({ g, n }));
      }
      phan.push({ g, loai, tu, den: dong.length, them: sua_tu_do, ten: loai === "tv" ? "👤 Người chơi" : "🤖 Clone" });
    }
  } else {                                                 // Tất cả: theo từng nhóm — nhóm 1 (người chơi rồi clone), nhóm 2 (người chơi rồi clone)…
    const nhom = [...new Set(ds.map((a) => a.nhom_id))].sort((x, y) => String(x).localeCompare(String(y), "vi", { numeric: true }));
    for (const n of nhom) for (const loai of ["tv", "clone"]) {
      const g = n + "|" + loai, tu = dong.length;
      ds.filter((a) => g_cua(a) === g).forEach((a) => dong.push({ a }));
      if (dong.length > tu) phan.push({ g, loai, tu, den: dong.length, them: false, ten: `Nhóm ${(S.toi.nhom_ten || {})[n] || n} · ${loai === "tv" ? "👤 Người chơi" : "🤖 Clone"}` });
    }
  }
  b.phan = phan; return dong;
}
function dung_cot() {                                      // bảng chung lấy cột người chơi làm chuẩn; chỉ lọc Clone mới thêm cột của Tool
  return [...COT_TV, ...(S.ba.loai === "clone" ? COT_CL : []), ["tt", "Trạng thái"]];
}
function gio_ngan(t) { const d = new Date(t * 1000), n = new Date(); const hh = d.toTimeString().slice(0, 5); return d.toDateString() === n.toDateString() ? hh : `${d.getDate()}/${d.getMonth() + 1} ${hh}`; }
function o_gt(a, ma) {
  if (ma === "mk") return a.ghep ? "" : (mk_ro_dong(a.tk) ?? "••••");
  if (ma === "sv") return a.sv ?? "";
  if (ma === "tt") return chu_tt(a);
  if (ma === "web") return a.ghep ? "🔗 Bot Gói" : a.loai !== "tv" ? "—" : a.web_on ? "🟢 đang vào" : a.web_luc ? `⚪ rời ${gio_ngan(a.web_luc)}` : "⚪ chưa vào";
  if(ma==="ten_bang")return a.ten_bang||(a.id_bang?"#"+a.id_bang:a.online?"Đang đồng bộ":"—");
  if (ma === "cap") return a.cap ? "Lv." + a.cap : (a.online ? "…" : "—");
  if (ma === "ngoc") return a.ngoc === "" || a.ngoc == null ? (a.online ? "…" : "—") : so_dep(a.ngoc);
  if (ma === "dao") return a.dao === "" || a.dao == null ? (a.online ? "…" : "—") : so_dep(a.dao);
  return a[ma] ?? "";
}
function o_chu(d, ma) {                                    // chữ hiển thị của ô
  if (d.a) return String(o_gt(d.a, ma));
  const x = nhap_cua(d.g)[d.n]; if (!x) return "";
  if (ma === "mk") return x.mk ? "••••" : "";
  if (ma === "tt") return x.tk ? (x.mk || la_ghep(x.tk) ? "đang thêm…" : "⚠ thiếu MK") : "";
  return x[ma] ?? "";
}
function sua_duoc(d, ma) {
  const c = S.ba.cot.find((x) => x[0] === ma); if (!c || !c[2]) return false;
  if (ma === "ten_moi") return d.a ? d.a.loai === "clone" : g_loai(d.g) === "clone";
  return true;
}

function ve_ba() {
  const k = $("tab_ba"), b = S.ba;
  if (b.sua) return;
  const giu = k.querySelector(".luoi_cuon"); const cuon = giu ? [giu.scrollLeft, giu.scrollTop] : null; const g_ = $("giua"), cuon_g = g_.scrollTop;
  dong_bo_nhom(); b.nhom_ds = new Set(b.nhom ? [b.nhom] : []); b._nhom_cu = b.nhom;      // (12/12) 1 nhóm 1 lần như Bot Thẳng
  b.dong = dung_dong(); b.cot = dung_cot();
  // (11/12, lỗi thật) acc đang ẩn (lọc 👤 / 🤖, nhóm khác, ô tìm) KHÔNG được còn tích ngầm — trước đây lọc Clone xong
  // acc người chơi vẫn tích ẩn → Dời thành đi cả người chơi. Tích = đúng những dòng đang thấy trên bảng.
  { const thay = new Set(b.dong.filter((d) => d.a).map((d) => d.a.tk)); let bo = 0;
    for (const tk of [...S.chon]) if (!thay.has(tk)) { S.chon.delete(tk); bo++; }
    if (bo) setTimeout(() => doi_chon(), 0); }
  setTimeout(nap_mk, 0);
  k.replaceChildren();
  const the = el("div", { class: "the_nhom" });
  for (const [id, ten] of cac_the()) {      // (12/12, người dùng) bỏ "Tất cả" — bấm tab = mở nhóm đó (dấu tích riêng từng nhóm, như Bot Thẳng)
    const n = (S.thu_tu || []).filter((a) => a.nhom_id === id).length;
    the.append(el("button", { class: id === b.nhom ? "bat" : "", text: `${ten} (${n}/${S.toi.toi_da || 65})`,
      title: "mở nhóm này — acc đã tích của mỗi nhóm được giữ riêng", onclick: () => mo_nhom(id) }));
  }
  if (quan_ly()) {             // Chủ quản: thêm / đổi tên / xoá nhóm ngay trên Bảng acc
    the.append(el("button", { class: "xanh", text: "+ Nhóm", title: "tạo nhóm mới (người chơi + clone, tối đa 65 acc)", onclick: async () => {
      const kq = await hoi("+ Tạo nhóm (chứa cả người chơi + clone, tối đa 65 acc)", [{ ma: "ten", nhan: "Tên nhóm" }], "Tạo");
      if (!kq) return; let n; try { n = await api("POST", "/api/admin/groups", kq); } catch (x) { return bao(x.message); } await mo_app(); mo_nhom(n.id); } }));
    if (b.nhom) {
      const id = b.nhom, ten_ = (cac_the().find((x) => x[0] === id) || [id, id])[1];
      the.append(el("span", { class: "the_sua" }, el("button", { text: "✏️", title: "đổi tên / số acc tối đa của nhóm này", onclick: async () => {
        const gh = gh_the(id), td = gh.tong;
        const kq = await hoi("Sửa nhóm", [{ ma: "ten", nhan: "Tên", gt: ten_ },
          { ma: "tv_max", nhan: `Tối đa người chơi (trống = mặc định, chung ${td} acc)`, kieu: "number", gt: gh.tv < td ? gh.tv : "" },
          { ma: "clone_max", nhan: `Tối đa clone (trống = mặc định, chung ${td} acc)`, kieu: "number", gt: gh.clone < td ? gh.clone : "" },
          { kieu: "ghi", nhan: `Tổng người chơi + clone luôn ≤ ${td}.` }]); if (!kq) return;
        try { await api("PUT", `/api/admin/groups/${encodeURIComponent(id)}`, { ten: kq.ten, tv_max: kq.tv_max || null, clone_max: kq.clone_max || null }); } catch (x) { return bao(x.message); } await mo_app(); S.ba.nhom = id; ve_ba(); } }),
        el("button", { class: "do", text: "🗑", title: "xoá nhóm (phải hết acc)", onclick: async () => {
          if (!confirm(`Xoá nhóm ${ten_}? (nhóm phải hết acc)`)) return;
          try { await api("DELETE", `/api/admin/groups/${encodeURIComponent(id)}`); } catch (x) { return bao(x.message); } await mo_app(); mo_nhom("local"); } })));
    }
  }
  const loc = el("div", { class: "loc_ba" });
  for (const [v, t] of [["all", "Cả 2"], ["tv", "👤 Người chơi"], ["clone", "🤖 Clone"]])
    loc.append(el("button", { class: b.loai === v ? "bat" : "", text: t, onclick: () => { b.loai = v; b.vung = null; b.dang = [0, 0]; ve_ba(); } }));
  the.append(el("span", { class: "gian" }), loc);
  k.append(the);
  const tim = el("input", { placeholder: "🔎 tìm TK / nhân vật / UID / bang", value: b.tim });
  tim.oninput = () => { b.tim = tim.value.trim().toLowerCase(); ve_ba(); const t = $("tab_ba").querySelector(".thanh_ba input:not([type])"); t.focus(); t.setSelectionRange(t.value.length, t.value.length); };
  const loi_ = el("label", { class: "chk" }, el("input", { type: "checkbox" }), " chỉ acc lỗi"); loi_.firstChild.checked = b.chi_loi;
  loi_.firstChild.onchange = (e) => { b.chi_loi = e.target.checked; ve_ba(); };
  // (12/12, người dùng — như Bot Thẳng) khối điều khiển: Đã tích · nhóm này / Tất cả · nhóm này / Tất cả · mọi nhóm (chỉ Chủ quản)
  // × ▶ Chạy · ⏸ Dừng · ⏏ Đăng xuất; 2 hàng "Tất cả" theo nút lọc sẵn có Cả 2 / 👤 Người chơi / 🤖 Clone (b.loai); bên phải tích / bỏ tích nhanh
  const tat_ds = (moi) => (S.thu_tu || Object.values(S.acc)).filter((a) => S.acc[a.tk] && (moi || a.nhom_id === b.nhom) &&
    (b.loai === "all" || (a.loai === "clone" ? "clone" : "tv") === b.loai)).map((a) => a.tk);
  const ba_nut = (lay) => [["xanh", "▶ Chạy", "start"], ["dk_dung", "⏸ Dừng", "stop"], ["dk_xuat", "⏏ Đăng xuất", "logout_acc"]]
    .map(([lop, chu, viec]) => el("button", { class: lop, text: chu, onclick: () => { const ds = lay(); if (ds) lenh(viec, ds); } }));
  const chu_qn = S.toi.loai === "owner";
  const tich_ds = (ds, bat) => { ds.forEach((tk) => bat ? S.chon.add(tk) : S.chon.delete(tk)); to_tich(); doi_chon(); };
  const dong_vung = () => { const v = b.vung || [b.dang[0], 0, b.dang[0], 0]; return b.dong.slice(v[0], v[2] + 1).filter((d) => d.a).map((d) => d.a.tk); };
  const khoi_dk = el("div", { class: "khoi_dk" },
    el("div", { class: "dk_trai" },
      el("span", { class: "dk_nhan", text: "Đã tích · nhóm này" }), ...ba_nut(() => chon_ds()),
      el("span", { class: "dk_nhan", text: "Tất cả · nhóm này" + ({ tv: " · 👤", clone: " · 🤖" }[b.loai] || ""), title: "theo nút lọc Cả 2 / Người chơi / Clone" }), ...ba_nut(() => tat_ds(false)),
      ...(chu_qn ? [el("span", { class: "dk_nhan", text: "Tất cả · mọi nhóm" + ({ tv: " · 👤", clone: " · 🤖" }[b.loai] || ""), title: "theo nút lọc Cả 2 / Người chơi / Clone" }), ...ba_nut(() => tat_ds(true))] : [])),
    el("div", { class: "dk_phai" },
      el("button", { text: "☑ Tích dòng đang bôi đen", onclick: () => tich_ds(dong_vung(), true) }),
      el("button", { text: "☐ Bỏ tích dòng đang bôi đen", onclick: () => tich_ds(dong_vung(), false) })));
  k.append(khoi_dk);
  k.append(el("div", { class: "thanh_ba" },
    el("button", { text: "+ Thêm acc", onclick: () => $("q_them").click() }), el("button",{text:"Sửa acc",onclick:()=>$("q_sua").click()}),
    el("button", { text: "📋 Áp mẫu", onclick: () => { S.loai = loai_chon(); $("q_mau").click(); } }),
    el("button", { text: "💾 Lưu mẫu", onclick: () => { S.loai = loai_chon(); $("q_luu_mau").click(); } }),
    el("button", { class: "do", text: "🗑 Xoá acc đã tích", onclick: () => $("q_xoa").click() }),
    ...(S.ba.nhom && S.ba.nhom !== "*" ? thanh_bo() : []),
    el("a",{class:"pdlink",href:"/members",text:"Cấu hình chi tiết"}),
    S.toi.may ? el("button", { class: "nut_mk mk1" + (b.mk_xem === "chon" ? " bat" : ""), title: "chỉ cửa sổ máy farm — hiện MK các acc đang tích", onclick: () => hien_mk("chon") },
      b.mk_xem === "chon" ? mat_gach() : el("span", { text: "👁" }), el("span", { text: b.mk_xem === "chon" ? "Ẩn MK" : "Hiện MK" })) : "",
    S.toi.may ? el("button", { class: "nut_mk mk2" + (b.mk_xem === "het" ? " bat" : ""), title: "chỉ cửa sổ máy farm — hiện MK mọi acc trong bảng", onclick: () => hien_mk("het") },
      b.mk_xem === "het" ? mat_gach() : el("span", { text: "👁" }), el("span", { text: b.mk_xem === "het" ? "Ẩn tất cả MK" : "Hiện tất cả MK" })) : "",
    el("span", { class: "vach" }), tim, loi_,
    el("span", { class: "dem_65" }), el("span", { class: "mo dem_tich" })));
  // lưới
  const tb = el("table", { class: "luoi" });
  const goc = el("th", { class: "so", text: "#", title: "tích hết / bỏ hết" });
  goc.onclick = async () => { const ds = b.dong.filter((d) => d.a).map((d) => d.a.tk); const het = ds.length && ds.every((t) => S.chon.has(t)); ds.forEach((t) => het ? S.chon.delete(t) : S.chon.add(t)); to_tich(); await doi_chon(); };
  tb.append(el("thead", {}, el("tr", {}, goc, ...b.cot.map(([ma, t], c) => {
    const th = el("th", { class: ma === "tk" ? "dinh" : "", text: t }); th.onclick = () => { chon_vung([0, c], [b.dong.length - 1, c]); }; return th;
  }), el("th", { text: "Thao tác" }))));
  const than = el("tbody", {}), so_cot = b.cot.length + 2;
  const ve_dong = (d, r) => {
    const so = el("td", { class: "so" }); so.dataset.r = r; so.onclick = (e) => tich_dong(e, r);
    const tr = el("tr", {}, so); tr.dataset.r = r;
    b.cot.forEach(([ma], c) => { const o = el("td", { class: (ma === "tk" ? "dinh " : "") + (sua_duoc(d, ma) ? "" : "khoa") }); o.dataset.r = r; o.dataset.c = c; tr.append(o); });
    const bt = el("td", { class: "bt" });
    // (12/12) dòng ghép: 3 nút gửi sang Bot Gói trên máy — ▶ chạy lại / bắt đầu / khởi động tab · ⏸ tạm dừng · ⏏ dừng hẳn tab
    const gh = d.a && d.a.ghep;
    if (d.a) bt.append(el("button", { title: gh ? "▶ Bot Gói: chạy lại tab (chưa chạy → Bắt đầu / Khởi động)" : "▶ Chạy", text: "▶", onclick: () => lenh("start", [d.a.tk]) }),
      el("button", { title: gh ? "⏸ Bot Gói: tạm dừng tab (vẫn giữ game)" : "⏸ Dừng (vẫn online)", text: "⏸", onclick: () => lenh("stop", [d.a.tk]) }),
      el("button", { title: gh ? "⏏ Bot Gói: dừng hẳn tab" : "⏏ Đăng xuất acc", text: "⏏", onclick: () => lenh("logout_acc", [d.a.tk]) }));
    else bt.append(el("button", { title: "bỏ dòng nháp này", text: "✕", onclick: () => { nhap_cua(d.g).splice(d.n, 1); b.vung = null; ve_ba(); } }));
    tr.append(bt); than.append(tr);
  };
  for (const p of b.phan) {
    if (b.phan.length > 1 || !b.nhom) {
      // bấm dòng tiêu đề phần (👤 Người chơi / 🤖 Clone) = tích hết / bỏ hết acc của riêng phần đó
      const ds = b.dong.slice(p.tu, p.den).filter((d) => d.a).map((d) => d.a.tk), het = ds.length && ds.every((t) => S.chon.has(t));
      const tr = el("tr", { class: "dong_nhom", title: `bấm để ${het ? "bỏ tích" : "tích thêm hết"} ${p.ten}` }, el("td", { colspan: String(so_cot) },
        el("span", { class: "nhan_phan" }, el("span", { class: "tich_phan", text: het ? "✓" : "☐" }), el("span", { text: `${p.ten} (${ds.length})` }))));
      tr.onclick = async () => {                // (11/12, người dùng) bấm = tích thêm cả phần này (giữ phần kia → bấm 2 tiêu đề là tích cả người chơi + clone) · đủ rồi → bỏ tích
        if (!ds.length) return;
        if (het) ds.forEach((t) => S.chon.delete(t)); else ds.forEach((t) => S.chon.add(t));
        to_tich(); await doi_chon(); ve_ba(); };
      than.append(tr);
    }
    for (let r = p.tu; r < p.den; r++) ve_dong(b.dong[r], r);
    if (p.them) {
      const day = day_phan(p.g, p.loai);
      const nut = el("button", { class: "them_dong", text: day || `＋ Thêm dòng ${p.loai === "tv" ? "người chơi" : "clone"}` });
      nut.disabled = !!day; nut.onclick = () => them_dong(p.g);
      than.append(el("tr", { class: "dong_them" }, el("td", { colspan: String(so_cot) }, nut)));
    }
  }
  if (!b.dong.length && !b.phan.some((p) => p.them)) than.append(el("tr", {}, el("td", { colspan: String(so_cot), class: "mo", text: "không có acc" })));
  tb.append(than);
  const vo = el("div", { class: "luoi_cuon", tabindex: "0" }, tb, el("div", { class: "fill_nut", title: "kéo xuống để điền" }));
  k.append(vo);
  k.append(el("div", { class: "ghi", text: "Bảng tài khoản · bấm / kéo chọn ô · gõ là sửa (F2 / Enter / bấm đúp giữ chữ cũ) · Enter ↓ · Tab → · Esc thôi · Delete xoá · Ctrl+A / C / X / V (dán từ Excel) · kéo ô vuông góc vùng để điền · bấm cột # = tích acc để chỉnh ở Hàng ngày / Sự kiện (Shift = tích liền dải). ＋ Thêm dòng ở cuối bảng → gõ / dán TK + MK + SV để thêm acc (1 nhóm người + clone tối đa 65). Mật khẩu không hiện lại, gõ mới là thay." }));
  gan_luoi(vo);
  if (S.toi.may) k.append(khung_log());                       // (11/12) khung log kiểu Bot Thẳng — chỉ cửa sổ máy farm
  b.khoa = khoa_ba(b.dong, b.cot);
  to_lai(); to_tich(); to_vung();
  if (cuon) { vo.scrollLeft = cuon[0]; vo.scrollTop = cuon[1]; }
  g_.scrollTop = cuon_g;
}
// điền chữ / màu từng ô (không vẽ lại khung) — gói trạng thái vài giây / lần chỉ gọi hàm này
function to_lai() {
  const b = S.ba;
  for (const tr of $("tab_ba").querySelectorAll("tbody tr[data-r]")) {
    const d = b.dong[+tr.dataset.r]; if (!d) continue;
    tr.classList.toggle("dong_loi", !!(d.a && d.a.loi));
    tr.classList.toggle("nhap", !d.a && !!(nhap_cua(d.g)[d.n] || {}).tk);
    for (const td of tr.querySelectorAll("td[data-c]")) {
      if (b.sua && b.sua.td === td) continue;
      const ma = b.cot[+td.dataset.c][0], v = o_chu(d, ma);
      if(ma==="ten_bang"&&d.a){if(td.textContent!==v)td.textContent=v;td.title=v+(d.a.id_bang?" · ID "+d.a.id_bang:"");continue} if (ma === "tt" && d.a) { td.className = "tt " + mau_tt(d.a); td.replaceChildren(el("span", { class: "cham " + mau_tt(d.a) }), v); td.title = v; }
      else if (ma === "sv" && d.a && !d.a.ghep && sua_duoc(d, ma)) {          // (11/12, như Bot Thẳng) ô SV có ▾ chọn máy chủ acc có nhân vật
        if (td.dataset.v !== v || !td.querySelector(".sv_mo")) { td.dataset.v = v; td.title = "bấm ▾ chọn máy chủ acc có nhân vật (gần nhất trước)";
          td.replaceChildren(el("span", { text: v }), el("button", { class: "sv_mo", text: "▾", title: "chọn máy chủ", onclick: (e) => { e.stopPropagation(); mo_sv(+td.dataset.r, td); } })); } }
      else if (td.textContent !== v) { td.textContent = v; td.title = v; }
    }
  }
}
function khoa_ba(dong, cot) { const b = S.ba; return dong.map((d) => d.a ? d.a.tk : d.g + ":" + d.n).join("\n") + "|" + cot.length + "|" + b.nhom + "|" + b.loai; }
function them_dong(g) {
  const day = day_phan(g, g_loai(g)); if (day) return bao(day);
  nhap_cua(g).push({}); ve_ba();
  const r = S.ba.dong.findIndex((d) => d.g === g && d.n === nhap_cua(g).length - 1);
  if (r >= 0) { chon_vung([r, 0], [r, 0]); cuon_toi(r, 0); $("tab_ba").querySelector(".luoi_cuon").focus({ preventScroll: true }); }
}
function cap_nhat_ba() {
  const b = S.ba; if (b.sua || b.keo) return to_lai();
  const dong = dung_dong(), cot = dung_cot();
  const khoa = khoa_ba(dong, cot);
  if (khoa !== b.khoa) return ve_ba();
  b.dong = dong; to_lai(); to_tich();
}
// ── (12/12, người dùng) BỘ ACC: tích sẵn 1 số acc trong nhóm → lưu thành bộ có tên, cần thì chọn bộ để tích lại đúng các acc đó ──
function bo_ds() { return ((S.toi?.bo_acc || {})[S.ba.nhom] || []).map(x=>({ten:x.ten??x.Ten,tks:x.tks??x.Tks??[]})); }
async function bo_ghi(ds, chu) {
  try { const r = await api("PUT", `/api/groups/${encodeURIComponent(S.ba.nhom)}/bo`, { ds });
    S.toi.bo_acc = S.toi.bo_acc || {}; S.toi.bo_acc[S.ba.nhom] = r.ds; if (chu) bao(chu); ve_ba(); return true;
  } catch (e) { bao("⚠ " + (e.message || e)); return false; }
}
function bo_tich_nhom() { return [...S.chon].filter((tk) => S.acc[tk] && S.acc[tk].nhom_id === S.ba.nhom).sort(); }
async function bo_luu() {
  const tks = bo_tich_nhom();
  if (!tks.length) return bao("Chưa tích acc nào trong nhóm để lưu bộ");
  const v = await hoi("💾 Lưu bộ acc", [{ ma: "ten", nhan: `Tên bộ (${tks.length} acc đang tích)`, kieu: "text", gt: "" }], "Lưu");
  const ten = v && String(v.ten || "").trim(); if (!ten) return;
  const ds = bo_ds().filter((b) => b.ten.toLowerCase() !== ten.toLowerCase());     // trùng tên = lưu đè bộ đó
  ds.push({ ten, tks }); await bo_ghi(ds, `Đã lưu bộ "${ten}" (${tks.length} acc)`); S.ba.bo = ten; ve_ba();
}
async function bo_chon(ten) {
  const b = bo_ds().find((x) => x.ten === ten); S.ba.bo = ten || ""; if (!b) return ve_ba();
  const co = b.tks.filter((tk) => S.acc[tk] && S.acc[tk].nhom_id === S.ba.nhom), mat = b.tks.length - co.length;
  if (S.loc !== "all" && new Set(co.map((tk) => S.acc[tk].loai)).size > 1) { const n = document.querySelector('.loc button[data-loc="all"]'); if (n) n.click(); }
  S.chon = new Set([...[...S.chon].filter((tk) => !(S.acc[tk] && S.acc[tk].nhom_id === S.ba.nhom)), ...co]);
  ve_ba(); await doi_chon(); luu_tich(true);
  const an = co.filter((tk) => !S.chon.has(tk)).length;       // bị ô lọc / ô tìm che → không tích được
  bao(`Đã chọn bộ "${b.ten}": ${co.length - an} acc` + (mat ? ` · ${mat} acc không còn trong nhóm` : "") + (an ? ` · ${an} acc đang bị ô lọc / ô tìm ẩn` : ""));
}
async function bo_doi_ten() {
  const ds = bo_ds(), b = ds.find((x) => x.ten === S.ba.bo); if (!b) return bao("Chọn 1 bộ trước");
  const v = await hoi("✏ Đổi tên bộ", [{ ma: "ten", nhan: "Tên mới", kieu: "text", gt: b.ten }], "Đổi");
  const ten = v && String(v.ten || "").trim(); if (!ten || ten === b.ten) return;
  if (ds.some((x) => x !== b && x.ten.toLowerCase() === ten.toLowerCase())) return bao("Đã có bộ tên này");
  b.ten = ten; if (await bo_ghi(ds, `Đã đổi tên bộ thành "${ten}"`)) { S.ba.bo = ten; ve_ba(); }
}
async function bo_luu_de() {
  const ds = bo_ds(), b = ds.find((x) => x.ten === S.ba.bo); if (!b) return bao("Chọn 1 bộ trước");
  const tks = bo_tich_nhom(); if (!tks.length) return bao("Chưa tích acc nào trong nhóm");
  b.tks = tks; await bo_ghi(ds, `Đã lưu đè bộ "${b.ten}" (${tks.length} acc)`);
}
async function bo_xoa() {
  const ds = bo_ds(), b = ds.find((x) => x.ten === S.ba.bo); if (!b) return bao("Chọn 1 bộ trước");
  if (await bo_ghi(ds.filter((x) => x !== b), `Đã xoá bộ "${b.ten}"`)) { S.ba.bo = ""; ve_ba(); }
}
function thanh_bo() {
  const ds = bo_ds(); if (S.ba.bo && !ds.some((x) => x.ten === S.ba.bo)) S.ba.bo = "";
  const chon = el("select", { class: "chon_bo", title: "chọn 1 bộ acc đã lưu → tích đúng các acc trong bộ", onchange: (e) => bo_chon(e.target.value) },
    el("option", { value: "", text: ds.length ? `📋 Bộ đã lưu (${ds.length})` : "📋 Chưa có bộ" }),
    ...ds.map((b) => el("option", { value: b.ten, text: `${b.ten} · ${b.tks.length} acc`, selected: b.ten === S.ba.bo })));
  return [el("span", { class: "vach" }),
    el("button", { text: "💾 Lưu bộ", title: "lưu các acc đang tích của nhóm thành 1 bộ có tên", onclick: bo_luu }), chon,
    S.ba.bo ? el("button", { text: "✏", title: "đổi tên bộ đang chọn", onclick: bo_doi_ten }) : "",
    S.ba.bo ? el("button", { text: "🔄", title: "lưu đè bộ đang chọn bằng các acc đang tích", onclick: bo_luu_de }) : "",
    S.ba.bo ? el("button", { class: "do", text: "🗑", title: "xoá bộ đang chọn", onclick: bo_xoa }) : ""];
}

function to_tich() {
  const b = S.ba; let n = 0, tong = 0;
  for (const td of $("tab_ba").querySelectorAll("tbody td.so")) {
    const d = b.dong[+td.dataset.r], r = +td.dataset.r;
    if (!d.a) { td.textContent = String(r + 1); td.classList.remove("tich"); continue; }
    tong++; const c = S.chon.has(d.a.tk); if (c) n++;
    td.textContent = (c ? "✓" : "") + (r + 1); td.classList.toggle("tich", c); td.parentNode.classList.toggle("da_chon", c);
  }
  const d65 = $("tab_ba").querySelector(".dem_65"), cap = cap_cua(b.nhom);
  if (d65) {
    if (!cap) d65.textContent = "";
    else {
      const tv = (S.thu_tu || []).filter((a) => a.nhom_id === b.nhom && a.loai === "tv").length;
      const cl = (S.thu_tu || []).filter((a) => a.nhom_id === b.nhom && a.loai === "clone").length;
      const gh = gh_the(), td = gh.tong;
      d65.textContent = `Tổng: ${tv + cl}/${td} (TV: ${tv}${gh.tv < td ? "/" + gh.tv : ""} · Clone: ${cl}${gh.clone < td ? "/" + gh.clone : ""})`;
      d65.classList.toggle("day", tv + cl >= td || tv >= gh.tv && cl >= gh.clone);
    }
  }
  const dem = $("tab_ba").querySelector(".dem_tich"); if (dem) dem.textContent = `${n}/${tong} acc đã tích · sang 📋 Hàng ngày / 🎉 Sự kiện để chỉnh các acc đã tích`;
}
async function tich_dong(e, r) {
  const b = S.ba, d = b.dong[r]; if (!d || !d.a) return;
  if (e.shiftKey && b.moc != null) {
    const [x, y] = [Math.min(b.moc, r), Math.max(b.moc, r)], bat = true;
    for (let j = x; j <= y; j++) if (b.dong[j].a) bat ? S.chon.add(b.dong[j].a.tk) : S.chon.delete(b.dong[j].a.tk);
  } else { S.chon.has(d.a.tk) ? S.chon.delete(d.a.tk) : S.chon.add(d.a.tk); b.moc = r; }
  to_tich(); await doi_chon();
}
// 👁 Hiện / Ẩn MK game — CHỈ cửa sổ máy farm (máy chủ chặn mọi phiên khác + mọi kết nối qua tunnel); giữ trong bộ nhớ, tự ẩn sau 2'
// (11/12, người dùng) mặc định ẩn; "👁 Hiện MK dòng đã tích" chỉ hiện các acc đang tích, "👁 Hiện tất cả MK" mới hiện cả bảng
function hien_mk(kieu) { const b = S.ba; b.mk_xem = b.mk_xem === kieu ? "" : kieu; if (!b.mk_xem) b.mk_ro = null; ve_ba(); }
function mat_gach() {                 // biểu tượng mắt gạch chéo (ẩn MK)
  const sp = el("span", { class: "mat_gach" });
  sp.innerHTML = '<svg viewBox="0 0 24 24" width="15" height="15" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" style="vertical-align:-2px">'
    + '<path d="M2 12s3.5-7 10-7 10 7 10 7-3.5 7-10 7S2 12 2 12z"/><circle cx="12" cy="12" r="3"/><line x1="3" y1="3" x2="21" y2="21"/></svg>';
  return sp;
}
function mk_ro_dong(tk) {             // → MK chữ rõ nếu dòng này đang được hiện, ngược lại null
  const b = S.ba; if (!b.mk_xem || !b.mk_ro || !(tk in b.mk_ro)) return null;
  if (b.mk_xem === "chon" && !S.chon.has(tk)) return null;
  return b.mk_ro[tk] || "";
}
// máy farm: tự lấy MK chữ rõ cho các acc đang hiện chưa có trong bộ nhớ trang (chỉ cửa sổ máy — máy chủ chặn mọi đường khác)
async function nap_mk() {
  const b = S.ba; if (!S.toi.may || !b.mk_xem || b.mk_dang) return;
  const tks = b.dong.filter((d) => d.a && (b.mk_xem === "het" || S.chon.has(d.a.tk)) && !(b.mk_ro && d.a.tk in b.mk_ro)).map((d) => d.a.tk); if (!tks.length) return;
  b.mk_dang = true;
  try { b.mk_ro = Object.assign(b.mk_ro || {}, (await api("POST", "/api/may/mk", { tks })).mk || {}); for (const t of tks) if (!(t in b.mk_ro)) b.mk_ro[t] = ""; }
  catch (x) { bao(x.message); b.mk_xem = ""; }
  b.mk_dang = false; if (!b.sua) ve_ba();
}
function loai_chon() { const l = new Set(chon_ds().map((tk) => S.acc[tk].loai)); return l.size === 1 ? [...l][0] : S.loai; }

// ── chọn vùng ──
function o_luoi(r, c) { return $("tab_ba").querySelector(`tbody td[data-r="${r}"][data-c="${c}"]`); }
function kep(r, c) { const b = S.ba; return [Math.max(0, Math.min(b.dong.length - 1, r)), Math.max(0, Math.min(b.cot.length - 1, c))]; }
function chon_vung(neo, cuoi, dang) {
  const b = S.ba; b.neo = neo; b.dang = dang || neo;
  b.vung = [Math.min(neo[0], cuoi[0]), Math.min(neo[1], cuoi[1]), Math.max(neo[0], cuoi[0]), Math.max(neo[1], cuoi[1])];
  to_vung();
}
function to_vung() {
  const b = S.ba, k = $("tab_ba");
  k.querySelectorAll("td.vung,td.dang").forEach((x) => x.classList.remove("vung", "dang", "v_t", "v_d", "v_tr", "v_ph"));
  const nut = k.querySelector(".fill_nut"); if (!b.vung) { if (nut) nut.style.display = "none"; return; }
  const [r0, c0, r1, c1] = b.vung;
  for (let r = r0; r <= r1; r++) for (let c = c0; c <= c1; c++) {
    const o = o_luoi(r, c); if (!o) continue; o.classList.add("vung");
    if (r === r0) o.classList.add("v_t"); if (r === r1) o.classList.add("v_d"); if (c === c0) o.classList.add("v_tr"); if (c === c1) o.classList.add("v_ph");
  }
  const d = o_luoi(...b.dang); if (d) d.classList.add("dang");
  const cuoi = o_luoi(r1, c1), vo = k.querySelector(".luoi_cuon");
  if (nut && cuoi && vo) {
    const a = cuoi.getBoundingClientRect(), v = vo.getBoundingClientRect();
    nut.style.display = "block"; nut.style.left = (a.right - v.left + vo.scrollLeft - 4) + "px"; nut.style.top = (a.bottom - v.top + vo.scrollTop - 4) + "px";
  }
}
function cuon_toi(r, c) {
  const o = o_luoi(r, c); if (o) o.scrollIntoView({ block: "nearest", inline: "nearest" });
}
function di(dr, dc, mo_rong) {
  const b = S.ba;
  if (mo_rong) { const cu = [b.vung ? (b.vung[0] === b.neo[0] ? b.vung[2] : b.vung[0]) : b.dang[0], b.vung ? (b.vung[1] === b.neo[1] ? b.vung[3] : b.vung[1]) : b.dang[1]];
    const moi = kep(cu[0] + dr, cu[1] + dc); chon_vung(b.neo, moi, b.dang); cuon_toi(...moi); return; }
  const moi = kep(b.dang[0] + dr, b.dang[1] + dc); chon_vung(moi, moi); cuon_toi(...moi);
}

// (11/12, người dùng — như Bot Thẳng menu_sv) ▾ ô SV: máy chủ acc có nhân vật, gần nhất trước; chọn là lưu. Chưa có danh sách → lấy luôn
//   (máy chạy bot đăng nhập bước 1 + hỏi danh sách máy chủ: không vào game, không đá acc đang chơi; MK không về trình duyệt).
async function mo_sv(r, td) { const row=S.ba.dong[r];if(!row?.a)return;const n=prompt("Server game (đăng xuất trước khi đổi)",row.a.sv);if(n&&n!==String(row.a.sv)){try{await api("PUT","/api/groups/local/accounts/"+encodeURIComponent(row.a.tk),{sv:n});bao("Đã đổi server")}catch(e){bao(e.message)}}return;
}
async function old_mo_sv(r,td){
  const d = S.ba.dong[r]; if (!d || !d.a) return; const a = d.a;
  document.querySelectorAll(".tha_sv").forEach((x) => x.remove());
  const hop = el("div", { class: "tha_sv" });
  const ngoai = (e) => { if (!hop.contains(e.target)) dong_(); };
  const dong_ = () => { hop.remove(); document.removeEventListener("pointerdown", ngoai, true); };
  const dat_cho = () => { const q = td.getBoundingClientRect(), h = hop.offsetHeight;
    hop.style.left = Math.max(8, Math.min(q.left, innerWidth - hop.offsetWidth - 8)) + "px";
    hop.style.top = (q.bottom + h + 8 > innerHeight ? Math.max(8, q.top - h - 2) : q.bottom + 2) + "px"; };
  const chon = async (sv) => {
    if (String(sv ?? "") === String(a.sv ?? "")) return;
    try { await api("PUT", `/api/groups/${encodeURIComponent(a.nhom_id)}/accounts/${encodeURIComponent(a.tk)}`, { sv }); a.sv = sv; to_lai();
      bao(sv ? `${a.tk} → s${sv}` : `${a.tk}: để trống — vào máy chủ gần nhất`); }
    catch (x) { alert(x.message); }
  };
  const ve = (ds, chu) => {
    const dang = String(a.sv ?? "");
    hop.replaceChildren(el("div", { class: "phu", text: `${a.tk} · máy chủ có nhân vật (gần nhất trước)` }));
    if (chu) hop.append(el("div", { class: "phu", text: chu }));
    for (const [sv, ten] of ds || []) hop.append(el("button", { class: String(sv) === dang ? "bat" : "", text: `${String(sv) === dang ? "✓ " : ""}s${sv}${ten ? " · " + ten : ""}`, onclick: () => { dong_(); chon(sv); } }));
    hop.append(el("button", { class: dang ? "" : "bat", text: `${dang ? "" : "✓ "}Để trống — vào máy chủ gần nhất`, onclick: () => { dong_(); chon(null); } }),
      el("button", { text: "↻ Lấy lại danh sách máy chủ của acc", onclick: () => lay() }));
    dat_cho();
  };
  const lay = async () => {
    ve(a.ds_sv, "… đang lấy danh sách (chỉ đăng nhập bước 1, không vào game, không đá acc)");
    try { const j = await api("POST", `/api/groups/${encodeURIComponent(a.nhom_id)}/accounts/${encodeURIComponent(a.tk)}/ds-sv`, {}); a.ds_sv = j.ds;
      if (hop.isConnected) ve(j.ds, j.ds.length ? "" : "acc chưa có nhân vật ở máy chủ nào"); }
    catch (x) { if (hop.isConnected) ve(a.ds_sv, "⚠ " + x.message); }
  };
  document.body.append(hop);
  setTimeout(() => document.addEventListener("pointerdown", ngoai, true), 0);
  if (a.ds_sv && a.ds_sv.length) ve(a.ds_sv); else lay();
}

// ── sửa ô ──
function bat_dau_sua(r, c, ky_tu) {
  const b = S.ba, d = b.dong[r], ma = b.cot[c][0];
  if (!d || !sua_duoc(d, ma)) return bao(ma === "ten_moi" ? "Tên mới chỉ có ở acc Clone" : "cột này bot tự điền");
  const td = o_luoi(r, c); if (!td) return;
  const cu = ma === "mk" ? "" : (d.a ? String(ma === "sv" ? (d.a.sv ?? "") : (d.a[ma] ?? "")) : String((nhap_cua(d.g)[d.n] || {})[ma] ?? ""));
  const vao = el("input", { class: "o_sua", type: ma === "mk" ? "password" : "text", autocomplete: "new-password", spellcheck: "false" });
  vao.value = ky_tu != null ? ky_tu : cu; b.sua = { td, r, c, cu };
  td.replaceChildren(vao); vao.focus(); if (ky_tu == null) vao.select(); else vao.setSelectionRange(vao.value.length, vao.value.length);
  vao.onkeydown = (e) => {
    const di_ = { Enter: [e.shiftKey ? -1 : 1, 0], Tab: [0, e.shiftKey ? -1 : 1], ArrowUp: [-1, 0], ArrowDown: [1, 0] }[e.key];
    if (e.key === "Escape") { e.preventDefault(); ket_thuc_sua(false); $("tab_ba").querySelector(".luoi_cuon").focus({ preventScroll: true }); return; }
    if (di_) { e.preventDefault(); ket_thuc_sua(true); di(di_[0], di_[1], false); $("tab_ba").querySelector(".luoi_cuon").focus({ preventScroll: true }); }
  };
  vao.onpaste = (e) => {                                   // dán nhiều ô khi đang sửa → dán vào lưới như bot
    const t = e.clipboardData.getData("text"); if (!/[\t\n]/.test(t.replace(/\r?\n$/, ""))) return;
    e.preventDefault(); ket_thuc_sua(false); dan_luoi(t);
  };
  vao.onblur = () => setTimeout(() => { if (S.ba.sua && S.ba.sua.td === td) ket_thuc_sua(true); }, 0);
}
function ket_thuc_sua(luu) {
  const b = S.ba, s = b.sua; if (!s) return;
  const v = s.td.querySelector("input") ? s.td.querySelector("input").value : s.cu;
  b.sua = null; s.td.replaceChildren(); to_lai(); to_vung();
  if (luu && (v !== s.cu || b.cot[s.c][0] === "mk" && v)) ghi_o([{ r: s.r, c: s.c, v }]);
}

// ── ghi thay đổi ô lên máy chủ ──
// acc có thật: gộp theo dòng → 1 PUT / dòng · dòng nháp: giữ ở máy, đủ TK + MK thì thêm (1 lệnh dán cho mọi dòng)
// (12/12, như Bot Thẳng hoan_tac / lam_lai) Ctrl+Z / Ctrl+Y: mỗi lần ghi = 1 bước {o: ô [khoá dòng trước/sau, cột, cũ, mới], mk: [acc đổi MK],
//   them: [acc vừa thêm], xoa: [acc vừa xoá]}. MK cũ / acc đã xoá do máy farm giữ (không về trình duyệt) → hoàn tác gọi máy farm.
function khoa_dong(d) { return d.a ? "a:" + d.a.tk.toLowerCase() : "n:" + d.g + ":" + d.n; }
function tim_dong(k) { return S.ba.dong.findIndex((d) => d && (d.a || d.g != null) && khoa_dong(d) === k); }
function gia_tri_o(d, ma) { return d.a ? String(ma === "sv" ? (d.a.sv ?? "") : (d.a[ma] ?? "")) : String((nhap_cua(d.g)[d.n] || {})[ma] ?? ""); }
function ghi_buoc(bc) { const b = S.ba; if (!bc.o.length && !bc.mk.length && !bc.them.length && !bc.xoa.length) return; b.hoan.push(bc); if (b.hoan.length > 50) b.hoan.shift(); b.lai = []; }
async function hoan_lai(lui) {
  const b = S.ba, bc = (lui ? b.hoan : b.lai).pop(); if (!bc) return bao(lui ? "không còn gì để hoàn tác" : "không còn gì để làm lại");
  ket_thuc_sua(false); const loi_ = [];
  const nhom_tk = (x) => `/api/groups/${encodeURIComponent(x.nhom)}/accounts/${encodeURIComponent(x.tk)}`;
  // acc thêm / xoá: hoàn tác thêm = xoá (không hỏi lại) · hoàn tác xoá = lấy lại bản cũ ở máy farm
  for (const x of bc.them) try { await api(lui ? "DELETE" : "POST", lui ? nhom_tk(x) : nhom_tk(x) + "/khoi-phuc", lui ? undefined : {}); } catch (e) { loi_.push(`${x.tk}: ${e.message}`); }
  for (const x of bc.xoa) try { await api(lui ? "POST" : "DELETE", lui ? nhom_tk(x) + "/khoi-phuc" : nhom_tk(x), lui ? {} : undefined); } catch (e) { loi_.push(`${x.tk}: ${e.message}`); }
  if (bc.them.length || bc.xoa.length) {                    // chờ trạng thái đẩy về (WebSocket) có / mất đúng các acc vừa thêm / xoá lại, tối đa 6 s
    const co = new Set((lui ? bc.xoa : bc.them).map((x) => x.tk.toLowerCase())), mat = new Set((lui ? bc.them : bc.xoa).map((x) => x.tk.toLowerCase()));
    const du = () => { const ds = new Set(Object.keys(S.acc).map((t) => t.toLowerCase())); return [...co].every((t) => ds.has(t)) && [...mat].every((t) => !ds.has(t)); };
    for (let i = 0; i < 30 && !du(); i++) await new Promise((r) => setTimeout(r, 200));
    ve_ba();
  }
  const ds = [];
  for (const o of bc.o) {
    const r = tim_dong(lui ? o.k_sau : o.k_truoc), c = b.cot.findIndex((x) => x[0] === o.ma);
    if (r < 0 || c < 0) { loi_.push(`không còn ô ${o.ma} của ${o.ten}`); continue; }
    ds.push({ r, c, v: lui ? o.cu : o.moi });
  }
  const doi_mk = async () => { for (const x of bc.mk) try { await api("POST", nhom_tk(x) + "/mk-truoc", {}); } catch (e) { loi_.push(`${x.tk}: ${e.message}`); } };
  if (lui) await doi_mk();                                  // MK ghi theo TK SAU khi sửa: hoàn tác đổi MK trước rồi mới trả TK cũ; làm lại thì ngược lại
  if (ds.length) await ghi_o(ds, true);
  if (!lui) await doi_mk();
  (lui ? b.lai : b.hoan).push(bc);
  if (loi_.length) alert((lui ? "Hoàn tác" : "Làm lại") + " không đủ:\n" + loi_.slice(0, 10).join("\n"));
  else bao(lui ? "↶ đã hoàn tác" : "↷ đã làm lại");
}
async function ghi_o(ds, hoan = false) {
  const b = S.ba, theo_dong = new Map(), them = [], bc = { o: [], mk: [], them: [], xoa: [] };
  for (const { r, c, v } of ds) {
    const d = b.dong[r], ma = b.cot[c] && b.cot[c][0]; if (!d || !sua_duoc(d, ma)) continue;
    if (!theo_dong.has(r)) theo_dong.set(r, {}); theo_dong.get(r)[ma] = String(v ?? "").trim();
  }
  const cu_dong = new Map([...theo_dong].map(([r, x]) => { const d = b.dong[r]; return [r, { k: khoa_dong(d), ten: d.a ? d.a.tk : "dòng mới",
    o: Object.fromEntries(Object.keys(x).filter((m) => m !== "mk").map((m) => [m, gia_tri_o(d, m)])) }]; }));
  const doi_tk = [...theo_dong].filter(([r, x]) => b.dong[r].a && "tk" in x && x.tk && x.tk !== b.dong[r].a.tk);
  if (doi_tk.length && !hoan && !confirm(`Đổi TK game ${doi_tk.length} acc?\n${doi_tk.slice(0, 5).map(([r, x]) => b.dong[r].a.tk + " → " + x.tk).join("\n")}\nAcc đổi chủ: chủ cũ mất quyền web ngay.`))
    for (const [, x] of doi_tk) delete x.tk;
  let loi_ = [], n = 0, kp = 0;
  for (const [r, x] of theo_dong) {
    const d = b.dong[r];
    if (d.a) {
      const than = {};
      if ("tk" in x) { if (!x.tk) loi_.push(`${d.a.tk}: muốn bỏ acc thì tích rồi bấm 🗑 Xoá`); else if (x.tk !== d.a.tk) than.tk_moi = x.tk; }
      if (x.mk) { than.mk = x.mk; if (b.mk_ro) delete b.mk_ro[d.a.tk]; }
      if ("sv" in x && String(x.sv) !== String(d.a.sv ?? "")) than.sv = x.sv === "" ? null : x.sv;
      if ("ten_moi" in x && x.ten_moi !== (d.a.ten_moi || "")) than.ten_moi = x.ten_moi;
      if (!Object.keys(than).length) continue;
      try { await api("PUT", `/api/groups/${encodeURIComponent(d.a.nhom_id)}/accounts/${encodeURIComponent(d.a.tk)}`, than); n++;
        const cd = cu_dong.get(r), k_sau = "tk_moi" in than ? "a:" + than.tk_moi.toLowerCase() : cd.k;
        if ("tk_moi" in than) bc.o.push({ k_truoc: cd.k, k_sau, ten: d.a.tk, ma: "tk", cu: d.a.tk, moi: than.tk_moi });
        for (const m of ["sv", "ten_moi"]) if (m in than) bc.o.push({ k_truoc: cd.k, k_sau, ten: d.a.tk, ma: m, cu: cd.o[m] ?? "", moi: than[m] == null ? "" : String(than[m]) });
        if (than.mk) bc.mk.push({ nhom: d.a.nhom_id, tk: "tk_moi" in than ? than.tk_moi : d.a.tk });
        if ("sv" in than) d.a.sv = than.sv; if ("ten_moi" in than) d.a.ten_moi = than.ten_moi; }
      catch (e) { loi_.push(`${d.a.tk}: ${e.message}`); }
    } else {
      const cd = cu_dong.get(r);
      for (const m of Object.keys(x)) if (m !== "mk" && (cd.o[m] ?? "") !== x[m]) bc.o.push({ k_truoc: cd.k, k_sau: cd.k, ten: "dòng mới", ma: m, cu: cd.o[m] ?? "", moi: x[m] });
      Object.assign(nhap_cua(d.g)[d.n], x);
    }
  }
  // dòng nháp đủ TK + MK → thêm acc (mỗi nhóm 1 lệnh dán)
  for (const g of Object.keys(b.nhap)) {
    const nh = nhap_cua(g), them = []; nh.forEach((x, i) => { if (x.tk && (x.mk || (g_loai(g) === "tv" && la_ghep(x.tk)))) them.push(i); });
    if (!them.length) continue;
    try {
      const j = await api("POST", `/api/groups/${encodeURIComponent(g_nhom(g))}/accounts-dan`, { loai: g_loai(g), dong: them.map((i) => ({ tk: nh[i].tk, mk: nh[i].mk, sv: nh[i].sv || "" })) });
      const hong = new Set(j.loi.map((s) => +(/^dòng (\d+)/.exec(s) || [])[1] - 1));
      them.forEach((i, vt) => { if (!hong.has(vt)) bc.them.push({ nhom: g_nhom(g), tk: nh[i].tk }); });
      b.nhap[g] = nh.filter((x, i) => !them.includes(i) || hong.has(them.indexOf(i)));
      n += j.them + j.sua; kp += j.khoi_phuc || 0; loi_ = loi_.concat(j.loi);
    } catch (e) { loi_.push(e.message); }
  }
  if (loi_.length) { bao(`lỗi ${loi_.length} ô`); alert("Không lưu được:\n" + loi_.slice(0, 15).join("\n")); }
  else if (n) bao(`đã lưu ${n} acc` + (kp ? ` · lấy lại cài đặt cũ ${kp} acc` : ""));
  if (!hoan) ghi_buoc(bc);
  to_lai();
}
async function xoa_vung(hoi_lai = true) {
  const b = S.ba; if (!b.vung) return;
  const [r0, c0, r1, c1] = b.vung, ds = [], bo = new Set();
  for (let r = r0; r <= r1; r++) for (let c = c0; c <= c1; c++) {
    const d = b.dong[r], ma = b.cot[c][0];
    if (d.a && (ma === "tk" || ma === "mk")) { bo.add(d.a.tk); continue; }   // xoá TK / MK acc có thật = bỏ acc khỏi nhóm
    if (!sua_duoc(d, ma)) continue;
    ds.push({ r, c, v: "" });
  }
  if (ds.length) ghi_o(ds);
  if (!bo.size) return;
  if (hoi_lai && !confirm(`Xoá ${bo.size} acc khỏi nhóm? Acc đang chạy sẽ bị đăng xuất.`)) return;
  let n = 0; const bc = { o: [], mk: [], them: [], xoa: [] };
  for (const tk of bo) { const a = S.acc[tk]; if (!a) continue;
    try { await api("DELETE", `/api/groups/${encodeURIComponent(a.nhom_id)}/accounts/${encodeURIComponent(tk)}`); n++; S.chon.delete(tk); bc.xoa.push({ nhom: a.nhom_id, tk }); } catch (x) { bao(x.message); } }
  ghi_buoc(bc);
  bao(`đã xoá ${n} acc` + (n ? " · Ctrl+Z để lấy lại" : ""));
}
function chep(cat) {
  const b = S.ba; if (!b.vung) return "";
  const [r0, c0, r1, c1] = b.vung, dong = [];
  for (let r = r0; r <= r1; r++) { const h = []; for (let c = c0; c <= c1; c++) { const ma = b.cot[c][0], d = b.dong[r]; h.push(ma === "mk" ? (d.a && mk_ro_dong(d.a.tk)) || "" : o_chu(d, ma)); } dong.push(h.join("\t")); }
  if (cat) xoa_vung();
  return dong.join("\n");
}
function dan_luoi(txt) {
  const b = S.ba; if (!b.vung || !txt) return;
  const luoi = txt.replace(/\r\n?/g, "\n").replace(/\n$/, "").split("\n").map((l) => l.split("\t"));
  // dán quá cuối phần (người chơi / clone) → tự thêm dòng nháp như bot nới bảng (không quá 65 acc / nhóm)
  const p = b.phan.find((x) => b.vung[0] >= x.tu && b.vung[0] < x.den);
  if (p && p.them && luoi.length > 1) {
    const thieu = b.vung[0] + luoi.length - p.den, con = (S.toi.toi_da || 65) - dem_the();
    if (thieu > 0) {
      for (let i = 0; i < Math.min(thieu, con); i++) nhap_cua(p.g).push({});
      if (thieu > con) bao(`chỉ thêm được ${Math.max(0, con)} dòng — nhóm tối đa ${S.toi.toi_da || 65} acc (người + clone)`);
      const giu = b.vung; ve_ba(); b.vung = giu;
    }
  }
  const [r0, c0, r1, c1] = b.vung, ds = [];
  const het_phan = p ? b.phan.find((x) => x.g === p.g).den : b.dong.length;
  if (luoi.length === 1 && luoi[0].length === 1) {                  // 1 ô → điền cả vùng đang chọn
    for (let r = r0; r <= r1; r++) for (let c = c0; c <= c1; c++) ds.push({ r, c, v: luoi[0][0] });
  } else {
    luoi.forEach((h, dr) => h.forEach((v, dc) => { if (r0 + dr < het_phan && c0 + dc < b.cot.length) ds.push({ r: r0 + dr, c: c0 + dc, v }); }));
    chon_vung([r0, c0], kep(r0 + luoi.length - 1, c0 + Math.max(...luoi.map((h) => h.length)) - 1));
  }
  ghi_o(ds);
}
function dien(fa, fb) {                                             // kéo ô vuông góc: điền xuống (1 ô có số cuối → tự tăng như bot)
  const b = S.ba, [r0, c0, r1, c1] = b.vung, ds = [];
  for (let c = c0; c <= c1; c++) {
    const ma = b.cot[c][0]; if (ma === "mk") continue;
    const nguon = []; for (let r = r0; r <= r1; r++) nguon.push(o_chu(b.dong[r], ma));
    const m = nguon.length === 1 ? /^(\D*?)(\d+)(\D*)$/.exec(nguon[0]) : null;
    for (let r = fa, i = 0; r <= fb; r++, i++) {
      if (ma === "tk" && b.dong[r].a) continue;
      ds.push({ r, c, v: m ? m[1] + String(+m[2] + i + 1).padStart(m[2].length, "0") + m[3] : nguon[i % nguon.length] });
    }
  }
  chon_vung([r0, c0], [fb, c1]); ghi_o(ds);
}

// ── chuột + phím ──
function gan_luoi(vo) {
  const b = S.ba;
  const o_tai = (e) => { const td = e.target.closest("td[data-c]"); return td ? [+td.dataset.r, +td.dataset.c] : null; };
  vo.onmousedown = (e) => {
    if (e.target.closest(".fill_nut")) { e.preventDefault(); b.fill = b.vung ? b.vung[2] : null; return; }
    if (e.target.closest("input,button") || e.button !== 0) return;
    const o = o_tai(e); if (!o) return;
    e.preventDefault(); vo.focus({ preventScroll: true });
    if (b.sua) ket_thuc_sua(true);
    if (e.shiftKey && b.vung) chon_vung(b.neo, o, b.dang); else chon_vung(o, o);
    b.keo = true;
  };
  vo.onmousemove = (e) => {
    if (!(b.keo || b.fill != null)) return;
    const o = o_tai(e); if (!o) return;
    if (b.fill != null) {                                           // xem trước vùng điền
      const [r0, c0, r1, c1] = b.vung; vo.querySelectorAll("td.dien").forEach((x) => x.classList.remove("dien"));
      b.fill_toi = Math.max(r1, o[0]); for (let r = r1 + 1; r <= b.fill_toi; r++) for (let c = c0; c <= c1; c++) { const t = o_luoi(r, c); if (t) t.classList.add("dien"); }
      return;
    }
    chon_vung(b.neo, o, b.dang);
  };
  const tha = () => {
    if (b.fill != null) { vo.querySelectorAll("td.dien").forEach((x) => x.classList.remove("dien")); if (b.fill_toi > b.vung[2]) dien(b.vung[2] + 1, b.fill_toi); b.fill = null; b.fill_toi = 0; }
    b.keo = false;
  };
  vo.onmouseup = tha; vo.onmouseleave = () => { if (b.keo) b.keo = false; };
  vo.ondblclick = (e) => { const o = o_tai(e); if (o && !e.target.closest("button")) bat_dau_sua(o[0], o[1]); };
  vo.onscroll = () => to_vung();
  vo.onkeydown = (e) => {
    if (b.sua || e.target !== vo) return;
    const ctrl = e.ctrlKey || e.metaKey, k = e.key;
    if (ctrl && k.toLowerCase() === "a") { e.preventDefault(); chon_vung([0, 0], [b.dong.length - 1, b.cot.length - 1]); return; }
    if (ctrl && k.toLowerCase() === "z" && !e.shiftKey) { e.preventDefault(); hoan_lai(true); return; }            // (12/12) như Bot Thẳng
    if (ctrl && (k.toLowerCase() === "y" || (k.toLowerCase() === "z" && e.shiftKey))) { e.preventDefault(); hoan_lai(false); return; }
    if (ctrl) return;                                               // Ctrl+C / X / V → sự kiện copy / cut / paste bên dưới
    const mui = { ArrowUp: [-1, 0], ArrowDown: [1, 0], ArrowLeft: [0, -1], ArrowRight: [0, 1] }[k];
    if (mui) { e.preventDefault(); di(mui[0], mui[1], e.shiftKey); return; }
    if (k === "Tab") { e.preventDefault(); di(0, e.shiftKey ? -1 : 1, false); return; }
    if (k === "Enter" || k === "F2") { e.preventDefault(); bat_dau_sua(...b.dang); return; }
    if (k === "Delete" || k === "Backspace") { e.preventDefault(); xoa_vung(); return; }
    if (k === "Escape") { chon_vung(b.dang, b.dang); return; }
    if (k.length === 1 && !e.altKey) { e.preventDefault(); bat_dau_sua(b.dang[0], b.dang[1], k); }
  };
  vo.oncopy = (e) => { if (b.sua) return; e.preventDefault(); e.clipboardData.setData("text/plain", chep(false)); };
  vo.oncut = (e) => { if (b.sua) return; e.preventDefault(); e.clipboardData.setData("text/plain", chep(true)); };
  vo.onpaste = (e) => { if (b.sua) return; e.preventDefault(); dan_luoi(e.clipboardData.getData("text")); };
  // điện thoại: chạm = chọn ô, chạm 2 lần nhanh = sửa
  let cham = [0, null];
  vo.ontouchend = (e) => {
    const o = o_tai(e); if (!o || e.target.closest("input,button")) return;
    const bay = Date.now(); if (cham[1] && cham[1][0] === o[0] && cham[1][1] === o[1] && bay - cham[0] < 400) { e.preventDefault(); bat_dau_sua(o[0], o[1]); }
    cham = [bay, o];
  };
}
document.addEventListener("mouseup", () => { if (S.ba.keo) S.ba.keo = false; });

// ── dải trạng thái máy farm ──
$("may_bot").onclick = () => $("may_tt").click();
$("may_tt").onclick = () => { chon_tab("qt"); setTimeout(() => { const k = $("khung_ngoai"); if (k) k.scrollIntoView({ block: "start" }); }, 700); };
let _may_t = 0;
async function nap_may() {
  clearTimeout(_may_t);
  try {
    const j = await api("GET", "/api/may");
    $("may_tt").textContent = `🖥 ${j.song}/${j.nhom} nhóm chạy · web ${j.ram_mb} MB · CPU web ${j.cpu}%` +
      (j.may_ram ? ` · máy RAM ${j.may_ram} CPU ${j.may_cpu}` : "") + ` · 🌐 ${j.ngoai}`;
    const db = $("may_bot"); db.textContent = j.bot ? j.bot.chu : "🤖 chưa nối bot Telegram";
    db.className = "may_bot " + (j.bot ? j.bot.muc : "tat");
    $("may_tt").title = "bấm để mở 🛠 Quản trị → 🌐 Kết nối Web & Telegram (Copy link, tạo lại tunnel)";
  } catch (_) {}
  _may_t = setTimeout(nap_may, 5000);
}

// ── khởi động ──
(async () => {
  try { await mo_app(); return; } catch (error) { document.body.replaceChildren(el("p",{text:"Không mở được bảng: "+error.message}),localLinks());return; }
  // trong Telegram: thử vào thẳng bằng initData đúng 1 lần / tab (chống vòng lặp / → đăng nhập)
  if (TG && !sessionStorage.getItem("tg_da_thu")) {
    sessionStorage.setItem("tg_da_thu", "1");
    try { await api("POST", "/api/auth/tg", { init_data: TG.initData }); await mo_app(); return; } catch (_) {}
  }
  ve_vao();
})();

// ── (11/12) khung log kiểu Bot Thẳng dưới Bảng acc — CHỈ cửa sổ máy farm của Chủ quản (đối chiếu lỗi) ──
//    thẻ cố định [Tất cả · nhóm][👁 Giám sát] + dãy thẻ acc của nhóm; log nằm ở máy, chỉ tải thẻ đang mở: 80 dòng cuối → dòng mới → cuộn lên tải cũ
const KL = { el: null, the: "chung", nhom: null, dau: 0, cuoi: null, dong: [], dang: false, t: 0, dong_mo: true };
function kl_url(extra) {
  const n = encodeURIComponent(KL.nhom);
  return KL.the === "chung" || KL.the === "gs" ? `/api/may/log?nhom=${n}&the=${KL.the}&n=80${extra}`
    : `/api/acc/${encodeURIComponent(KL.the)}/logs?limit=80${extra}`;
}
function kl_ve(day) {
  const p = KL.el && KL.el.querySelector(".kl_noi"); if (!p) return;
  const xuong = day || p.scrollHeight - p.scrollTop - p.clientHeight < 30;
  p.textContent = KL.dong.length ? KL.dong.map((x) => x.replace(/\t/g, "  ")).join("\n") : "(chưa có log hôm nay)";
  if (xuong) p.scrollTop = p.scrollHeight;
}
async function kl_nap() {
  clearTimeout(KL.t);
  const thay = KL.el && KL.el.isConnected && KL.el.open && !$("tab_ba").classList.contains("an") && !document.hidden && KL.nhom;
  if (thay) {
    try {
      if (KL.cuoi == null) { const j = await api("GET", kl_url("")); Object.assign(KL, { dau: j.dau || 0, cuoi: j.cuoi ?? null, dong: j.log || [] }); kl_ve(true); }
      else {
        const j = await api("GET", kl_url(`&sau=${KL.cuoi}`));
        if (j.moi) { KL.dong = []; KL.dau = 0; }
        if ((j.log || []).length) { KL.dong.push(...j.log); if (KL.dong.length > 3000) { KL.dong.splice(0, KL.dong.length - 3000); KL.dau = 1; } kl_ve(false); }
        KL.cuoi = j.cuoi ?? KL.cuoi;
      }
    } catch (x) { const p = KL.el.querySelector(".kl_noi"); if (p) p.textContent = x.message; }
  }
  KL.t = setTimeout(kl_nap, 3000);
}
function kl_chon(the) { KL.the = the; KL.cuoi = null; KL.dong = []; kl_the(); kl_ve(true); kl_nap(); }
function kl_the() {
  if (!KL.el) return;
  const tk = KL.el.querySelector(".kl_co"), cuon = KL.el.querySelector(".kl_cuon"); tk.textContent = ""; cuon.textContent = "";
  const nut = (ma, chu, cha) => cha.append(el("button", { class: "kl_t" + (KL.the === ma ? " bat" : ""), text: chu, title: ma, onclick: () => kl_chon(ma) }));
  nut("chung", "Tất cả", tk); nut("gs", "👁 Giám sát", tk);
  for (const d of (S.ba.dong || [])) if (d.a) nut(d.a.tk, d.a.ten_nv || d.a.tk, cuon);
}
function khung_log() {
  const nhom = S.ba.nhom && S.ba.nhom !== "*" ? S.ba.nhom : null;
  if (!KL.el) {
    KL.el = el("details", { class: "khung_log", open: true },
      el("summary", { text: "📜 Log (chỉ hiện trên máy farm)" }),
      el("div", { class: "kl_thanh" }, el("div", { class: "kl_co" }), el("div", { class: "kl_cuon" })),
      el("pre", { class: "kl_noi" }));
    KL.el.addEventListener("toggle", () => { KL.cuoi = null; kl_nap(); });
    KL.el.querySelector(".kl_noi").onscroll = async (e) => {
      const p = e.target;
      if (p.scrollTop > 20 || KL.dang || KL.cuoi == null || KL.dau <= 0) return;
      KL.dang = true;
      try { const j = await api("GET", kl_url(`&truoc=${KL.dau}`)); const cao = p.scrollHeight; KL.dong.unshift(...(j.log || [])); KL.dau = j.dau || 0; kl_ve(false); p.scrollTop = p.scrollHeight - cao; }
      catch (_) {} finally { KL.dang = false; }
    };
    document.addEventListener("visibilitychange", () => { if (!document.hidden) kl_nap(); });
  }
  if (nhom !== KL.nhom) { KL.nhom = nhom; KL.the = "chung"; KL.cuoi = null; KL.dong = []; }
  else if (!["chung", "gs"].includes(KL.the) && !(S.ba.dong || []).some((d) => d.a && d.a.tk === KL.the)) { KL.the = "chung"; KL.cuoi = null; KL.dong = []; }
  KL.el.querySelector("summary").textContent = nhom ? `📜 Log · nhóm ${ten_nhom(nhom)}` : "📜 Log — chọn 1 nhóm ở dãy thẻ trên để xem";
  kl_the(); kl_ve(false);
  if (!KL.t) kl_nap();
  return KL.el;
}

// (12/12, người dùng) ô chọn nhiều nhóm: danh sách nổi đè lên trên ngay dưới ô (gần đáy màn thì mở lên trên); bấm ra ngoài / cuộn là đóng
document.addEventListener("toggle", (e) => {
  const d = e.target; if (!d.classList || !d.classList.contains("dd_tick") || !d.open) return;
  document.querySelectorAll("details.dd_tick[open]").forEach((x) => { if (x !== d) x.open = false; });
  const ds = d.querySelector(".dd_ds"); if (!ds) return;
  const r = d.getBoundingClientRect(), rong = Math.max(r.width, 180), cao = Math.min(260, ds.scrollHeight + 2);
  const duoi = window.innerHeight - r.bottom - 8, len = duoi < cao && r.top > duoi;
  ds.style.minWidth = rong + "px";
  ds.style.left = Math.max(4, Math.min(r.left, window.innerWidth - rong - 4)) + "px";
  ds.style.top = len ? "" : (r.bottom + 2) + "px"; ds.style.bottom = len ? (window.innerHeight - r.top + 2) + "px" : "";
}, true);
document.addEventListener("click", (e) => document.querySelectorAll("details.dd_tick[open]").forEach((d) => { if (!d.contains(e.target)) d.open = false; }));
document.addEventListener("scroll", (e) => document.querySelectorAll("details.dd_tick[open]").forEach((d) => { if (!d.contains(e.target)) d.open = false; }), true);
function localLinks(){
 const box=el("div",{class:"cum pdmap"},el("b",{text:"Điều quân · đội hình riêng"}));
 for(const [name,path] of [["Thiên Ma Cổ Vực","thienma"],["Đỉnh Bắc Minh","bacminh"],["Cửu U","cuuu"],["Côn Lôn","kunlun"],["Tất cả sự kiện","ev"],["Đội hình","events"]]){
 box.append(el("a",{class:"pdlink",text:name,href:"/"+path}))
 }
 return box
}
function localSchema(schema){
 $("q_reset").hidden=true;
 const label=chu=>({t:"nhan",chu}), toggle=ma=>({t:"ct",ma}), row=(chu,ma)=>({t:"khoi",con:[label(chu),toggle(ma)]});
 const events=[["bc","Luân Hồi Bí Cảnh","bc"],["ct","Công Thành Chiến Bang","ct"],["nktp","Ngự Khôi Tranh Phong","nk"],["tcvu","Tiên Cảnh Vị Ương","vu"],["tkcd","Thần Khư Cấm Địa","pd_tyloo"],["ttbv","Tứ Thánh Bảo Vực","pd_monopoly"],["tdtv","Thương Đồ Tiên Vực","pd_trade"],["war","Thượng Cổ / U Minh","pd_war"],["sea","Thương Minh Yêu Vực","pd_sea"],["tmcv","Thiên Ma Cổ Vực",""],["dbm","Đỉnh Bắc Minh",""],["vmtp","Vạn Minh Tranh Phong",""],["heaven","Đại Náo Thiên Cung","pd_heaven"]];
 const num=ma=>schema.tv.hang_ngay[0].con.find(x=>x.ma===ma);
 const daily=[row("Tự đăng nhập theo bang","pd_login"),row("🐭 Chạy chuột","pd_mouse"),row("Thu Đào Tiên","dao_bat"),row("Thu Tịnh Bình Thủy","binh_bat"),row("Thu Lưu Ly","pd_crystal"),{t:"khoi",con:[label("Đào"),num("dao"),label("Bình"),num("binh")]},{t:"khoi",con:schema.tv.hang_ngay[12].con.slice(0,5)},row("Chặt thêm cho nhiệm vụ bang (vẫn tính vào mốc)","pd_task"),{t:"khoi",con:[label("Thay đồ"),{t:"chon",ma:"cc_thay",ds:[["yl","Tăng Yêu Lực"],["khong","Không thay"]],cot:0}]},row("Cho phép phân giải đồ khi chặt","pd_resolve"),row("🏯 Trấn Yêu Tháp","ty"),{t:"resources"},{t:"nhan",phu:true,chu:"Tiên Cung · Du Ngoạn · Đạo Đồ · Yêu Vương · Dị Thú · Trấn Yêu · Pháp Tắc"},row("Tụ Linh","tn"),row("Độ Kiếp khi chặt cây","autoDoKiep"),row("Nhận quà cây","autoNhanQuaCay"),row("Giảm giờ cây","autoGiamCay"),row("Cửu U theo lịch","autoCuuuSchedule"),row("Nhiệm vụ bang","autoUnionTask"),row("Treo thưởng bang","autoUnionBounty"),row("Phúc lợi bang","autoUnionDaily"),row("Kho báu bang","autoUnionTreasure"),row("Vòng quay miễn phí","autoFreeSpin"),row("Tưới linh dược","autoElixirWater"),row("Sân vườn","autoYard"),row("Huấn luyện đệ tử","autoPupilTrain"),row("Pháp Tắc Thái Sơ","autoPhapTacThaiSo"),row("Đan Giới","danGioiAutoLoop"),row("🍑 Cửa Hàng Bang (chỉ mua Đào Tiên)","autoUnionShopPeach"),row("🐉 Dị Thú Xâm Lược (5 lượt)","autoInvade5"),row("📬 Thư — Nhận nhanh tất cả","autoMailClaimAll"),row("👹 Yêu Vương (Free + Ngọc lấy Đào)","autoWildBossPeach"),row("📜 Làm nhiệm vụ chính tuyến","autoMainTask")];
 const extra={"bc": [["Chăm cây", "rbt_tree"], ["Quét cửa hàng", "rbt_shop"], ["Nhận mốc", "rbt_reward"], ["Quà xếp hạng", "rbt_rank"]], "tcvu": [["Tưới cây", "wy_tree"], ["Quét cửa hàng", "wy_shop"], ["Quà bang", "wy_gift"], ["Nhận mốc", "wy_reward"], ["Hỗ trợ đồng đội", "wy_help"]], "sea": [["Nhận Linh Lộ", "tm_ll"], ["Quét cửa hàng", "sw_shop"], ["Phát toàn bộ Linh Lộ cho bang", "pd_donate"]], "tkcd": [["Nhận phúc lợi", "ty_welfare"], ["Thám hiểm", "ty_explore"]]};const sk=events.map(([ma,ten,key])=>({ma,ten,emo:schema.tv.su_kien.find(x=>x.ma===ma)?.emo||"◆",con:key?[row("Tự động theo cấu hình Go",key),...(extra[ma]||[]).map(([t,k])=>row(t,k))]:[label("Dùng trang nâng cao")]}));
 for(const role of ["tv","clone"]){schema[role].hang_ngay=daily;schema[role].su_kien=sk}
 return schema;
}
