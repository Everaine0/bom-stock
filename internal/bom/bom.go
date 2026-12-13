// Package bom parses LCSC/EDA BOM exports (xlsx and csv).
package bom

import (
	"bytes"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/xuri/excelize/v2"
	"golang.org/x/text/encoding/simplifiedchinese"
)

// Row is one parsed BOM line.
type Row struct {
	Name       string
	Designator string
	Footprint  string
	Qty        int
}

var headerCandidates = map[string][]string{
	"name":       {"name", "comment", "value", "元件名称", "器件名称", "名称", "元件", "型号"},
	"designator": {"designator", "位号", "编号", "reference", "refdes"},
	"footprint":  {"footprint", "封装", "焊盘", "package"},
	"quantity":   {"quantity", "数量", "qty", "用量", "个数"},
}

var nameRejectedWords = []string{"supplier", "manufacturer", "footprint", "lib", "file", "sheet", "vendor"}

var designatorSplitter = regexp.MustCompile(`[,，;；\s]+`)

// Parse parses BOM data. filename is used only to choose the parser.
func Parse(filename string, data []byte) ([]Row, error) {
	if len(data) == 0 {
		return nil, errors.New("BOM 文件为空")
	}
	ext := strings.ToLower(filepath.Ext(filename))
	switch ext {
	case ".xls":
		return nil, errors.New("不支持 .xls 格式，请另存为 .xlsx 或 .csv 后再上传")
	case ".csv":
		rows, err := parseCSV(data)
		if err != nil {
			return nil, err
		}
		return rowsFrom2D(rows)
	case ".xlsx", ".xlsm":
		rows, err := parseXLSX(data)
		if err != nil {
			return nil, err
		}
		return rowsFrom2D(rows)
	default:
		rows, err := parseXLSX(data)
		if err != nil {
			return nil, fmt.Errorf("无法识别文件格式（%s），请使用 .xlsx 或 .csv", ext)
		}
		return rowsFrom2D(rows)
	}
}

func parseXLSX(data []byte) ([][]string, error) {
	f, err := excelize.OpenReader(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("读取 xlsx 失败：%w", err)
	}
	defer f.Close()
	sheets := f.GetSheetList()
	if len(sheets) == 0 {
		return nil, errors.New("xlsx 中没有工作表")
	}
	rows, err := f.GetRows(sheets[0])
	if err != nil {
		return nil, fmt.Errorf("读取工作表失败：%w", err)
	}
	return rows, nil
}

func parseCSV(data []byte) ([][]string, error) {
	text, err := decodeText(data)
	if err != nil {
		return nil, err
	}
	r := csv.NewReader(strings.NewReader(text))
	r.FieldsPerRecord = -1
	r.LazyQuotes = true
	var rows [][]string
	for {
		rec, err := r.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("解析 CSV 失败：%w", err)
		}
		rows = append(rows, rec)
	}
	return rows, nil
}

func decodeText(data []byte) (string, error) {
	data = bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF})
	if utf8.Valid(data) {
		return string(data), nil
	}
	decoded, err := simplifiedchinese.GB18030.NewDecoder().Bytes(data)
	if err == nil {
		return string(decoded), nil
	}
	decoded, err = simplifiedchinese.GBK.NewDecoder().Bytes(data)
	if err == nil {
		return string(decoded), nil
	}
	return "", errors.New("无法解码 CSV，请使用 UTF-8 或 GBK 编码")
}

type headerResult struct {
	index map[string]int
	score int
}

func cellString(v string) string {
	return strings.TrimSpace(v)
}

func findColumn(headers []string, key string) (int, bool) {
	candidates := headerCandidates[key]
	exact := -1
	substring := -1
	for _, cand := range candidates {
		for i, h := range headers {
			if h != cand {
				continue
			}
			if key == "name" && isNameRejected(h) {
				continue
			}
			if exact < 0 {
				exact = i
			}
		}
		if exact >= 0 {
			return exact, true
		}
	}
	for _, cand := range candidates {
		for i, h := range headers {
			if !strings.Contains(h, cand) {
				continue
			}
			if key == "name" && isNameRejected(h) {
				continue
			}
			if substring < 0 {
				substring = i
			}
		}
		if substring >= 0 {
			return substring, false
		}
	}
	return -1, false
}

func isNameRejected(h string) bool {
	for _, word := range nameRejectedWords {
		if strings.Contains(h, word) {
			return true
		}
	}
	return false
}

func detectHeader(rows [][]string) (int, map[string]int) {
	limit := len(rows)
	if limit > 20 {
		limit = 20
	}
	bestRow := -1
	bestScore := 0
	var bestIndex map[string]int
	for i := 0; i < limit; i++ {
		headers := make([]string, len(rows[i]))
		for j, cell := range rows[i] {
			headers[j] = strings.ToLower(cellString(cell))
		}
		index := map[string]int{}
		score := 0
		for _, key := range []string{"name", "designator", "footprint", "quantity"} {
			idx, exact := findColumn(headers, key)
			if idx < 0 {
				continue
			}
			index[key] = idx
			switch key {
			case "name":
				score += 10
			default:
				score += 3
			}
			if exact {
				score++
			}
		}
		if _, ok := index["name"]; !ok {
			continue
		}
		if score > bestScore {
			bestScore = score
			bestRow = i
			bestIndex = index
		}
	}
	return bestRow, bestIndex
}

func containsAny(s string, needles ...string) bool {
	low := strings.ToLower(s)
	for _, n := range needles {
		if strings.Contains(low, strings.ToLower(n)) {
			return true
		}
	}
	return false
}

func isSummaryRow(name, designator, footprint string, cells []string) bool {
	if designator != "" || footprint != "" {
		return false
	}
	if containsAny(name, "total", "合计", "总计") {
		return true
	}
	for _, c := range cells {
		c = strings.TrimSpace(c)
		if c == "" {
			continue
		}
		if containsAny(c, "合计", "总计") || strings.EqualFold(c, "total") {
			return true
		}
	}
	return false
}

func inferQtyFromDesignators(designator string) int {
	parts := designatorSplitter.Split(strings.TrimSpace(designator), -1)
	n := 0
	for _, p := range parts {
		if strings.TrimSpace(p) != "" {
			n++
		}
	}
	return n
}

func rowsFrom2D(rows [][]string) ([]Row, error) {
	headerRow, index := detectHeader(rows)
	if headerRow < 0 {
		return nil, errors.New("未能识别出 BOM 表头（需要 Name/数量 等列）")
	}
	var out []Row
	for _, row := range rows[headerRow+1:] {
		get := func(key string) string {
			idx, ok := index[key]
			if !ok || idx >= len(row) {
				return ""
			}
			return cellString(row[idx])
		}
		name := get("name")
		designator := get("designator")
		footprint := get("footprint")
		qtyRaw := get("quantity")

		empty := true
		for _, c := range row {
			if strings.TrimSpace(c) != "" {
				empty = false
				break
			}
		}
		if empty || name == "" {
			continue
		}
		if isSummaryRow(name, designator, footprint, row) {
			continue
		}

		qty := 1
		if qtyRaw != "" {
			if f, err := strconv.ParseFloat(qtyRaw, 64); err == nil {
				qty = int(f)
			} else if n := inferQtyFromDesignators(designator); n > 0 {
				qty = n
			}
		} else if n := inferQtyFromDesignators(designator); n > 0 {
			qty = n
		}
		if qty < 1 {
			qty = 1
		}

		out = append(out, Row{Name: name, Designator: designator, Footprint: footprint, Qty: qty})
	}
	if len(out) == 0 {
		return nil, errors.New("BOM 中没有数据行")
	}
	return out, nil
}
