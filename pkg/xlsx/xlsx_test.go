package xlsx

import (
	"archive/zip"
	"bytes"
	"io"
	"strings"
	"testing"
)

func TestBuildProducesValidZipWithValues(t *testing.T) {
	b, err := Build("Valid", []string{"Email", "Password"}, [][]string{
		{"bob@acme.com", "P@ss<1>"},
		{"alice@acme.com", "x&y"},
	})
	if err != nil {
		t.Fatal(err)
	}
	zr, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if err != nil {
		t.Fatalf("not a valid zip: %v", err)
	}
	need := map[string]bool{
		"[Content_Types].xml": false, "xl/workbook.xml": false, "xl/worksheets/sheet1.xml": false,
	}
	var sheet string
	for _, f := range zr.File {
		if _, ok := need[f.Name]; ok {
			need[f.Name] = true
		}
		if f.Name == "xl/worksheets/sheet1.xml" {
			rc, _ := f.Open()
			data, _ := io.ReadAll(rc)
			rc.Close()
			sheet = string(data)
		}
	}
	for name, ok := range need {
		if !ok {
			t.Fatalf("missing part %s", name)
		}
	}
	if !strings.Contains(sheet, "bob@acme.com") || !strings.Contains(sheet, "alice@acme.com") {
		t.Fatalf("values missing from sheet")
	}
	// Special chars are XML-escaped.
	if !strings.Contains(sheet, "P@ss&lt;1&gt;") || !strings.Contains(sheet, "x&amp;y") {
		t.Fatalf("values not escaped: %s", sheet)
	}
}

func TestColName(t *testing.T) {
	cases := map[int]string{0: "A", 25: "Z", 26: "AA", 27: "AB", 51: "AZ", 52: "BA"}
	for i, want := range cases {
		if got := colName(i); got != want {
			t.Fatalf("colName(%d)=%s want %s", i, got, want)
		}
	}
}
