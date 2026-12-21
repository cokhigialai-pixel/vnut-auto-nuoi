MÃ NGUỒN APP OVERLAY (bản 9.22) — BẢN CHIA SẺ

Bản này đã xoá hết địa chỉ, mã số và khoá riêng của server Viet Nam Ultra.
Muốn dùng cho server của bạn, thay các chỗ sau (tìm đúng chữ này trong mã nguồn):

  tram.example.com                 -> địa chỉ Trạm (máy chủ trung gian) của bạn
  your-server.example.com          -> trang web của server bạn
  203.0.113.10                     -> IP máy chủ game của bạn
  YOUR_GITHUB/YOUR_REPO            -> kho GitHub bạn dùng để phát hành bản cập nhật
  your-islepilot-server            -> tên server của bạn trên IslePilot
  srv_your_server                  -> mã server của bạn trên Synstack
  discord.gg/your-invite           -> link mời Discord của bạn
  THAY_BANG_KHOA_CONG_KHAI_CUA_BAN -> khoá công khai ký bản cập nhật của bạn (update.go)
  "0" trong f2test.go / drpc.go    -> Steam ID chủ server / mã app Discord của bạn

App cần một Trạm riêng để chạy các chức năng (tự nuôi, kho, cửa hàng...).
Mã Trạm KHÔNG có trong gói này.

Dựng file chạy (cần Go 1.22+):
  GOOS=windows GOARCH=amd64 go build -trimpath -ldflags "-H windowsgui -s -w" -o VNUT-LAUNCHER.exe .
Sửa tool.js xong phải nén lại: gzip -9 -c tool.js > tool.js.gz
