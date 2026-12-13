package bom

import (
	"strings"
	"testing"

	"github.com/xuri/excelize/v2"
	"golang.org/x/text/encoding/simplifiedchinese"
)

func makeXLSX(t *testing.T, rows [][]any) []byte {
	t.Helper()
	f := excelize.NewFile()
	defer f.Close()
	for i, row := range rows {
		cell, err := excelize.CoordinatesToCellName(1, i+1)
		if err != nil {
			t.Fatal(err)
		}
		if err := f.SetSheetRow("Sheet1", cell, &row); err != nil {
			t.Fatal(err)
		}
	}
	buf, err := f.WriteToBuffer()
	if err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestParseXLSXHeaderAfterThirdColumnAndSummary(t *testing.T) {
	data := makeXLSX(t, [][]any{
		{"LCSC BOM", "", "", "", "", "", ""},
		{"Supplier Name", "", "", "Name", "Designator", "Footprint", "Quantity"},
		{"Acme", "", "", "10k", "R1,R2", "0603", ""},
		{"", "", "", "Total", "", "", ""},
		{"Acme", "", "", "1uF", "C1", "C0603", "2"},
	})
	rows, err := Parse("bom.xlsx", data)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if len(rows) != 2 {
		t.Fatalf("got %d rows, want 2: %+v", len(rows), rows)
	}
	if rows[0].Name != "10k" || rows[0].Qty != 2 || rows[0].Designator != "R1,R2" || rows[0].Footprint != "0603" {
		t.Errorf("unexpected first row: %+v", rows[0])
	}
	if rows[1].Name != "1uF" || rows[1].Qty != 2 {
		t.Errorf("unexpected second row: %+v", rows[1])
	}
}

func TestParseCSVUTF8AvoidsSupplierNameAndSummary(t *testing.T) {
	csv := "\uFEFFNo,Supplier Name,Name,Designator,Footprint,Quantity\n" +
		"1,Acme,10k,\"R1,R2\",0603,3\n" +
		"2,,Total,,,\n" +
		"3,Acme,1uF,C1,C0603,2\n"
	rows, err := Parse("bom.csv", []byte(csv))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if len(rows) != 2 {
		t.Fatalf("got %d rows, want 2: %+v", len(rows), rows)
	}
	if rows[0].Name != "10k" || rows[0].Qty != 3 {
		t.Errorf("Supplier Name leaked into name or qty: %+v", rows[0])
	}
	if rows[1].Name != "1uF" {
		t.Errorf("unexpected row: %+v", rows[1])
	}
}

func TestParseCSVGBK(t *testing.T) {
	text := "位号,封装,数量,元件名称\nR1,R0603,4,10k\n"
	encoded, err := simplifiedchinese.GBK.NewEncoder().Bytes([]byte(text))
	if err != nil {
		t.Fatal(err)
	}
	rows, err := Parse("bom.csv", encoded)
	if err != nil {
		t.Fatalf("Parse GBK: %v", err)
	}
	if len(rows) != 1 {
		t.Fatalf("got %d rows, want 1", len(rows))
	}
	got := rows[0]
	if got.Name != "10k" || got.Designator != "R1" || got.Footprint != "R0603" || got.Qty != 4 {
		t.Fatalf("unexpected GBK row: %+v", got)
	}
}

func TestParseCSVInfersQuantityFromDesignators(t *testing.T) {
	csv := "Name,Designator,Quantity\n10k,\"R1,R2,R3\",\n"
	rows, err := Parse("bom.csv", []byte(csv))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if len(rows) != 1 || rows[0].Qty != 3 {
		t.Fatalf("expected inferred qty 3, got %+v", rows)
	}
}

func TestParseRejectsXLS(t *testing.T) {
	_, err := Parse("legacy.xls", []byte("not really xls"))
	if err == nil {
		t.Fatal("expected .xls rejection")
	}
	if !strings.Contains(err.Error(), ".xlsx") || !strings.Contains(err.Error(), ".csv") {
		t.Fatalf("unclear .xls error: %v", err)
	}
}

func TestParseMissingHeader(t *testing.T) {
	if _, err := Parse("bom.csv", []byte("a,b,c\n1,2,3\n")); err == nil {
		t.Fatal("expected missing header error")
	}
}
