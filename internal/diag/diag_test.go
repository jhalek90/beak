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
		// beak explain covers every code: an explanation and a wrong and a right example
		if in.Explain == "" || in.Wrong == "" || in.Right == "" {
			t.Errorf("%s has no explanation or no wrong and right example", in.Code)
		}
	}
}

func TestPhase(t *testing.T) {
	for code, want := range map[string]int{"E107": 0, "E202": 0, "E402": 0, "E301": 1, "W305": 1,
		"E401": 2, "E404": 2, "E215": 3, "E219": 3, "E801": 0} {
		if got := Phase(code); got != want {
			t.Errorf("Phase(%s)=%d, want %d", code, got, want)
		}
	}
	l := List{}
	l.Add(Diagnostic{Code: "E401", Pos: Pos{Off: 1}})
	l.Add(Diagnostic{Code: "E301", Pos: Pos{Off: 5}})
	l.Add(Diagnostic{Code: "E202", Pos: Pos{Off: 9}})
	l.Sort()
	if l.Items[0].Code != "E202" || l.Items[1].Code != "E301" || l.Items[2].Code != "E401" {
		t.Errorf("order by phase: %v", l.Items)
	}
}
