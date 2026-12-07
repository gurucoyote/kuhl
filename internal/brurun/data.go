package brurun

import (
	"encoding/csv"
	"fmt"
	"io"
	"os"
	"strings"
)

// readCSV turns a data file into one map per row. The first line names the
// columns; every following line is a run. Values are strings, because that is
// what a variable is.
func readCSV(path string) ([]map[string]string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	defer f.Close()

	r := csv.NewReader(f)
	r.TrimLeadingSpace = true
	header, err := r.Read()
	if err != nil {
		return nil, fmt.Errorf("%s: reading the header line: %w", path, err)
	}
	if len(header) == 0 {
		return nil, fmt.Errorf("%s: the first line names no columns", path)
	}
	names := make([]string, len(header))
	for i, h := range header {
		names[i] = strings.TrimSpace(strings.TrimPrefix(h, "\ufeff"))
		if names[i] == "" {
			return nil, fmt.Errorf("%s: column %d has no name", path, i+1)
		}
	}

	var rows []map[string]string
	for line := 2; ; line++ {
		rec, err := r.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("%s:%d: %w", path, line, err)
		}
		if len(rec) != len(names) {
			return nil, fmt.Errorf("%s:%d: %d values for %d columns", path, line, len(rec), len(names))
		}
		row := make(map[string]string, len(names))
		for i, v := range rec {
			row[names[i]] = v
		}
		rows = append(rows, row)
	}
	if len(rows) == 0 {
		return nil, fmt.Errorf("%s: no data rows", path)
	}
	return rows, nil
}
