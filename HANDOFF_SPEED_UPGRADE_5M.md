# Quy Trình Bàn Giao & Nâng Cấp Toàn Bộ Tool TYTD Chạy Nhanh Trong 5 Phút

> **Mục đích**: Tài liệu bàn giao đầy đủ trạng thái hệ thống, quy tắc bắt buộc, bảng điểm nghẽn tốc độ (kèm đường dẫn file & số dòng chính xác) và checklist tiến độ để **Agent mới sau khi reset hạn mức** có thể tiếp tục ngay mà không cần dò lại từ đầu.

---

## 1. Trạng Thái Hệ Thống Hiện Tại (Cập Nhật 2026-12-29 20:52 ICT)

### Các dịch vụ đang chạy live
| Tool | Đường dẫn chạy | Port Web | Trạng thái |
|---|---|---|---|
| **ThienMa-Pro** | `C:\Users\ad\Documents\Codex\2026-12-14\o\outputs\ThienMa-Batch\ThienMa-Pro.exe` | `http://127.0.0.1:8097` | Đang chạy (**46 / 206 acc online**; `elixir_comp_config.json` & `phucdia-local.dat` lưu bền vững) |
| **tytd-leveler** | `C:\Users\ad\.gemini\antigravity\scratch\tytd_auto_bot\build\tytd_leveler.exe` | `http://127.0.0.1:8081` | Đang chạy (**74 acc** cày lên Lv 60 + NV `#100100`) |

### Mã nguồn & Repo GitHub (Private)
- **GitHub Private Repo**: `https://github.com/tuantu1406/tytd-tools` (nhánh `main`)
- **Bản cục bộ đồng bộ**: `C:\Users\ad\.gemini\antigravity\scratch\tytd-tools-repo`
  - `ThienMa-Pro/` ← đồng bộ từ `C:\Users\ad\Documents\Codex\2026-12-14\o\outputs\ThienMa-Pro\source`
  - `tytd-leveler/` ← đồng bộ từ `C:\Users\ad\.gemini\antigravity\scratch\tytd_auto_bot`
  - `tytd-reg/` ← đồng bộ từ `C:\Users\ad\.gemini\antigravity\scratch\tytd_reg`
- **Commit gần nhất trước gói nâng cấp 5p**: `319032a`
  - `319032a`: Vòng 3 Đại Hội Luyện Đan nâng lên **64 acc song song**, tách 2 pha 0ms delay, cache bảng 3p, thêm nút **🔥 ĐUA XẢ LIÊN TỤC (0.35s)**.
  - `bc8b39f`: Thi Đấu Bang — clone tự nhả NV `512` (Chợ Tiên Tài 35đ) khi gặp `Mã 101`/`Mã 304` & chặn nhận lại 10p.
  - `a7af5d6`: Thêm module **Loạn Đấu Bang (`/ev/loandaubang`, `ActivityType=53`)** kèm AI chọn mục tiêu tối ưu điểm.

### Quy tắc BẮT BUỘC (KHÔNG ĐƯỢC VI PHẠM)
1. **KHÔNG BAO GIỜ sửa 4 file Thiên Ma đóng băng**: `tm_defend.go`, `tm_defend_test.go`, `tm-multi.html`, `tm-panel.html`.
2. **GIỮ NGUYÊN toàn bộ cơ chế chống rate-limit của server**:
   - `player.go`: giữ nguyên `playerRet34Until` (75s/acc) & `breather` (4s global) khi dính `ret=34`/`ret=505`.
   - `elixir_comp.go`: giữ nguyên `ecPlantCooldown` (60s khi dính `Mã 30`), `ecShop163Cooldown` (10p khi dính `Mã 101`/`304`), và `tryRelease512`.
   - `player_petsfight_ex.go`: **GIỮ NGUYÊN `1100ms` ở L1027 & L1072** (CD battle cứng của server).
   - `tytd_auto_bot/leveler_engine.go`: giữ nguyên `actionCooldown` và cổng `TargetLevel = 60` + NV `#100100`.
3. **Quy trình build, deploy & giữ acc online**:
   - Trước khi tắt `ThienMa-Pro.exe`, LUÔN snapshot danh sách acc đang `online` qua `GET http://127.0.0.1:8097/api/acc/status` (header `X-PD-Local: 1`, `Origin: http://127.0.0.1:8097`).
   - Build từ `ThienMa-Pro\source`: `go build -o 'C:\Users\ad\Documents\Codex\2026-12-14\o\work\ThienMa-Pro-new.exe' ./cmd`.
   - Backup bản cũ vào `work\backup-YYYYMMDDHHMM` và **xóa mọi `work\backup-*` cũ hơn** (chỉ giữ đúng **1 backup mới nhất**).
   - Khởi động lại `.\ThienMa-Pro.exe -port 8097`, rồi gọi `POST /api/acc/action` (`{"tks":[...], "action":"start"}`) cho lại toàn bộ acc đã snapshot + đảm bảo **AZEZ + nhóm `bee` (`g1798350968665263000`)** online chạy tiếp Thi Đấu Bang.
4. **Đồng bộ GitHub sạch sau mỗi lần sửa code**:
   - Tuyệt đối loại trừ `*.exe`, `*.dll`, `*.dat*`, `*.db*`, `*.sqlite*`, `*.csv`, `*.xlsx`, `*.xls`, `*.log`, `.env*`, `*_state.json`, `build/`, `backup-*/`, `cmd/gen`.
   - Không gộp lệnh `gh` với `git` trên cùng dòng lệnh.

---

## 2. Checklist Tiến Độ Nâng Cấp Toàn Bộ Tool (< 5 Phút)

### Giai đoạn 1 — Tài liệu bàn giao
- [x] Viết & đẩy quy trình bàn giao `HANDOFF_SPEED_UPGRADE_5M.md` lên GitHub `main`.

### Giai đoạn 2 — Nâng tốc toàn bộ `ThienMa-Pro`
- [x] `player.go` (`waitPacedLoginSlot` ~L697): rút login slot `2s → 700ms` (giữ nguyên backoff 75s + breather 4s khi `ret=34`/`505`).
- [x] `player_daily_tasks.go` (~L81..283): rút sleep giữa các bước `450/300/500/800/350/550ms → 120–300ms`.
- [x] `player_ev_missions.go` (~L80..127): rút `60/50ms → 30ms`, `700ms → 300ms`.
- [x] `player_unified_events.go` (~L560..642): rút `150→80ms`, `1000→350ms`, `100→50ms`, `70→35ms`.
- [x] `player_pharmacy.go` (Vòng 2): rút `350ms → 100ms` (L1128, L2090, L2157), `120ms → 60ms` (L1559), `1200ms → 400ms` (L1567).
- [x] `player_unionbattle.go` (~L1218..1570 & `forAll`): rút sleep `600→300ms`, `350→160ms`, `250→120ms`, `200→100ms`, `150→80ms`, `120→60ms`, `80→40ms`; giới hạn song song semaphore `32` acc.
- [x] `player_peakduel_ex.go` (~L602..669): rút `180→80ms`, `600→250ms`, `150→80ms`.
- [x] `player_tyloo.go` (~L1165..1760) & `player_phase2_events.go` (~L243..377): rút `1200→350ms`, `350→150ms`, `200→100ms`, `150→80ms`, `120→60ms`, `100→50ms`.
- [x] `player_petsfight_ex.go` (~L739..983 ONLY): rút sleep phi-chiến đấu xuống `40–150ms`, **GIỮ NGUYÊN `1100ms` ở L1027 & L1072**.
- [x] `elixir_comp.go` (~L322): rút chu kỳ quét bảng `20s → 10s` (giữ nguyên `ecPlantCooldown` 60s & `ecShop163Cooldown` 10p).
- [x] Thêm nút 1-click **⚡ Turbo Quét Nhanh Tất Cả (<5p)** trên Hub `/ev` (`web_event_pages.go` + `webtmpl/event_hub.html`, worker pool 40 acc song song, 0 Ngọc an toàn).

### Giai đoạn 3 — Test, Build, Deploy & Resume `ThienMa-Pro`
- [x] `go test -v -run "TestElixirComp|TestUnionBattle|TestPharm3|TestEvMissions" .` PASS 28/28 (100%).
- [x] Build `ThienMa-Pro.exe` (`SHA-256: 1B2875142126A4AFF77D3A4459FC0063A1E1450327B9C1EA4E1D3D8C377B78D2`), giữ đúng 1 backup `work\backup-202612292100`, khởi động lại port `8097`, đăng nhập lại đủ 63 acc (kèm AZEZ + Bang Bee).
- [x] Đồng bộ mã nguồn sạch lên GitHub `main`.

### Giai đoạn 4 — Nâng tốc `tytd-leveler`
- [x] `leveler_engine.go`: rút `3500ms → 1500ms` (L1255), `1500ms → 700ms` (L1477), `6s → 2500ms` (L1497), giữ nguyên `actionCooldown` & cổng Lv 60 + NV `#100100`.
- [x] `go test -v -run TestLeveler .` PASS 9/9 (100%), build `.\build\tytd_leveler.exe`, khởi động lại port `8081`, kiểm tra đủ 74 acc, đẩy lên GitHub `main`.

---

## 3. Câu Lệnh Bàn Giao (Copy & Dán Cho Agent Mới Sau Khi Reset Hạn Mức)

> **Dán nguyên đoạn dưới đây cho Agent mới:**
>
> *"Đọc file `C:\Users\ad\.gemini\antigravity\scratch\tytd-tools-repo\HANDOFF_SPEED_UPGRADE_5M.md` và tiếp tục hoàn thành mọi mục còn `[ ]` trong quy trình nâng cấp tốc độ toàn bộ tool (< 5 phút). Tuân thủ đủ quy tắc: không sửa 4 file Thiên Ma đóng băng, giữ nguyên chống rate-limit Mã 30/101/ret=34 và 1100ms battle CD của PetsFight, snapshot & đăng nhập lại toàn bộ acc (kèm AZEZ + Bang Bee chạy tiếp Thi Đấu Bang) khi deploy, chỉ giữ 1 backup mới nhất, và đồng bộ mã nguồn sạch lên GitHub `tuantu1406/tytd-tools`."*
