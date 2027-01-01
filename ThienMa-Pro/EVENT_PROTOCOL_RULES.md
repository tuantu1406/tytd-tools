# Quy tắc chuẩn hóa gói tin Sự kiện (ThienMa-Pro)

## 1. Nguyên tắc bắt buộc khi triển khai / chỉnh sửa mọi module sự kiện
1. **Không dùng `tylooReqActID(aid)` cho lệnh hành động**: `tylooReqActID(aid)` chỉ được dùng cho các lệnh đọc dữ liệu / vào map / nhận thưởng mốc không có tham số phụ. Mọi lệnh hành động (tung xúc xắc, di chuyển, đánh quái, xử lý ô sự kiện, phá bẫy, đổi lượt...) phải có hàm dựng payload riêng.
2. **Điền đầy đủ mọi trường `optional` phân loại thao tác theo đúng client gốc**: Trước khi gửi bất kỳ lệnh hành động mới nào, bắt buộc đối chiếu handler tương ứng của client để điền đúng giá trị cho các trường như `operateType`, `action`, `type`, `index`, `askHelp`, `isLeave` — tuyệt đối không bỏ trống để tránh gửi giá trị mặc định `0` bất thường lên server.
3. **Kiểm tra `ret != 0` trước khi ghi đè snapshot**: Các hàm `Sync` không được ghi đè trạng thái cục bộ thành `0` khi server trả mã lỗi tạm thời (`ret != 0`) hoặc `timeout`.
4. **Giãn nhịp và retry hợp lý khi gặp `ret = 30`** (*Tần suất yêu cầu quá dày*): Áp dụng backoff tăng dần và tránh gửi dồn nhiều gói thăm dò liên tiếp trong lúc đang chạy vòng xả chính.

## 2. Danh sách các sự kiện đã cài đặt & xác nhận tuân thủ trong `ThienMa-Pro`
- **Ngự Khôi Tranh Phong (`321`)** — `player_puppet_ex.go`: `PuppetRollDiceReq` đã cố định `operateType = 1` (tung thường trừ thể lực chuẩn client); `PuppetEventHandleReq` gửi đúng `index = pos` và `action = 3 → 1 → 4 → 2` cho quái, `askHelp = 0` cho tự phá bẫy.
- **Tứ Thánh Bảo Vực (`131`)** — `player_monopoly_ex.go`, `player_monopoly_puppet.go`: tách riêng `MonopolyRollDiceReq` và `MonopolyRemoteRollDiceReq`, xử lý ô sự kiện có đủ `index = mapPos`.
- **Chiến Trường Thượng Cổ (`175`)** — `player_warseason.go`: đầy đủ tham số di chuyển/khiêu chiến/công thành.
- **Đại Náo Thiên Cung (`305`)** — `player_heavenbattle.go`: đầy đủ tham số mở ô/khiêu chiến/quét.
- **Công Thành Chiến (`60`)** — `player_unionareawar.go`: đầy đủ tham số khu vực/đối thủ.
- **Thần Khư Cấm Địa (`345`)** — `player_tyloo.go`: đầy đủ tham số tầng/ô/đối thủ.
- **Tây Du (`XiYou`)** — `player_xiyou.go`: `XiYouAttackReq` truyền rõ `ActivityId` và `Times`.
- **Tiên Cảnh (`WeYound`)** — `player_weyound_march.go`: truyền đầy đủ tọa độ `(x, y)` và kiểm tra thể lực trước khi cuốc.
- **Côn Lôn (`KunlunWar`)** — `player_event_kunlun.go`: truyền đầy đủ `ActivityId` và `Target`.
- **Thiên Ma / Bồng Lai (`GodIsland`)** — `player_event.go`: truyền đầy đủ `cityID` và tham số hành quân/đánh.
- **Đấu Thú (`PetsFight`)** — `player_petsfight_ex.go`: đầy đủ tham số khiêu chiến/đấu trường.

## 3. Quy trình cho các sự kiện sẽ bổ sung về sau
- Mọi sự kiện mới khi được yêu cầu tích hợp vào `ThienMa-Pro` đều phải đi qua checklist ở Mục 1 và cập nhật vào danh sách Mục 2 ngay sau khi kiểm thử thực tế đạt chuẩn gói tin client.
