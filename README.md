# csvqc: a data-quality checker for CSV exports

A small command-line tool that checks a CSV export (for example from Salesforce, Excel or a survey tool) for the problems that most often break reporting: missing values, likely duplicate records, and malformed phone numbers and dates. It exits with a non-zero code when a threshold is breached, so it can run in a scheduled job or before a monthly report is built.

It is a **portfolio sample with synthetic data**, written with the Go standard library only (no dependencies).

## Example

```text
$ csvqc -file testdata/sample.csv -required first_name,last_name,community \
        -key first_name,last_name,date_of_birth -phone phone -date date_of_birth

File: testdata/sample.csv
Records: 5

Completeness of required columns
  community   80.0%
  first_name  100.0%
  last_name   80.0%

Duplicate groups: 1
  grace|namuli|2012-03-14  -> rows [2 3]
Invalid phone rows: [5]
Invalid date rows: [6]

Result: FAIL
  - last_name is 80.0% complete (minimum 95.0%)
  - community is 80.0% complete (minimum 95.0%)
  - 1 duplicate groups found (maximum 0)
```

Row numbers match a spreadsheet: the header is row 1 and the first record is row 2, so the output points straight at the cell to fix.

## Options

| Flag | Meaning | Default |
|---|---|---|
| `-file` | CSV file to check (required) | |
| `-required` | Columns that must be filled | none |
| `-key` | Columns that together identify a person (duplicate check, case and spacing ignored) | none |
| `-phone` | Column of phone numbers to validate (Ugandan mobile formats, normalised to `+2567XXXXXXXX`) | none |
| `-date`, `-date-layout` | Column of dates to validate and the [Go layout](https://pkg.go.dev/time#pkg-constants) | `2006-01-02` |
| `-min-complete` | Minimum percent filled per required column | 95 |
| `-max-duplicates` | Maximum duplicate groups allowed | 0 |
| `-strict` | Also fail on invalid phones or dates | off |
| `-json` | Machine-readable report | off |

Exit codes: `0` pass, `1` data-quality threshold breached, `2` usage error or unreadable file.

## Build, test, run

```bash
go test ./...
go build -o csvqc .
./csvqc -file testdata/sample.csv -required first_name,last_name -key first_name,last_name,date_of_birth
```

Requires Go 1.22 or later.

## Design notes

- All logic sits in `analyse()` and `run()`, separate from `main()`, so the tests exercise exit codes and output without launching a process.
- The reader tolerates ragged rows, stray quotes and a byte-order mark on the first header, all common in spreadsheet exports.
- A missing column stops the run with a clear message instead of silently reporting 100%.

## Testing status

`go vet` and `go test` pass on Go 1.22, covering phone normalisation, completeness, duplicates, invalid values, strict mode, missing columns, JSON output and exit codes.

## Licence

MIT. See `LICENSE`.
