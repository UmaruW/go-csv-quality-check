// csvqc checks a CSV export (for example a Salesforce or Excel list) for the problems that
// usually break reporting: missing values, likely duplicates, and malformed phones and dates.
// It exits non-zero when a threshold is breached, so it can run in a scheduled job.
package main

import (
	"encoding/csv"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"regexp"
	"sort"
	"strings"
	"text/tabwriter"
	"time"
)

// Exit codes.
const (
	exitOK       = 0
	exitFailed   = 1 // data-quality thresholds breached
	exitBadInput = 2 // usage error or unreadable file
)

type options struct {
	File        string
	Required    []string
	Key         []string
	PhoneCol    string
	DateCol     string
	DateLayout  string
	MinComplete float64
	MaxDupes    int
	Strict      bool
	JSON        bool
}

type dupGroup struct {
	Key  string `json:"key"`
	Rows []int  `json:"rows"`
}

// Report rows are numbered as in a spreadsheet: the header is row 1, the first record row 2.
type Report struct {
	File            string             `json:"file"`
	Rows            int                `json:"rows"`
	Completeness    map[string]float64 `json:"completeness_percent"`
	DuplicateGroups []dupGroup         `json:"duplicate_groups"`
	InvalidPhones   []int              `json:"invalid_phone_rows"`
	InvalidDates    []int              `json:"invalid_date_rows"`
	Failures        []string           `json:"failures"`
}

var phoneRe = regexp.MustCompile(`^(?:\+?256|0)?(7\d{8})$`)

// normalisePhone returns +2567XXXXXXXX for a plausible Ugandan mobile number.
func normalisePhone(raw string) (string, bool) {
	cleaned := strings.NewReplacer(" ", "", "-", "", "(", "", ")", "", ".", "").Replace(raw)
	m := phoneRe.FindStringSubmatch(cleaned)
	if m == nil {
		return "", false
	}
	return "+256" + m[1], true
}

func normaliseText(s string) string {
	return strings.ToLower(strings.Join(strings.Fields(s), " "))
}

func splitList(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func columnIndex(header []string) map[string]int {
	idx := make(map[string]int, len(header))
	for i, h := range header {
		idx[strings.TrimSpace(strings.TrimPrefix(h, "\ufeff"))] = i // strip a BOM if present
	}
	return idx
}

func cell(rec []string, i int) string {
	if i < len(rec) {
		return strings.TrimSpace(rec[i])
	}
	return ""
}

// analyse is separate from I/O so it can be tested directly. records excludes the header.
func analyse(header []string, records [][]string, o options) (Report, error) {
	idx := columnIndex(header)
	for _, col := range append(append(append([]string{}, o.Required...), o.Key...), o.PhoneCol, o.DateCol) {
		if col == "" {
			continue
		}
		if _, ok := idx[col]; !ok {
			return Report{}, fmt.Errorf("column %q not found in header", col)
		}
	}

	rep := Report{File: o.File, Rows: len(records), Completeness: map[string]float64{},
		DuplicateGroups: []dupGroup{}, InvalidPhones: []int{}, InvalidDates: []int{}, Failures: []string{}}

	for _, col := range o.Required {
		filled := 0
		for _, rec := range records {
			if cell(rec, idx[col]) != "" {
				filled++
			}
		}
		pct := 100.0
		if len(records) > 0 {
			pct = float64(filled) * 100 / float64(len(records))
		}
		rep.Completeness[col] = pct
		if pct < o.MinComplete {
			rep.Failures = append(rep.Failures,
				fmt.Sprintf("%s is %.1f%% complete (minimum %.1f%%)", col, pct, o.MinComplete))
		}
	}

	groups := map[string][]int{}
	var order []string
	for i, rec := range records {
		parts := make([]string, len(o.Key))
		nonEmpty := false
		for j, col := range o.Key {
			parts[j] = normaliseText(cell(rec, idx[col]))
			nonEmpty = nonEmpty || parts[j] != ""
		}
		if len(o.Key) == 0 || !nonEmpty {
			continue
		}
		k := strings.Join(parts, "|")
		if _, seen := groups[k]; !seen {
			order = append(order, k)
		}
		groups[k] = append(groups[k], i+2)
	}
	for _, k := range order {
		if len(groups[k]) > 1 {
			rep.DuplicateGroups = append(rep.DuplicateGroups, dupGroup{Key: k, Rows: groups[k]})
		}
	}
	if len(rep.DuplicateGroups) > o.MaxDupes {
		rep.Failures = append(rep.Failures,
			fmt.Sprintf("%d duplicate groups found (maximum %d)", len(rep.DuplicateGroups), o.MaxDupes))
	}

	for i, rec := range records {
		if o.PhoneCol != "" {
			if v := cell(rec, idx[o.PhoneCol]); v != "" {
				if _, ok := normalisePhone(v); !ok {
					rep.InvalidPhones = append(rep.InvalidPhones, i+2)
				}
			}
		}
		if o.DateCol != "" {
			if v := cell(rec, idx[o.DateCol]); v != "" {
				if _, err := time.Parse(o.DateLayout, v); err != nil {
					rep.InvalidDates = append(rep.InvalidDates, i+2)
				}
			}
		}
	}
	if o.Strict {
		if n := len(rep.InvalidPhones); n > 0 {
			rep.Failures = append(rep.Failures, fmt.Sprintf("%d rows with an invalid phone number", n))
		}
		if n := len(rep.InvalidDates); n > 0 {
			rep.Failures = append(rep.Failures, fmt.Sprintf("%d rows with an invalid date", n))
		}
	}
	return rep, nil
}

func printText(w io.Writer, r Report) {
	fmt.Fprintf(w, "File: %s\nRecords: %d\n\nCompleteness of required columns\n", r.File, r.Rows)
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	cols := make([]string, 0, len(r.Completeness))
	for c := range r.Completeness {
		cols = append(cols, c)
	}
	sort.Strings(cols)
	for _, c := range cols {
		fmt.Fprintf(tw, "  %s\t%.1f%%\n", c, r.Completeness[c])
	}
	tw.Flush()
	fmt.Fprintf(w, "\nDuplicate groups: %d\n", len(r.DuplicateGroups))
	for _, g := range r.DuplicateGroups {
		fmt.Fprintf(w, "  %s  -> rows %v\n", g.Key, g.Rows)
	}
	fmt.Fprintf(w, "Invalid phone rows: %v\nInvalid date rows: %v\n", r.InvalidPhones, r.InvalidDates)
	if len(r.Failures) == 0 {
		fmt.Fprintln(w, "\nResult: PASS")
		return
	}
	fmt.Fprintln(w, "\nResult: FAIL")
	for _, f := range r.Failures {
		fmt.Fprintf(w, "  - %s\n", f)
	}
}

// run holds all the logic so tests can call it without starting a process.
func run(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("csvqc", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var o options
	var required, key string
	fs.StringVar(&o.File, "file", "", "path to the CSV file (required)")
	fs.StringVar(&required, "required", "", "comma-separated columns that must be filled")
	fs.StringVar(&key, "key", "", "comma-separated columns that together identify a person (duplicate check)")
	fs.StringVar(&o.PhoneCol, "phone", "", "column holding phone numbers to validate")
	fs.StringVar(&o.DateCol, "date", "", "column holding dates to validate")
	fs.StringVar(&o.DateLayout, "date-layout", "2006-01-02", "Go date layout used to parse the date column")
	fs.Float64Var(&o.MinComplete, "min-complete", 95, "minimum percent filled for each required column")
	fs.IntVar(&o.MaxDupes, "max-duplicates", 0, "maximum number of duplicate groups allowed")
	fs.BoolVar(&o.Strict, "strict", false, "also fail when invalid phones or dates are found")
	fs.BoolVar(&o.JSON, "json", false, "print the report as JSON")
	if err := fs.Parse(args); err != nil {
		return exitBadInput
	}
	if o.File == "" {
		fmt.Fprintln(stderr, "error: -file is required")
		fs.Usage()
		return exitBadInput
	}
	o.Required, o.Key = splitList(required), splitList(key)

	f, err := os.Open(o.File)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return exitBadInput
	}
	defer f.Close()

	rd := csv.NewReader(f)
	rd.FieldsPerRecord = -1 // tolerate ragged rows; missing cells count as empty
	rd.LazyQuotes = true
	all, err := rd.ReadAll()
	if err != nil || len(all) == 0 {
		fmt.Fprintf(stderr, "error: could not read CSV (%v)\n", err)
		return exitBadInput
	}

	rep, err := analyse(all[0], all[1:], o)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return exitBadInput
	}
	if o.JSON {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(rep)
	} else {
		printText(stdout, rep)
	}
	if len(rep.Failures) > 0 {
		return exitFailed
	}
	return exitOK
}

func main() { os.Exit(run(os.Args[1:], os.Stdout, os.Stderr)) }
