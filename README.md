# TYTD Tools (Private)

Bộ công cụ quản lý và tự động hóa Tiểu Yêu Tầm Đạo, được chia thành 3 thư mục độc lập:

## Cấu trúc thư mục

| Thư mục | Mô tả | Lệnh build |
|---|---|---|
| `ThienMa-Pro/` | Bot đa tài khoản Web UI (port `8097`): Phúc Địa, Sự kiện, Thi Đấu Bang, Hang Rồng, Bảo Mật tài khoản, hàng đợi đăng nhập giãn cách chống `ret=34`. | `cd ThienMa-Pro && go build -o ThienMa-Pro.exe ./cmd` |
| `tytd-leveler/` | Bot cày acc tự động Lv 1 → NV `#100081` (port `8081`): tự tạo nhân vật, nâng Tiên Thụ, Phúc Địa, Yêu Vương, tự động giữ Đào chờ Phúc Địa & xin vào Bang. | `cd tytd-leveler && go build -o tytd_leveler.exe ./cmd/leveler` |
| `tytd-reg/` | Công cụ đăng ký tài khoản Funtap hàng loạt (port `8099`) hỗ trợ Proxy và xuất Excel. | `cd tytd-reg && go build -o tytd_reg.exe .` |

## Bảo mật
- Toàn bộ file dữ liệu tài khoản (`*.dat`, `*.csv`, `*.xlsx`, `leveler_state.json`, `*.log`, `*.exe`) đã được loại trừ trong `.gitignore` và không bao giờ được đẩy lên Git.