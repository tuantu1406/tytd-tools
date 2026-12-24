package main

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const gpassportPubKeyPEM = `-----BEGIN PUBLIC KEY-----
MIGfMA0GCSqGSIb3DQEBAQUAA4GNADCBiQKBgQDq04c6My441Gj0UFKgrqUhAUg+
kQZeUeWSPlAU9fr4HBPDldAeqzx1UR92KJHuQh/zs1HOamE2dgX9z/2oXcJaqoRIA
/FXysx+z2YlJkSk8XQLcQ8EBOkp//MZrixam7lCYpNOjadQBb2Ot0U/Ky+jF2p+Ie
8gSZ7/u+Wnr5grywIDAQAB
-----END PUBLIC KEY-----`

var unameRegex = regexp.MustCompile(`^[a-zA-Z0-9_.@]{6,30}$`)

func validateUsername(u string) error {
	if !unameRegex.MatchString(u) {
		return fmt.Errorf("tên TK %q không hợp lệ (cần 6–30 ký tự: chữ, số, _, ., @)", u)
	}
	return nil
}

func validatePassword(p string) error {
	if len(p) < 6 || len(p) > 20 {
		return fmt.Errorf("mật khẩu phải từ 6 đến 20 ký tự")
	}
	return nil
}

// rsaEncryptPassword replicates webPassport's RSAPKCS1Encrypt(timestamp|password) -> base64 -> url.QueryEscape.
func rsaEncryptPassword(text string) string {
	block, _ := pem.Decode([]byte(gpassportPubKeyPEM))
	if block == nil {
		return ""
	}
	pub, err := x509.ParsePKIXPublicKey(block.Bytes)
	if err != nil {
		return ""
	}
	rsaPub, ok := pub.(*rsa.PublicKey)
	if !ok {
		return ""
	}
	payload := fmt.Sprintf("%d|%s", time.Now().UnixMilli(), text)
	enc, err := rsa.EncryptPKCS1v15(rand.Reader, rsaPub, []byte(payload))
	if err != nil {
		return ""
	}
	return url.QueryEscape(base64.StdEncoding.EncodeToString(enc))
}

// parseProxyURL normalizes ip:port, ip:port:user:pass, http://..., socks5://... into *url.URL.
func parseProxyURL(raw string) (*url.URL, error) {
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

func dialSOCKS5(ctx context.Context, proxyURL *url.URL, network, addr string) (net.Conn, error) {
	d := &net.Dialer{Timeout: 15 * time.Second}
	conn, err := d.DialContext(ctx, "tcp", proxyURL.Host)
	if err != nil {
		return nil, err
	}
	ok := false
	defer func() {
		if !ok {
			conn.Close()
		}
	}()
	_ = conn.SetDeadline(time.Now().Add(15 * time.Second))

	hasAuth := proxyURL.User != nil && proxyURL.User.Username() != ""
	if hasAuth {
		if _, err = conn.Write([]byte{0x05, 0x02, 0x00, 0x02}); err != nil {
			return nil, err
		}
	} else {
		if _, err = conn.Write([]byte{0x05, 0x01, 0x00}); err != nil {
			return nil, err
		}
	}
	var resp [2]byte
	if _, err = io.ReadFull(conn, resp[:]); err != nil {
		return nil, err
	}
	if resp[0] != 0x05 || resp[1] == 0xff {
		return nil, fmt.Errorf("SOCKS5 từ chối phương thức xác thực")
	}
	if resp[1] == 0x02 {
		user := proxyURL.User.Username()
		pass, _ := proxyURL.User.Password()
		buf := make([]byte, 0, 3+len(user)+len(pass))
		buf = append(buf, 0x01, byte(len(user)))
		buf = append(buf, user...)
		buf = append(buf, byte(len(pass)))
		buf = append(buf, pass...)
		if _, err = conn.Write(buf); err != nil {
			return nil, err
		}
		if _, err = io.ReadFull(conn, resp[:]); err != nil {
			return nil, err
		}
		if resp[1] != 0x00 {
			return nil, fmt.Errorf("SOCKS5 sai tài khoản/mật khẩu proxy")
		}
	}

	host, portStr, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, err
	}
	port, err := strconv.Atoi(portStr)
	if err != nil {
		return nil, err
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
	binary.BigEndian.PutUint16(pbuf[:], uint16(port))
	req = append(req, pbuf[:]...)
	if _, err = conn.Write(req); err != nil {
		return nil, err
	}
	var hdr [4]byte
	if _, err = io.ReadFull(conn, hdr[:]); err != nil {
		return nil, err
	}
	if hdr[1] != 0x00 {
		return nil, fmt.Errorf("SOCKS5 connect lỗi (code %d)", hdr[1])
	}
	switch hdr[3] {
	case 0x01:
		var skip [6]byte
		_, _ = io.ReadFull(conn, skip[:])
	case 0x03:
		var l [1]byte
		_, _ = io.ReadFull(conn, l[:])
		skip := make([]byte, int(l[0])+2)
		_, _ = io.ReadFull(conn, skip)
	case 0x04:
		var skip [18]byte
		_, _ = io.ReadFull(conn, skip[:])
	}
	_ = conn.SetDeadline(time.Time{})
	ok = true
	return conn, nil
}

func newHTTPClient(proxyRaw string, timeout time.Duration) (*http.Client, error) {
	if timeout <= 0 {
		timeout = 20 * time.Second
	}
	u, err := parseProxyURL(proxyRaw)
	if err != nil {
		return nil, err
	}
	tr := &http.Transport{DisableKeepAlives: true}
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

func snipBody(b []byte) string {
	s := strings.TrimSpace(string(b))
	if len(s) > 200 {
		s = s[:200] + "…"
	}
	return s
}

type registerResult struct {
	Success     bool
	Token       string
	Message     string
	RateLimited bool
}

// registerGPassport calls Funtap's official GET https://gpassport.slfuntap.com/web_register/register.
func registerGPassport(username, password, proxyRaw string) registerResult {
	if err := validateUsername(username); err != nil {
		return registerResult{Message: err.Error()}
	}
	if err := validatePassword(password); err != nil {
		return registerResult{Message: err.Error()}
	}
	cli, err := newHTTPClient(proxyRaw, 20*time.Second)
	if err != nil {
		return registerResult{Message: err.Error(), RateLimited: true}
	}

	callOnce := func(doubleEncode bool) registerResult {
		enc := func(s string) string {
			v := rsaEncryptPassword(s)
			if doubleEncode {
				return url.QueryEscape(v)
			}
			return v
		}
		params := url.Values{
			"uname":       {username},
			"password":    {enc(password)},
			"repassword":  {enc(password)},
			"game_id":     {"349"},
			"packageName": {"com.global.dqvn.pch5"},
			"web_source":  {"platform"},
			"language":    {"vi-VN"},
			"timeZone":    {"+07:00"},
			"forward":     {""},
		}
		req, err := http.NewRequest("GET", "https://gpassport.slfuntap.com/web_register/register?"+params.Encode(), nil)
		if err != nil {
			return registerResult{Message: "lỗi tạo request: " + err.Error()}
		}
		req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/126.0.0.0 Safari/537.36")
		req.Header.Set("Referer", "https://gabres.slfuntap.com/platform/webPassport.html")

		resp, err := cli.Do(req)
		if err != nil {
			return registerResult{Message: "lỗi mạng: " + err.Error(), RateLimited: true}
		}
		defer resp.Body.Close()

		body, _ := io.ReadAll(io.LimitReader(resp.Body, 8192))
		if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusServiceUnavailable {
			return registerResult{
				Message:     fmt.Sprintf("Bị giới hạn tốc độ / chặn IP tạm thời (HTTP %d)", resp.StatusCode),
				RateLimited: true,
			}
		}
		if resp.StatusCode != http.StatusOK {
			return registerResult{Message: fmt.Sprintf("HTTP %d: %s", resp.StatusCode, snipBody(body))}
		}

		var tok string
		for _, c := range resp.Cookies() {
			if c.Name == "X_Passport_Token" && strings.TrimSpace(c.Value) != "" {
				tok = c.Value
			}
		}

		// Response may be pure JSON or JSONP if callback was ever added; strip wrapper if needed.
		raw := strings.TrimSpace(string(body))
		if idx := strings.IndexByte(raw, '{'); idx > 0 && strings.HasSuffix(raw, ")") {
			raw = strings.TrimSuffix(raw[idx:], ")")
		}
		var parsed struct {
			Result any    `json:"result"`
			Code   any    `json:"code"`
			Msg    string `json:"msg"`
		}
		if json.Unmarshal([]byte(raw), &parsed) == nil {
			if fmt.Sprint(parsed.Result) == "1" || tok != "" {
				msg := strings.TrimSpace(parsed.Msg)
				if msg == "" {
					msg = "Tạo tài khoản thành công"
				}
				return registerResult{Success: true, Token: tok, Message: msg}
			}
			msg := strings.TrimSpace(parsed.Msg)
			if msg == "" {
				msg = snipBody(body)
			}
			low := strings.ToLower(msg)
			rl := strings.Contains(low, "too many") || strings.Contains(low, "frequent") || strings.Contains(low, "limit") || strings.Contains(low, "quá nhiều")
			return registerResult{Message: msg, RateLimited: rl}
		}
		if tok != "" {
			return registerResult{Success: true, Token: tok, Message: "Tạo tài khoản thành công"}
		}
		return registerResult{Message: "Phản hồi lạ: " + snipBody(body)}
	}

	// Same encoding as LoginGPassport (1x QueryEscape + params.Encode = 2x on wire) first;
	// if server returns a password-decrypt/format error (not duplicate account or rate limit), try doubleEncode.
	res := callOnce(false)
	if res.Success || res.RateLimited {
		return res
	}
	low := strings.ToLower(res.Message)
	if strings.Contains(low, "exist") || strings.Contains(low, "tồn tại") || strings.Contains(low, "already") {
		return res
	}
	res2 := callOnce(true)
	if res2.Success {
		return res2
	}
	return res
}
