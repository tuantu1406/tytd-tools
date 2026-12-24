package request

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// GPassportBindInfo summarizes third-party bindings returned by
// POST https://gpassport.slfuntap.com/center/ajax/get_user_bind_info_json.
type GPassportBindInfo struct {
	Bindings []string `json:"bindings"`
	Raw      string   `json:"-"`
}

func gpHTTPClient(proxyRaw string, timeout time.Duration) *http.Client {
	if strings.TrimSpace(proxyRaw) != "" {
		if cli, err := NewHTTPClient(proxyRaw, timeout); err == nil && cli != nil {
			return cli
		}
	}
	return &http.Client{Timeout: timeout}
}

// CheckGPassportLogin ONLY contacts gpassport.slfuntap.com/web_login/login
// (pure HTTP, does NOT call LoginFuntap or open any game WebSocket, so it NEVER
// kicks an active in-game session).
func CheckGPassportLogin(username, password string) (string, string, string, error) {
	tok, st, det, _, err := CheckGPassportLoginWithProxy(username, password, "")
	return tok, st, det, err
}

// CheckGPassportLoginWithProxy is the proxy-aware version of CheckGPassportLogin.
// rateLimited is true on HTTP 429/403/503 or transport errors so callers can back off.
func CheckGPassportLoginWithProxy(username, password, proxyRaw string) (string, string, string, bool, error) {
	baseURL := "https://gpassport.slfuntap.com/web_login/login"
	params := url.Values{
		"packageName": {"com.global.dqvn.pch5"},
		"uname":       {username},
		"password":    {RSAPKCS1Encrypt(password)},
		"game_id":     {"349"},
	}
	req, err := http.NewRequest("GET", baseURL+"?"+params.Encode(), nil)
	if err != nil {
		return "", "error", "lỗi tạo request", false, err
	}
	req.Header.Set("User-Agent", "Dalvik/2.1.0 (Linux; U; Android 10; SM-G950FD Build/QQ3A.200805.001)")

	client := gpHTTPClient(proxyRaw, 20*time.Second)
	resp, err := client.Do(req)
	if err != nil {
		return "", "error", "lỗi mạng: " + err.Error(), true, err
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusServiceUnavailable {
		return "", "error", fmt.Sprintf("Bị giới hạn tốc độ / chặn tạm thời (HTTP %d)", resp.StatusCode), true, fmt.Errorf("HTTP %d: %s", resp.StatusCode, snip(body))
	}
	if resp.StatusCode != http.StatusOK {
		return "", "error", fmt.Sprintf("HTTP %d", resp.StatusCode), false, fmt.Errorf("HTTP %d: %s", resp.StatusCode, snip(body))
	}
	for _, c := range resp.Cookies() {
		if c.Name == "X_Passport_Token" && strings.TrimSpace(c.Value) != "" {
			return c.Value, "ok", "Đăng nhập gPassport hợp lệ", false, nil
		}
	}

	raw := strings.TrimSpace(string(body))
	low := strings.ToLower(raw)
	if strings.Contains(raw, "-900209") ||
		strings.Contains(raw, "-900201") ||
		strings.Contains(low, "password") ||
		strings.Contains(low, "mật khẩu") ||
		strings.Contains(low, "incorrect") ||
		strings.Contains(low, "not exist") ||
		strings.Contains(low, "account") {
		return "", "wrong_pass", "Sai mật khẩu hoặc tài khoản đã bị đổi MK (" + snip(body) + ")", false, nil
	}
	if strings.Contains(low, "too many") || strings.Contains(low, "frequent") || strings.Contains(low, "limit") {
		return "", "error", "Bị giới hạn tần suất (" + snip(body) + ")", true, nil
	}
	return "", "error", "Không nhận được token (" + snip(body) + ")", false, nil
}

// GetGPassportBindInfo queries linked third-party accounts (FB, Google, Apple, Email, etc.)
// using an existing X_Passport_Token cookie (pure HTTP to gpassport.slfuntap.com).
func GetGPassportBindInfo(token string) (*GPassportBindInfo, error) {
	return GetGPassportBindInfoWithProxy(token, "")
}

func GetGPassportBindInfoWithProxy(token, proxyRaw string) (*GPassportBindInfo, error) {
	if strings.TrimSpace(token) == "" {
		return nil, fmt.Errorf("thiếu X_Passport_Token")
	}
	form := url.Values{
		"gameId":      {"349"},
		"game_id":     {"349"},
		"language":    {"vi-VN"},
		"appLanguage": {"vi-VN"},
	}
	req, err := http.NewRequest("POST", "https://gpassport.slfuntap.com/center/ajax/get_user_bind_info_json", strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/126.0.0.0 Safari/537.36")
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Origin", "https://gabres.slfuntap.com")
	req.Header.Set("Referer", "https://gabres.slfuntap.com/platform/webPassport.html")
	req.AddCookie(&http.Cookie{Name: "X_Passport_Token", Value: token})

	client := gpHTTPClient(proxyRaw, 20*time.Second)
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 16384))
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d: %s", resp.StatusCode, snip(body))
	}

	var parsed struct {
		Result any            `json:"result"`
		Msg    string         `json:"msg"`
		Data   map[string]any `json:"data"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, fmt.Errorf("JSON lạ: %s", snip(body))
	}
	out := &GPassportBindInfo{Raw: string(body)}
	if fmt.Sprint(parsed.Result) != "1" || parsed.Data == nil {
		return out, nil
	}
	checkFlag := func(key, nameKey, label string) {
		v, ok := parsed.Data[key]
		if !ok {
			return
		}
		sv := strings.TrimSpace(fmt.Sprint(v))
		if sv == "1" || strings.EqualFold(sv, "true") {
			extra := ""
			if nv, ok2 := parsed.Data[nameKey]; ok2 {
				sn := strings.TrimSpace(fmt.Sprint(nv))
				if sn != "" && sn != "<nil>" {
					extra = ": " + sn
				}
			}
			out.Bindings = append(out.Bindings, label+extra)
		}
	}
	checkFlag("IS_BIND_FB", "FB_NAME", "Facebook")
	checkFlag("IS_BIND_GP", "GP_NAME", "Google")
	checkFlag("IS_BIND_GC", "GC_NAME", "GameCenter/Apple")
	checkFlag("IS_BIND_TW", "TW_NAME", "X/Twitter")
	checkFlag("IS_BIND_LN", "LINE_NAME", "Line")
	checkFlag("IS_BIND_LINE", "LINE_NAME", "Line")
	checkFlag("IS_BIND_NV", "NAVER_NAME", "Naver")
	checkFlag("IS_BIND_NAVER", "NAVER_NAME", "Naver")
	checkFlag("IS_BIND_APPLE", "APPLE_NAME", "Apple")
	checkFlag("IS_BIND_EMAIL", "EMAIL", "Email")
	if em, ok := parsed.Data["EMAIL"]; ok {
		s := strings.TrimSpace(fmt.Sprint(em))
		if s != "" && s != "<nil>" && !strings.Contains(strings.Join(out.Bindings, ","), "Email") {
			out.Bindings = append(out.Bindings, "Email: "+s)
		}
	}
	return out, nil
}

// ChangeGPassportPassword changes the account password directly via Funtap's
// official POST https://gpassport.slfuntap.com/center/changePwd endpoint.
func ChangeGPassportPassword(username, oldPassword, newPassword string) (string, error) {
	return ChangeGPassportPasswordWithProxy(username, oldPassword, newPassword, "")
}

func ChangeGPassportPasswordWithProxy(username, oldPassword, newPassword, proxyRaw string) (string, error) {
	if len(newPassword) < 6 || len(newPassword) > 20 {
		return "", fmt.Errorf("mật khẩu mới phải từ 6 đến 20 ký tự")
	}
	if oldPassword == newPassword {
		return "", fmt.Errorf("mật khẩu mới trùng mật khẩu cũ")
	}
	token, status, detail, _, err := CheckGPassportLoginWithProxy(username, oldPassword, proxyRaw)
	if err != nil {
		return "", fmt.Errorf("đăng nhập gPassport thất bại: %w", err)
	}
	if status != "ok" || token == "" {
		return "", fmt.Errorf("không thể đổi mật khẩu: %s", detail)
	}

	doPost := func(doubleEncode bool) (bool, string, error) {
		enc := func(s string) string {
			v := RSAPKCS1Encrypt(s)
			if doubleEncode {
				return url.QueryEscape(v)
			}
			return v
		}
		form := url.Values{
			"password":    {enc(oldPassword)},
			"newPassword": {enc(newPassword)},
			"reNewPwd":    {enc(newPassword)},
			"forward":     {""},
			"terms":       {"checked"},
			"game_id":     {"349"},
			"gameId":      {"349"},
			"packageName": {"com.global.dqvn.pch5"},
			"language":    {"vi-VN"},
			"appLanguage": {"vi-VN"},
		}
		req, err := http.NewRequest("POST", "https://gpassport.slfuntap.com/center/changePwd", strings.NewReader(form.Encode()))
		if err != nil {
			return false, "", err
		}
		req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/126.0.0.0 Safari/537.36")
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("Origin", "https://gabres.slfuntap.com")
		req.Header.Set("Referer", "https://gabres.slfuntap.com/platform/webPassport.html")
		req.AddCookie(&http.Cookie{Name: "X_Passport_Token", Value: token})

		client := gpHTTPClient(proxyRaw, 25*time.Second)
		resp, err := client.Do(req)
		if err != nil {
			return false, "", err
		}
		defer resp.Body.Close()
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 8192))
		if resp.StatusCode != http.StatusOK {
			return false, snip(body), fmt.Errorf("HTTP %d: %s", resp.StatusCode, snip(body))
		}
		var parsed struct {
			Result any    `json:"result"`
			Code   any    `json:"code"`
			Msg    string `json:"msg"`
		}
		if err := json.Unmarshal(body, &parsed); err != nil {
			return false, snip(body), fmt.Errorf("phản hồi lạ: %s", snip(body))
		}
		if fmt.Sprint(parsed.Result) == "1" {
			msg := strings.TrimSpace(parsed.Msg)
			if msg == "" {
				msg = "Đổi mật khẩu thành công"
			}
			return true, msg, nil
		}
		msg := strings.TrimSpace(parsed.Msg)
		if msg == "" {
			msg = snip(body)
		}
		return false, msg, nil
	}

	ok, msg, err := doPost(true)
	if err == nil && ok {
		return msg, nil
	}
	ok2, msg2, err2 := doPost(false)
	if err2 == nil && ok2 {
		return msg2, nil
	}
	if err != nil {
		return "", err
	}
	if msg != "" {
		return "", fmt.Errorf("Funtap từ chối: %s", msg)
	}
	if err2 != nil {
		return "", err2
	}
	return "", fmt.Errorf("Funtap từ chối: %s", msg2)
}
