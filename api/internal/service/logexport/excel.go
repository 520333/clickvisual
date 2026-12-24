package logexport

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"unicode/utf16"

	"github.com/xuri/excelize/v2"
)

const (
	excelSheet = "logs"
	// Excel's limit, in UTF-16 units
	excelMaxCell = 32767
	// more columns than anyone reads; the raw log column still has everything
	excelMaxColumns = 300
	// Excel keeps 15 digits, longer numbers are written as text
	excelMaxDigits = 15

	truncatedMark = "...[truncated]"
)

func renderExcel(records []record) ([]byte, error) {
	rows := make([]map[string]interface{}, 0, len(records))
	for _, r := range records {
		row := make(map[string]interface{}, len(r.row)+len(r.fields))
		for k, v := range r.fields {
			if !isEmpty(v) {
				row[k] = v
			}
		}
		for k, v := range r.row {
			row[k] = v
		}
		if r.rawField != defaultRawField {
			// one raw log column, whatever the library calls it
			delete(row, r.rawField)
		}
		if r.raw != "" {
			row[defaultRawField] = r.raw
		}
		rows = append(rows, row)
	}
	columns := excelColumns(rows)

	f := excelize.NewFile()
	defer func() { _ = f.Close() }()
	if err := f.SetSheetName("Sheet1", excelSheet); err != nil {
		return nil, err
	}
	sw, err := f.NewStreamWriter(excelSheet)
	if err != nil {
		return nil, err
	}
	bold, err := f.NewStyle(&excelize.Style{Font: &excelize.Font{Bold: true}})
	if err != nil {
		return nil, err
	}
	for i, name := range columns {
		if err = sw.SetColWidth(i+1, i+1, columnWidth(name)); err != nil {
			return nil, err
		}
	}
	if err = sw.SetPanes(&excelize.Panes{Freeze: true, YSplit: 1, TopLeftCell: "A2", ActivePane: "bottomLeft"}); err != nil {
		return nil, err
	}
	header := make([]interface{}, len(columns))
	for i, name := range columns {
		header[i] = excelize.Cell{StyleID: bold, Value: name}
	}
	if err = sw.SetRow("A1", header); err != nil {
		return nil, err
	}
	for i, row := range rows {
		cells := make([]interface{}, len(columns))
		for j, name := range columns {
			if v, ok := row[name]; ok {
				cells[j] = excelCell(v)
			}
		}
		if err = sw.SetRow("A"+strconv.Itoa(i+2), cells); err != nil {
			return nil, fmt.Errorf("row %d: %w", i+1, err)
		}
	}
	if err = sw.Flush(); err != nil {
		return nil, err
	}
	buf, err := f.WriteToBuffer()
	if err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// excelColumns puts what people read first on the left and the raw log last
func excelColumns(rows []map[string]interface{}) []string {
	all := make(map[string]interface{})
	for _, row := range rows {
		for k := range row {
			all[k] = nil
		}
	}
	_, hasRaw := all[defaultRawField]
	delete(all, defaultRawField)
	if _, ok := all["_time_nanosecond_"]; ok {
		delete(all, "_time_second_")
	}
	columns := make([]string, 0, len(all)+1)
	for _, group := range [][]string{rowTimeFields, timeFields, levelFields, messageFields, stackFields, loggerFields, threadFields, traceFields} {
		for _, name := range group {
			if _, ok := all[name]; ok {
				columns = append(columns, name)
				delete(all, name)
			}
		}
	}
	columns = append(columns, sortedKeys(all)...)
	if len(columns) > excelMaxColumns {
		columns = columns[:excelMaxColumns]
	}
	if hasRaw {
		columns = append(columns, defaultRawField)
	}
	return columns
}

func columnWidth(name string) float64 {
	switch {
	case contains(messageFields, name) || contains(stackFields, name) || name == defaultRawField:
		return 60
	case contains(rowTimeFields, name) || contains(timeFields, name):
		return 24
	}
	return 18
}

// excelCell keeps short numbers as numbers and everything else as text, so that ids are not rounded
func excelCell(v interface{}) interface{} {
	s := text(v)
	switch v.(type) {
	case json.Number, int, int8, int16, int32, int64, uint, uint8, uint16, uint32, uint64, float32, float64:
		if len(s) <= excelMaxDigits && !strings.ContainsAny(s, "eE") {
			if n, err := strconv.ParseFloat(s, 64); err == nil {
				return n
			}
		}
	}
	units := utf16.Encode([]rune(s))
	if len(units) <= excelMaxCell {
		return s
	}
	return strings.TrimRight(string(utf16.Decode(units[:excelMaxCell-len(truncatedMark)-1])), "\uFFFD") + truncatedMark
}
