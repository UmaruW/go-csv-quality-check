package main

import (
	"bytes"
	"encoding/json"
	"reflect"
	"testing"
)

func TestNormalisePhone(t *testing.T) {
	cases := []struct {
		in   string
		want string
		ok   bool
	}{
		{"0772123456", "+256772123456", true},
		{"+256 772 123 456", "+256772123456", true},
		{"(0701) 000-002", "+256701000002", true},
		{"07123", "", false},
		{"0414123456", "", false},
	}
	for _, c := range cases {
		got, ok := normalisePhone(c.in)
		if got != c.want || ok != c.ok {
			t.Errorf("normalisePhone(%q) = %q,%v; want %q,%v", c.in, got, ok, c.want, c.ok)
		}
	}
}

func baseOptions() options {
	return options{File: "t.csv", Required: []string{"first_name", "last_name"},
		Key: []string{"first_name", "last_name", "date_of_birth"}, PhoneCol: "phone",
		DateCol: "date_of_birth", DateLayout: "2006-01-02", MinComplete: 95}
}

func TestAnalyseFindsProblems(t *testing.T) {
	header := []string{"\ufefffirst_name", "last_name", "date_of_birth", "phone"} // BOM on first header
	rows := [][]string{
		{"Grace", "Namuli", "2012-03-14", "0772123456"},
		{" grace", "NAMULI", "2012-03-14", "+256772123456"}, // duplicate of row 2
		{"Esther", "", "2013-05-09", "07123"},               // missing last name, bad phone
		{"Peter", "Okello", "14/02/2011", ""},               // bad date
	}
	rep, err := analyse(header, rows, baseOptions())
	if err != nil {
		t.Fatal(err)
	}
	if rep.Rows != 4 {
		t.Errorf("rows = %d", rep.Rows)
	}
	if got := rep.Completeness["last_name"]; got != 75 {
		t.Errorf("last_name completeness = %v, want 75", got)
	}
	if want := []dupGroup{{Key: "grace|namuli|2012-03-14", Rows: []int{2, 3}}}; !reflect.DeepEqual(rep.DuplicateGroups, want) {
		t.Errorf("duplicates = %+v", rep.DuplicateGroups)
	}
	if !reflect.DeepEqual(rep.InvalidPhones, []int{4}) {
		t.Errorf("invalid phones = %v", rep.InvalidPhones)
	}
	if !reflect.DeepEqual(rep.InvalidDates, []int{5}) {
		t.Errorf("invalid dates = %v", rep.InvalidDates)
	}
	if len(rep.Failures) != 2 { // completeness + duplicates (invalid values only fail under -strict)
		t.Errorf("failures = %v", rep.Failures)
	}
}

func TestStrictAddsInvalidValueFailures(t *testing.T) {
	o := baseOptions()
	o.Strict = true
	o.MaxDupes = 99
	o.MinComplete = 0
	rep, _ := analyse([]string{"first_name", "last_name", "date_of_birth", "phone"},
		[][]string{{"A", "B", "bad-date", "123"}}, o)
	if len(rep.Failures) != 2 {
		t.Errorf("failures = %v", rep.Failures)
	}
}

func TestMissingColumnIsAnError(t *testing.T) {
	if _, err := analyse([]string{"first_name"}, nil, baseOptions()); err == nil {
		t.Error("expected an error for a missing column")
	}
}

func TestRunExitCodesAndJSON(t *testing.T) {
	args := []string{"-file", "testdata/sample.csv", "-required", "first_name,last_name,community",
		"-key", "first_name,last_name,date_of_birth", "-phone", "phone", "-date", "date_of_birth"}

	var out, errb bytes.Buffer
	if code := run(args, &out, &errb); code != exitFailed {
		t.Errorf("sample file exit = %d, want %d\n%s", code, exitFailed, out.String())
	}

	out.Reset()
	if code := run(append(args, "-json"), &out, &errb); code != exitFailed {
		t.Errorf("json exit = %d", code)
	}
	var rep Report
	if err := json.Unmarshal(out.Bytes(), &rep); err != nil {
		t.Fatalf("output is not valid JSON: %v", err)
	}
	if rep.Rows != 5 || len(rep.DuplicateGroups) != 1 {
		t.Errorf("unexpected report: %+v", rep)
	}

	if code := run([]string{"-file", "does-not-exist.csv"}, &out, &errb); code != exitBadInput {
		t.Errorf("missing file exit = %d, want %d", code, exitBadInput)
	}
	if code := run([]string{}, &out, &errb); code != exitBadInput {
		t.Errorf("no args exit = %d, want %d", code, exitBadInput)
	}

	// A permissive run passes.
	ok := []string{"-file", "testdata/sample.csv", "-required", "first_name", "-min-complete", "50"}
	if code := run(ok, &out, &errb); code != exitOK {
		t.Errorf("permissive run exit = %d, want %d", code, exitOK)
	}
}
