package diag

import (
	"regexp"
	"strings"
	"testing"
)

func TestForms(t *testing.T) {
	d := Diagnostic{Code: "E107", File: "src/plan.beak", Pos: Pos{Off: 40, Line: 3, Col: 5}, Msg: "expected ->, got =", Expected: "->", Got: "="}
	if got, want := d.Text(), "E107 src/plan.beak:3:5 expected ->, got ="; got != want {
		t.Errorf("text: %q", got)
	}
	if got, want := d.JSON(), `{"code":"E107","file":"src/plan.beak","at":"3:5","msg":"expected ->, got =","expected":"->","got":"="}`; got != want {
		t.Errorf("json: %s", got)
	}
	d.ID = "1k"
	if !strings.Contains(d.JSON(), `"at":"#1k"`) {
		t.Errorf("an id goes in at: %s", d.JSON())
	}
}

func TestListCapAndDedupe(t *testing.T) {
	var l List
	l.Errorf("E107", Pos{Off: 1, Line: 1, Col: 2}, "a")
	l.Errorf("E107", Pos{Off: 1, Line: 1, Col: 2}, "same place")
	if len(l.Items) != 1 {
		t.Errorf("second error at one position kept")
	}
	for i := 2; i < 100; i++ {
		l.Errorf("E107", Pos{Off: i, Line: 1, Col: i + 1}, "x")
	}
	if l.Errors() != MaxErrors || !l.Truncated {
		t.Errorf("cap: %d errors, truncated %v", l.Errors(), l.Truncated)
	}
}

func TestCodes(t *testing.T) {
	code := regexp.MustCompile(`^[EW][0-9]{3}$`)
	for _, in := range All() {
		if !code.MatchString(in.Code) || in.Title == "" || in.Checked == "" {
			t.Errorf("bad entry %+v", in)
		}
		if (in.Checked == "M1a" || in.Checked == "M1b" || in.Checked == "M2a") && in.Explain == "" {
			t.Errorf("%s is checked but has no explanation", in.Code)
		}
		if in.Checked == "M2a" && (in.Wrong == "" || in.Right == "") {
			t.Errorf("%s is checked but has no wrong and right example", in.Code)
		}
	}
}
