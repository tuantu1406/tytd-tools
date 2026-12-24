package tytd_go

import (
	"archive/zip"
	"bytes"
	"encoding/csv"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// LevelerImportRow is one parsed account row from Excel (.xlsx), CSV, or Google Sheet.
type LevelerImportRow struct {
	Group    string
	Username string
	Password string
	ServerID int
	NickName string
	UnionID  int64
	Proxy    string
}

// ParseLevelerXLSX parses a standard Excel .xlsx workbook in pure Go (no external deps).
// Each worksheet becomes a Group named after the sheet tab (unless a Group column overrides it).
func ParseLevelerXLSX(data []byte) ([]LevelerImportRow, error) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, fmt.Errorf("không mở được file Excel (.xlsx): %w", err)
	}
	files := map[string]*zip.File{}
	for _, f := range zr.File {
		files[strings.TrimPrefix(strings.ToLower(f.Name), "/")] = f
	}
	readEntry := func(name string) ([]byte, error) {
		f, ok := files[strings.ToLower(name)]
		if !ok {
			return nil, fmt.Errorf("thiếu %s", name)
		}
		rc, err := f.Open()
		if err != nil {
			return nil, err
		}
		defer rc.Close()
		return io.ReadAll(rc)
	}

	// 1. Shared strings table (optional)
	var shared []string
	if raw, err := readEntry("xl/sharedstrings.xml"); err == nil {
		shared = parseXLSXSharedStrings(raw)
	}

	// 2. Workbook sheet names & relationship targets
	sheetNames := map[string]string{} // relID -> name
	var orderedRelIDs []string
	if raw, err := readEntry("xl/workbook.xml"); err == nil {
		var wb struct {
			Sheets []struct {
				Name string `xml:"name,attr"`
				RID  string `xml:"id,attr"`
			} `xml:"sheets>sheet"`
		}
		// Parse manually for r:id namespace resilience
		dec := xml.NewDecoder(bytes.NewReader(raw))
		for {
			tok, err := dec.Token()
			if err != nil {
				break
			}
			se, ok := tok.(xml.StartElement)
			if !ok || se.Name.Local != "sheet" {
				continue
			}
			var nm, rid string
			for _, a := range se.Attr {
				switch a.Name.Local {
				case "name":
					nm = a.Value
				case "id":
					rid = a.Value
				}
			}
			if rid != "" {
				sheetNames[rid] = nm
				orderedRelIDs = append(orderedRelIDs, rid)
			}
		}
		_ = wb
	}

	relTargets := map[string]string{} // relID -> xl/worksheets/sheet1.xml
	if raw, err := readEntry("xl/_rels/workbook.xml.rels"); err == nil {
		dec := xml.NewDecoder(bytes.NewReader(raw))
		for {
			tok, err := dec.Token()
			if err != nil {
				break
			}
			se, ok := tok.(xml.StartElement)
			if !ok || se.Name.Local != "Relationship" {
				continue
			}
			var id, target string
			for _, a := range se.Attr {
				switch a.Name.Local {
				case "Id":
					id = a.Value
				case "Target":
					target = a.Value
				}
			}
			if id != "" && target != "" {
				t := strings.TrimPrefix(target, "/")
				if !strings.HasPrefix(strings.ToLower(t), "xl/") {
					t = "xl/" + t
				}
				relTargets[id] = t
			}
		}
	}

	type sheetJob struct {
		name string
		path string
	}
	var jobs []sheetJob
	for _, rid := range orderedRelIDs {
		if path, ok := relTargets[rid]; ok {
			jobs = append(jobs, sheetJob{name: sheetNames[rid], path: path})
		}
	}
	// Fallback: scan xl/worksheets/sheet*.xml directly
	if len(jobs) == 0 {
		for k := range files {
			if strings.HasPrefix(k, "xl/worksheets/sheet") && strings.HasSuffix(k, ".xml") {
				jobs = append(jobs, sheetJob{name: "Nhóm 1", path: k})
			}
		}
	}

	var all []LevelerImportRow
	for _, job := range jobs {
		raw, err := readEntry(job.path)
		if err != nil {
			continue
		}
		grid := parseXLSXSheetRows(raw, shared)
		rows := parseLevelerTable(grid, job.name)
		all = append(all, rows...)
	}
	if len(all) == 0 {
		return nil, fmt.Errorf("không tìm thấy dòng tài khoản hợp lệ trong file Excel")
	}
	return all, nil
}

func parseXLSXSharedStrings(raw []byte) []string {
	dec := xml.NewDecoder(bytes.NewReader(raw))
	var out []string
	var inSI, inT bool
	var buf strings.Builder
	for {
		tok, err := dec.Token()
		if err != nil {
			break
		}
		switch t := tok.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "si":
				inSI = true
				buf.Reset()
			case "t":
				if inSI {
					inT = true
				}
			}
		case xml.CharData:
			if inSI && inT {
				buf.Write(t)
			}
		case xml.EndElement:
			switch t.Name.Local {
			case "t":
				inT = false
			case "si":
				out = append(out, buf.String())
				inSI = false
			}
		}
	}
	return out
}

func xlsxColIndex(ref string) int {
	col := 0
	for i := 0; i < len(ref); i++ {
		c := ref[i]
		if c >= 'A' && c <= 'Z' {
			col = col*26 + int(c-'A'+1)
		} else if c >= 'a' && c <= 'z' {
			col = col*26 + int(c-'a'+1)
		} else {
			break
		}
	}
	if col > 0 {
		return col - 1
	}
	return -1
}

func parseXLSXSheetRows(raw []byte, shared []string) [][]string {
	dec := xml.NewDecoder(bytes.NewReader(raw))
	var rows [][]string
	var curRow []string
	var inCell, inV, inT bool
	var cellType, cellRef string
	var valBuf strings.Builder

	for {
		tok, err := dec.Token()
		if err != nil {
			break
		}
		switch t := tok.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "row":
				curRow = nil
			case "c":
				inCell = true
				cellType = ""
				cellRef = ""
				valBuf.Reset()
				for _, a := range t.Attr {
					switch a.Name.Local {
					case "t":
						cellType = a.Value
					case "r":
						cellRef = a.Value
					}
				}
			case "v":
				if inCell {
					inV = true
				}
			case "t":
				if inCell && cellType == "inlineStr" {
					inT = true
				}
			}
		case xml.CharData:
			if inCell && (inV || inT) {
				valBuf.Write(t)
			}
		case xml.EndElement:
			switch t.Name.Local {
			case "v":
				inV = false
			case "t":
				inT = false
			case "c":
				if inCell {
					val := valBuf.String()
					if cellType == "s" {
						if idx, err := strconv.Atoi(strings.TrimSpace(val)); err == nil && idx >= 0 && idx < len(shared) {
							val = shared[idx]
						}
					}
					idx := xlsxColIndex(cellRef)
					if idx < 0 {
						idx = len(curRow)
					}
					for len(curRow) <= idx {
						curRow = append(curRow, "")
					}
					curRow[idx] = strings.TrimSpace(val)
					inCell = false
				}
			case "row":
				if len(curRow) > 0 {
					rows = append(rows, curRow)
				}
			}
		}
	}
	return rows
}

// ParseLevelerCSV parses CSV / TSV / pipe-delimited text into LevelerImportRow list.
func ParseLevelerCSV(data []byte, defaultGroup string) ([]LevelerImportRow, error) {
	// Strip UTF-8 BOM if present
	data = bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF})
	text := strings.TrimSpace(string(data))
	if text == "" {
		return nil, fmt.Errorf("dữ liệu rỗng")
	}
	// Auto-detect delimiter from first non-empty line
	firstLine := text
	if idx := strings.IndexAny(text, "\r\n"); idx >= 0 {
		firstLine = text[:idx]
	}
	sep := ','
	switch {
	case strings.Count(firstLine, "\t") >= 2:
		sep = '\t'
	case strings.Count(firstLine, "|") >= 2:
		sep = '|'
	case strings.Count(firstLine, ";") >= 2 && strings.Count(firstLine, ",") == 0:
		sep = ';'
	}
	r := csv.NewReader(strings.NewReader(text))
	r.Comma = sep
	r.FieldsPerRecord = -1
	r.LazyQuotes = true
	records, err := r.ReadAll()
	if err != nil {
		return nil, fmt.Errorf("lỗi đọc CSV: %w", err)
	}
	rows := parseLevelerTable(records, defaultGroup)
	if len(rows) == 0 {
		return nil, fmt.Errorf("không tìm thấy dòng tài khoản hợp lệ (cần ít nhất Tài khoản, Mật khẩu, SV)")
	}
	return rows, nil
}

// GoogleSheetExportURL converts a Google Sheets share/edit URL into a direct CSV export URL.
func GoogleSheetExportURL(rawURL string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || u.Host == "" {
		return "", fmt.Errorf("link Google Sheet không hợp lệ")
	}
	re := regexp.MustCompile(`/spreadsheets/d/([a-zA-Z0-9-_]+)`)
	m := re.FindStringSubmatch(u.Path)
	if len(m) < 2 {
		return "", fmt.Errorf("không tìm thấy ID bảng tính trong link Google Sheet")
	}
	sheetID := m[1]
	gid := u.Query().Get("gid")
	if gid == "" && strings.Contains(u.Fragment, "gid=") {
		for _, p := range strings.Split(u.Fragment, "&") {
			if strings.HasPrefix(p, "gid=") {
				gid = strings.TrimPrefix(p, "gid=")
			}
		}
	}
	out := "https://docs.google.com/spreadsheets/d/" + sheetID + "/export?format=csv"
	if gid != "" {
		out += "&gid=" + url.QueryEscape(gid)
	}
	return out, nil
}

// FetchLevelerGoogleSheet downloads a public/link-shared Google Sheet as CSV and parses accounts.
func FetchLevelerGoogleSheet(sheetURL, defaultGroup string) ([]LevelerImportRow, error) {
	exportURL, err := GoogleSheetExportURL(sheetURL)
	if err != nil {
		return nil, err
	}
	cli := &http.Client{Timeout: 20 * time.Second}
	resp, err := cli.Get(exportURL)
	if err != nil {
		return nil, fmt.Errorf("không tải được Google Sheet: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("Google Sheet trả mã %d (hãy bật chia sẻ 'Bất kỳ ai có đường liên kết đều có thể xem')", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 10<<20))
	if err != nil {
		return nil, err
	}
	if bytes.Contains(bytes.ToLower(body[:min(len(body), 512)]), []byte("<html")) {
		return nil, fmt.Errorf("Google Sheet đang ở chế độ riêng tư — hãy bật 'Bất kỳ ai có liên kết đều xem được'")
	}
	if defaultGroup == "" {
		defaultGroup = "Google Sheet"
	}
	return ParseLevelerCSV(body, defaultGroup)
}

func normalizeColName(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	s = strings.NewReplacer(
		"à", "a", "á", "a", "ả", "a", "ã", "a", "ạ", "a",
		"ă", "a", "ằ", "a", "ắ", "a", "ẳ", "a", "ẵ", "a", "ặ", "a",
		"â", "a", "ầ", "a", "ấ", "a", "ẩ", "a", "ẫ", "a", "ậ", "a",
		"è", "e", "é", "e", "ẻ", "e", "ẽ", "e", "ẹ", "e",
		"ê", "e", "ề", "e", "ế", "e", "ể", "e", "ễ", "e", "ệ", "e",
		"ì", "i", "í", "i", "ỉ", "i", "ĩ", "i", "ị", "i",
		"ò", "o", "ó", "o", "ỏ", "o", "õ", "o", "ọ", "o",
		"ô", "o", "ồ", "o", "ố", "o", "ổ", "o", "ỗ", "o", "ộ", "o",
		"ơ", "o", "ờ", "o", "ớ", "o", "ở", "o", "ỡ", "o", "ợ", "o",
		"ù", "u", "ú", "u", "ủ", "u", "ũ", "u", "ụ", "u",
		"ư", "u", "ừ", "u", "ứ", "u", "ử", "u", "ữ", "u", "ự", "u",
		"ỳ", "y", "ý", "y", "ỷ", "y", "ỹ", "y", "ỵ", "y",
		"đ", "d", "_", " ", "-", " ",
	).Replace(s)
	return strings.Join(strings.Fields(s), " ")
}

func parseLevelerTable(grid [][]string, defaultGroup string) []LevelerImportRow {
	if defaultGroup == "" {
		defaultGroup = "Nhóm 1"
	}
	if len(grid) == 0 {
		return nil
	}
	// Detect header row (within first 3 rows)
	colUser, colPass, colSV, colGroup, colNick, colUnion, colProxy := -1, -1, -1, -1, -1, -1, -1
	startRow := 0
	for r := 0; r < len(grid) && r < 3; r++ {
		u, p, sv, g, n, un, px := -1, -1, -1, -1, -1, -1, -1
		for c, raw := range grid[r] {
			h := normalizeColName(raw)
			switch {
			case h == "tai khoan" || h == "tk" || h == "user" || h == "username" || h == "account" || h == "acc" || h == "id":
				if u < 0 {
					u = c
				}
			case h == "mat khau" || h == "mk" || h == "pass" || h == "password":
				if p < 0 {
					p = c
				}
			case h == "sv" || h == "server" || h == "serverid" || h == "server id" || h == "may chu":
				if sv < 0 {
					sv = c
				}
			case h == "nhom" || h == "group" || h == "sheet" || h == "team":
				if g < 0 {
					g = c
				}
			case h == "ten moi" || h == "ten" || h == "nhan vat" || h == "nickname" || h == "name":
				if n < 0 {
					n = c
				}
			case h == "bang" || h == "union" || h == "unionid" || h == "union id" || h == "id bang":
				if un < 0 {
					un = c
				}
			case h == "proxy" || h == "ip" || h == "socks5":
				if px < 0 {
					px = c
				}
			}
		}
		if u >= 0 && p >= 0 {
			colUser, colPass, colSV, colGroup, colNick, colUnion, colProxy = u, p, sv, g, n, un, px
			startRow = r + 1
			break
		}
	}
	// Positional fallback: col0=user, col1=pass, col2=sv [, col3=group/nick]
	if colUser < 0 {
		colUser, colPass, colSV = 0, 1, 2
	}

	cell := func(row []string, idx int) string {
		if idx < 0 || idx >= len(row) {
			return ""
		}
		return strings.TrimSpace(row[idx])
	}

	var out []LevelerImportRow
	for i := startRow; i < len(grid); i++ {
		row := grid[i]
		u := cell(row, colUser)
		p := cell(row, colPass)
		if u == "" || p == "" {
			continue
		}
		svStr := cell(row, colSV)
		sv := parseServerNum(svStr)
		if sv <= 0 {
			continue
		}
		grp := cell(row, colGroup)
		if grp == "" {
			grp = defaultGroup
		}
		unID, _ := strconv.ParseInt(cell(row, colUnion), 10, 64)
		out = append(out, LevelerImportRow{
			Group:    grp,
			Username: u,
			Password: p,
			ServerID: sv,
			NickName: cell(row, colNick),
			UnionID:  unID,
			Proxy:    cell(row, colProxy),
		})
	}
	return out
}

func parseServerNum(s string) int {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0
	}
	// Strip prefixes like "S109", "SV109", "Server 109"
	re := regexp.MustCompile(`\d+`)
	m := re.FindString(s)
	if m == "" {
		return 0
	}
	n, _ := strconv.Atoi(m)
	return n
}

// ExportLevelerCSV serializes accounts + live progress into a UTF-8 BOM CSV Excel opens directly.
func ExportLevelerCSV(accs []*LevelerAccount) []byte {
	var buf bytes.Buffer
	buf.Write([]byte{0xEF, 0xBB, 0xBF}) // UTF-8 BOM for Excel VN text
	w := csv.NewWriter(&buf)
	_ = w.Write([]string{
		"Nhóm", "Tài khoản", "Mật khẩu", "SV", "Proxy", "UID", "Nhân vật",
		"Cấp", "Tiên Thụ", "Ải", "Cảnh giới", "NV hiện tại", "Bang", "Tiên Ngọc", "Tiên Đào", "Trạng thái",
	})
	for _, a := range accs {
		_ = w.Write([]string{
			a.Group,
			a.Username,
			a.Password,
			strconv.Itoa(a.ServerID),
			a.Proxy,
			strconv.FormatUint(a.UID, 10),
			a.NickName,
			strconv.Itoa(a.Level),
			strconv.Itoa(a.DreamLv),
			strconv.Itoa(a.Stage),
			strconv.Itoa(a.RealmsID),
			strconv.Itoa(a.CurTaskID),
			a.UnionName,
			strconv.FormatInt(a.Gems, 10),
			strconv.FormatInt(a.Peaches, 10),
			a.Status,
		})
	}
	w.Flush()
	return buf.Bytes()
}
