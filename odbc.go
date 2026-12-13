package main

// odbc.go - plan C: TallyPrime ka ODBC server. Yahan koi XML envelope nahi
// jaata, sirf SELECT. Windows par System.Data.Odbc (.NET Framework) se chalta
// hai, isliye koi driver ya package hamare saath nahi aata.

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// ODBC_DEFAULT_DSN: TallyPrime khud jo DSN register karta hai (64-bit Tally).
const ODBC_DEFAULT_DSN = "TallyODBC64_9000"

// ODBC queries: pehle wahi jo Tally ke apne docs me hai ($Name From Ledger),
// phir voucher wale. Ek waqt me ek, har jawab log me.
var ODBC_QUERIES = []string{
	`SELECT $Name FROM ODBCTables`,
	`SELECT $Name FROM Ledger`,
	`SELECT $VoucherNumber FROM Voucher`,
	`SELECT $Date, $VoucherTypeName, $VoucherNumber, $PartyLedgerName, $Amount FROM Voucher`,
	`SELECT $VoucherNumber, $LedgerName, $Amount FROM VoucherLedger`,
}

const odbcListScript = `param()
$k = 'HKLM:\SOFTWARE\ODBC\ODBC.INI'
if (Test-Path $k) { (Get-ChildItem $k | Select-Object -ExpandProperty PSChildName) -join "` + "`n" + `" }
`

const odbcQueryScript = `param([string]$Dsn, [string]$Query)
$ErrorActionPreference = 'Stop'
try {
  $c = New-Object System.Data.Odbc.OdbcConnection("DSN=$Dsn")
  $c.Open()
  $cmd = $c.CreateCommand()
  $cmd.CommandText = $Query
  $cmd.CommandTimeout = 20
  $r = $cmd.ExecuteReader()
  $cols = @()
  for ($i = 0; $i -lt $r.FieldCount; $i++) { $cols += $r.GetName($i) }
  $rows = @()
  $n = 0
  while ($r.Read() -and $n -lt 300) {
    $o = [ordered]@{}
    for ($i = 0; $i -lt $r.FieldCount; $i++) { $o[$cols[$i]] = [string]$r.GetValue($i) }
    $rows += $o
    $n++
  }
  $r.Close(); $c.Close()
  @{ ok = $true; columns = $cols; rows = $rows; count = $rows.Count } | ConvertTo-Json -Depth 4 -Compress
} catch {
  @{ ok = $false; error = $_.Exception.Message } | ConvertTo-Json -Depth 3 -Compress
}
`

type odbcResult struct {
	OK      bool                     `json:"ok"`
	Error   string                   `json:"error"`
	Columns []string                 `json:"columns"`
	Rows    []map[string]interface{} `json:"rows"`
	Count   int                      `json:"count"`
}

func odbcFake() string { return os.Getenv("HISAB_ODBC_FAKE") }

// runPS: PowerShell script file bana kar chalao (koi shell quoting nahi).
func runPS(script string, args ...string) (string, error) {
	dir := filepath.Join(BASE_DIR, PRIVATE_DIR)
	os.MkdirAll(dir, 0755)
	f := filepath.Join(dir, "odbc-query.ps1")
	if err := os.WriteFile(f, []byte(script), 0644); err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	a := append([]string{"-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-File", f}, args...)
	cmd := exec.CommandContext(ctx, "powershell", a...)
	hideWindow(cmd)
	out, err := cmd.CombinedOutput()
	if err != nil && len(out) == 0 && runtime.GOOS == "windows" {
		// Kuch PCs par "powershell" PATH me nahi hota; poora rasta try karo.
		full := filepath.Join(os.Getenv("SystemRoot"), "System32", "WindowsPowerShell", "v1.0", "powershell.exe")
		if _, statErr := os.Stat(full); statErr == nil {
			cmd2 := exec.CommandContext(ctx, full, a...)
			hideWindow(cmd2)
			out, err = cmd2.CombinedOutput()
		}
	}
	return strings.TrimSpace(string(out)), err
}

func odbcDSNs() []string {
	if fake := odbcFake(); fake != "" {
		var f struct {
			DSNs []string `json:"dsns"`
		}
		if b, err := os.ReadFile(fake); err == nil {
			if json.Unmarshal(b, &f) == nil {
				return f.DSNs
			}
		}
		return []string{ODBC_DEFAULT_DSN}
	}
	out, _ := runPS(odbcListScript)
	var dsn []string
	for _, l := range strings.Split(out, "\n") {
		l = strings.TrimSpace(l)
		if l != "" && strings.Contains(strings.ToLower(l), "tally") {
			dsn = append(dsn, l)
		}
	}
	return dsn
}

func odbcRun(dsn, q string) odbcResult {
	var res odbcResult
	if fake := odbcFake(); fake != "" {
		var f struct {
			Answers map[string]odbcResult `json:"answers"`
		}
		b, err := os.ReadFile(fake)
		if err != nil {
			res.Error = "fake file: " + err.Error()
			return res
		}
		if json.Unmarshal(b, &f) != nil {
			res.Error = "fake file is not JSON"
			return res
		}
		for k, v := range f.Answers {
			if strings.EqualFold(strings.TrimSpace(k), strings.TrimSpace(q)) {
				return v
			}
		}
		res.Error = "no fake answer for this query"
		return res
	}
	out, err := runPS(odbcQueryScript, "-Dsn", dsn, "-Query", q)
	if err != nil && out == "" {
		res.Error = err.Error()
		return res
	}
	if i := strings.Index(out, "{"); i > 0 {
		out = out[i:]
	}
	if json.Unmarshal([]byte(out), &res) != nil {
		res.Error = "PowerShell said: " + firstChars(strings.Join(strings.Fields(out), " "), 160)
	}
	return res
}

// odbcProbe: DSN dhoondo, phir har query ek-ek karke chalao. Har line me
// query aur uska seedha jawab, taaki ek screenshot poora sach de.
func odbcProbe() []string {
	var lines []string
	if runtime.GOOS != "windows" && odbcFake() == "" {
		return []string{"ODBC test runs only on Windows (this build is not running on Windows)."}
	}
	dsns := odbcDSNs()
	if len(dsns) == 0 {
		lines = append(lines, "ODBC driver: not on this PC. Not needed: Munshiji talks to Tally directly on port 9000.")
		return lines
	}
	lines = append(lines, "ODBC DSN found: "+strings.Join(dsns, ", "))
	dsn := dsns[0]
	for _, q := range ODBC_QUERIES {
		r := odbcRun(dsn, q)
		if r.Error != "" {
			lines = append(lines, fmt.Sprintf("query: %s | answer: error - %s", q, firstChars(strings.Join(strings.Fields(r.Error), " "), 120)))
			continue
		}
		if strings.Contains(q, "ODBCTables") {
			var names []string
			for _, row := range r.Rows {
				for _, v := range row {
					names = append(names, fmt.Sprint(v))
					break
				}
			}
			lines = append(lines, fmt.Sprintf("query: %s | answer: %d tables - %s", q, r.Count, firstChars(strings.Join(names, ", "), 150)))
			continue
		}
		sample := ""
		if len(r.Rows) > 0 {
			b, _ := json.Marshal(r.Rows[0])
			sample = " | first row: " + firstChars(string(b), 60)
		}
		lines = append(lines, fmt.Sprintf("query: %s | answer: %d rows%s", q, r.Count, sample))
	}
	return lines
}
