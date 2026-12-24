package request

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/gorilla/websocket"
)

// ParseProxyURL normalizes common proxy formats into a standard *url.URL:
//   - "ip:port" -> http://ip:port
//   - "ip:port:user:pass" -> http://user:pass@ip:port
//   - "http://user:pass@ip:port" / "https://..." / "socks5://user:pass@ip:port"
func ParseProxyURL(raw string) (*url.URL, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return nil, nil
	}
	if !strings.Contains(s, "://") {
		parts := strings.Split(s, ":")
		switch len(parts) {
		case 2:
			s = "http://" + parts[0] + ":" + parts[1]
		case 4:
			s = "http://" + url.UserPassword(parts[2], parts[3]).String() + "@" + parts[0] + ":" + parts[1]
		default:
			s = "http://" + s
		}
	}
	u, err := url.Parse(s)
	if err != nil || u.Host == "" {
		return nil, fmt.Errorf("proxy không hợp lệ (%q)", raw)
	}
	return u, nil
}

// dialSOCKS5 performs a pure-Go RFC 1928 SOCKS5 connect (no-auth or user/pass).
func dialSOCKS5(ctx context.Context, proxyURL *url.URL, network, addr string) (net.Conn, error) {
	d := &net.Dialer{Timeout: 15 * time.Second}
	conn, err := d.DialContext(ctx, "tcp", proxyURL.Host)
	if err != nil {
		return nil, fmt.Errorf("không kết nối được SOCKS5 %s: %w", proxyURL.Host, err)
	}
	ok := false
	defer func() {
		if !ok {
			_ = conn.Close()
		}
	}()
	_ = conn.SetDeadline(time.Now().Add(15 * time.Second))

	var user, pass string
	hasAuth := false
	if proxyURL.User != nil {
		user = proxyURL.User.Username()
		pass, _ = proxyURL.User.Password()
		hasAuth = user != "" || pass != ""
	}
	if hasAuth {
		_, err = conn.Write([]byte{0x05, 0x02, 0x00, 0x02})
	} else {
		_, err = conn.Write([]byte{0x05, 0x01, 0x00})
	}
	if err != nil {
		return nil, err
	}
	var resp [2]byte
	if _, err := io.ReadFull(conn, resp[:]); err != nil {
		return nil, err
	}
	if resp[0] != 0x05 || resp[1] == 0xFF {
		return nil, fmt.Errorf("SOCKS5 từ chối phương thức xác thực (0x%02x)", resp[1])
	}
	if resp[1] == 0x02 {
		buf := make([]byte, 0, 3+len(user)+len(pass))
		buf = append(buf, 0x01, byte(len(user)))
		buf = append(buf, user...)
		buf = append(buf, byte(len(pass)))
		buf = append(buf, pass...)
		if _, err := conn.Write(buf); err != nil {
			return nil, err
		}
		var authResp [2]byte
		if _, err := io.ReadFull(conn, authResp[:]); err != nil {
			return nil, err
		}
		if authResp[1] != 0x00 {
			return nil, fmt.Errorf("SOCKS5 sai tài khoản/mật khẩu proxy")
		}
	}

	host, portStr, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, err
	}
	portNum, err := strconv.Atoi(portStr)
	if err != nil || portNum <= 0 || portNum > 65535 {
		return nil, fmt.Errorf("cổng không hợp lệ: %s", portStr)
	}

	req := []byte{0x05, 0x01, 0x00}
	if ip := net.ParseIP(host); ip != nil {
		if ip4 := ip.To4(); ip4 != nil {
			req = append(req, 0x01)
			req = append(req, ip4...)
		} else {
			req = append(req, 0x04)
			req = append(req, ip.To16()...)
		}
	} else {
		req = append(req, 0x03, byte(len(host)))
		req = append(req, host...)
	}
	var pbuf [2]byte
	binary.BigEndian.PutUint16(pbuf[:], uint16(portNum))
	req = append(req, pbuf[:]...)
	if _, err := conn.Write(req); err != nil {
		return nil, err
	}

	var hdr [4]byte
	if _, err := io.ReadFull(conn, hdr[:]); err != nil {
		return nil, err
	}
	if hdr[1] != 0x00 {
		return nil, fmt.Errorf("SOCKS5 connect lỗi mã 0x%02x", hdr[1])
	}
	switch hdr[3] {
	case 0x01:
		var skip [6]byte
		_, err = io.ReadFull(conn, skip[:])
	case 0x03:
		var l [1]byte
		if _, err = io.ReadFull(conn, l[:]); err == nil {
			skip := make([]byte, int(l[0])+2)
			_, err = io.ReadFull(conn, skip)
		}
	case 0x04:
		var skip [18]byte
		_, err = io.ReadFull(conn, skip[:])
	}
	if err != nil {
		return nil, err
	}
	_ = conn.SetDeadline(time.Time{})
	ok = true
	return conn, nil
}

// NewHTTPClient builds an *http.Client routed through proxyRaw (empty = direct).
func NewHTTPClient(proxyRaw string, timeout time.Duration) (*http.Client, error) {
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	u, err := ParseProxyURL(proxyRaw)
	if err != nil {
		return nil, err
	}
	tr := &http.Transport{
		DisableKeepAlives: true,
	}
	if u != nil {
		scheme := strings.ToLower(u.Scheme)
		if scheme == "socks5" || scheme == "socks5h" {
			tr.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
				return dialSOCKS5(ctx, u, network, addr)
			}
		} else {
			tr.Proxy = http.ProxyURL(u)
		}
	}
	return &http.Client{Timeout: timeout, Transport: tr}, nil
}

// NewWSDialer builds a *websocket.Dialer routed through proxyRaw (empty = direct).
func NewWSDialer(proxyRaw string, timeout time.Duration) (*websocket.Dialer, error) {
	if timeout <= 0 {
		timeout = 15 * time.Second
	}
	u, err := ParseProxyURL(proxyRaw)
	if err != nil {
		return nil, err
	}
	d := &websocket.Dialer{
		HandshakeTimeout: timeout,
	}
	if u != nil {
		scheme := strings.ToLower(u.Scheme)
		if scheme == "socks5" || scheme == "socks5h" {
			d.NetDialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
				return dialSOCKS5(ctx, u, network, addr)
			}
		} else {
			d.Proxy = http.ProxyURL(u)
		}
	}
	return d, nil
}

// LoginWithProxy runs all 4 login steps (gPassport -> Funtap -> server/list -> player/login)
// through the account's dedicated proxy (or direct if proxyRaw is empty).
func LoginWithProxy(username, password string, serverID int, proxyRaw string) (string, string, uint64, error) {
	cli, err := NewHTTPClient(proxyRaw, 30*time.Second)
	if err != nil {
		return "", "", 0, err
	}
	ua := "Dalvik/2.1.0 (Linux; U; Android 10; SM-G950FD Build/QQ3A.200805.001)"

	// Step 1: gPassport
	params1 := url.Values{
		"packageName": {"com.global.dqvn.pch5"},
		"uname":       {username},
		"password":    {RSAPKCS1Encrypt(password)},
		"game_id":     {"349"},
	}
	req1, err := http.NewRequest("GET", "https://gpassport.slfuntap.com/web_login/login?"+params1.Encode(), nil)
	if err != nil {
		return "", "", 0, err
	}
	req1.Header.Set("User-Agent", ua)
	resp1, err := cli.Do(req1)
	if err != nil {
		return "", "", 0, fmt.Errorf("bước 1 gPassport: %w", err)
	}
	body1, _ := io.ReadAll(resp1.Body)
	resp1.Body.Close()
	if resp1.StatusCode != http.StatusOK {
		return "", "", 0, fmt.Errorf("bước 1 gPassport: HTTP %d — %s", resp1.StatusCode, snip(body1))
	}
	var passportToken string
	for _, c := range resp1.Cookies() {
		if c.Name == "X_Passport_Token" {
			passportToken = c.Value
			break
		}
	}
	if passportToken == "" {
		return "", "", 0, fmt.Errorf("bước 1 gPassport: sai mật khẩu hoặc acc chưa đăng ký (%q)", username)
	}

	// Step 2: Funtap enterGameUrl
	req2, err := http.NewRequest("GET", "https://h5.slfuntap.com/h5/play_games/enterGameUrl?game_id=349", nil)
	if err != nil {
		return "", "", 0, err
	}
	req2.Header.Set("User-Agent", ua)
	req2.AddCookie(&http.Cookie{Name: "X_Passport_Token", Value: passportToken})
	resp2, err := cli.Do(req2)
	if err != nil {
		return "", "", 0, fmt.Errorf("bước 2 funtap: %w", err)
	}
	body2, _ := io.ReadAll(resp2.Body)
	resp2.Body.Close()
	if resp2.StatusCode != http.StatusOK {
		return "", "", 0, fmt.Errorf("bước 2 funtap: HTTP %d — %s", resp2.StatusCode, snip(body2))
	}
	var api2 struct {
		Result float64                `json:"result"`
		Data   map[string]interface{} `json:"data"`
	}
	if err := json.Unmarshal(body2, &api2); err != nil || api2.Result != 1 {
		return "", "", 0, fmt.Errorf("bước 2 funtap lỗi — %s", snip(body2))
	}
	enterURL, _ := api2.Data["enterUrl"].(string)
	parsedURL, err := url.Parse(enterURL)
	if err != nil || enterURL == "" {
		return "", "", 0, fmt.Errorf("bước 2 funtap: enterUrl hỏng")
	}
	qp := rawQueryParams(parsedURL.RawQuery)
	userID := getFirstValue(qp, "uid")
	resMap := map[string]string{
		"userId":    userID,
		"timeStamp": getFirstValue(qp, "timestamp"),
		"sign":      getFirstValue(qp, "sign"),
	}
	jb, _ := json.Marshal(resMap)
	sessionData := url.QueryEscape(string(jb))

	// Step 3: server/list
	body3Req, _ := json.Marshal(map[string]any{"openId": userID, "channelId": 71})
	req3, err := http.NewRequest("POST", "https://login-xddq-vn.gamescombine.com/server/list", bytes.NewBuffer(body3Req))
	if err != nil {
		return "", "", 0, err
	}
	req3.Header.Set("User-Agent", ua)
	req3.Header.Set("Content-Type", "application/json")
	resp3, err := cli.Do(req3)
	if err != nil {
		return "", "", 0, fmt.Errorf("bước 3 server/list: %w", err)
	}
	body3, _ := io.ReadAll(resp3.Body)
	resp3.Body.Close()
	var svList struct {
		ServerList []struct {
			ServerID int    `json:"serverId"`
			Address  string `json:"address"`
		} `json:"serverList"`
	}
	if err := json.Unmarshal(body3, &svList); err != nil {
		return "", "", 0, fmt.Errorf("bước 3 server/list: JSON lạ")
	}
	gameURL := ""
	for _, sv := range svList.ServerList {
		if sv.ServerID == serverID {
			gameURL = sv.Address
			break
		}
	}
	if gameURL == "" {
		return "", "", 0, fmt.Errorf("bước 3: server %d không tồn tại", serverID)
	}

	// Step 4: player/login (unique per-account deviceId derived from username)
	devID := fmt.Sprintf("tytd-win-%s-%d", username, serverID)
	body4Req, _ := json.Marshal(map[string]any{
		"data":        sessionData,
		"loginType":   2,
		"deviceplate": "Windows",
		"deviceId":    devID,
		"channelId":   71,
		"packageId":   "71004001",
	})
	doPlayerLogin := func() (struct {
		Ret              int    `json:"ret"`
		Token            string `json:"token"`
		WsAddress        string `json:"wsAddress"`
		PlayerID         uint64 `json:"playerId"`
		CreatePlayer     bool   `json:"createPlayer"`
		ForbiddenEndTime int64  `json:"forbiddenEndTime"`
	}, []byte, error) {
		var rsp4 struct {
			Ret              int    `json:"ret"`
			Token            string `json:"token"`
			WsAddress        string `json:"wsAddress"`
			PlayerID         uint64 `json:"playerId"`
			CreatePlayer     bool   `json:"createPlayer"`
			ForbiddenEndTime int64  `json:"forbiddenEndTime"`
		}
		req4, err := http.NewRequest("POST", gameURL+"/player/login", bytes.NewBuffer(body4Req))
		if err != nil {
			return rsp4, nil, err
		}
		req4.Header.Set("User-Agent", ua)
		req4.Header.Set("Content-Type", "application/json")
		resp4, err := cli.Do(req4)
		if err != nil {
			return rsp4, nil, fmt.Errorf("bước 4 player/login: %w", err)
		}
		body4, _ := io.ReadAll(resp4.Body)
		resp4.Body.Close()
		if resp4.StatusCode != http.StatusOK {
			return rsp4, body4, fmt.Errorf("bước 4 player/login: HTTP %d — %s", resp4.StatusCode, snip(body4))
		}
		if err := json.Unmarshal(body4, &rsp4); err != nil {
			return rsp4, body4, fmt.Errorf("bước 4 player/login: JSON lạ")
		}
		return rsp4, body4, nil
	}

	rsp4, body4, err := doPlayerLogin()
	if err != nil {
		return "", "", 0, err
	}
	if rsp4.Ret != 0 {
		switch {
		case rsp4.ForbiddenEndTime > 0:
			return "", "", 0, fmt.Errorf("acc bị khóa tạm tới %s (ret=%d)", time.UnixMilli(rsp4.ForbiddenEndTime).In(ict).Format("15:04 02/01"), rsp4.Ret)
		case rsp4.Ret == 34:
			return "", "", 0, fmt.Errorf("ret=34 (server khóa tạo acc mới hoặc IP bị giới hạn)")
		default:
			return "", "", 0, fmt.Errorf("bước 4 player/login từ chối ret=%d — %s", rsp4.Ret, snip(body4))
		}
	}

	// Step 4b: Brand-new account on this server -> call /player/createRole and re-login
	if rsp4.CreatePlayer || (rsp4.WsAddress == "" && rsp4.PlayerID > 0) {
		roleID := int32(1 + (time.Now().UnixNano() % 3))
		crPayload, _ := json.Marshal(map[string]any{
			"roleId":    roleID,
			"playerId":  rsp4.PlayerID,
			"enterType": 0,
		})
		crReq, err := http.NewRequest("POST", gameURL+"/player/createRole", bytes.NewBuffer(crPayload))
		if err != nil {
			return "", "", 0, err
		}
		crReq.Header.Set("User-Agent", ua)
		crReq.Header.Set("Content-Type", "application/json")
		crResp, err := cli.Do(crReq)
		if err != nil {
			return "", "", 0, fmt.Errorf("player/createRole lỗi mạng: %w", err)
		}
		crBody, _ := io.ReadAll(crResp.Body)
		crResp.Body.Close()
		if crResp.StatusCode != http.StatusOK {
			return "", "", 0, fmt.Errorf("player/createRole HTTP %d — %s", crResp.StatusCode, snip(crBody))
		}
		rsp4, body4, err = doPlayerLogin()
		if err != nil {
			return "", "", 0, err
		}
		if rsp4.Ret != 0 || rsp4.WsAddress == "" {
			return "", "", 0, fmt.Errorf("sau createRole vẫn chưa vào được server (ret=%d) — %s", rsp4.Ret, snip(body4))
		}
	}
	return rsp4.Token, rsp4.WsAddress, rsp4.PlayerID, nil
}
