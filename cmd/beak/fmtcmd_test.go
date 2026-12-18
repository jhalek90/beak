package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// project makes a temporary Beak project with one source file and returns its paths.
func project(t *testing.T, src string) (dir, file, sidecar string) {
	t.Helper()
	dir = t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "beak.toml"), []byte("[project]\nname = \"shop\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "src"), 0o755); err != nil {
		t.Fatal(err)
	}
	file = filepath.Join(dir, "src", "shop.beak")
	if err := os.WriteFile(file, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir, file, filepath.Join(dir, ".beak", "ids", "src", "shop.beak.ids")
}

const shop = `module shop
  intent "Synthetic module for the CLI tests"

fn total(qs : List<Int>) -> Int
  intent "Sum"
  let n = qs |> sum
  n
`

func readFile(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return strings.ReplaceAll(string(b), "\r\n", "\n")
}

// TestFmtShowSync walks the whole flow: fmt rewrites and creates the sidecar, show --ids prints
// the edit view, a hand edit makes the ids stale, sync re-attaches them.
func TestFmtShowSync(t *testing.T) {
	_, file, sidecar := project(t, shop)

	if code, _, errOut := runBeak("fmt", "--check", file); code != exitProblems {
		t.Fatalf("fmt --check on a non-canonical file: exit %d (%s)", code, errOut)
	}
	if code, out, _ := runBeak("fmt", "--stdout", file); code != exitOK || !strings.Contains(out, "fn total(qs:List<Int>)->Int\n") {
		t.Fatalf("fmt --stdout: exit %d\n%s", code, out)
	}
	if readFile(t, file) != shop {
		t.Fatal("fmt --stdout wrote the file")
	}
	if code, _, errOut := runBeak("fmt", file); code != exitOK {
		t.Fatalf("fmt: exit %d (%s)", code, errOut)
	}
	text := readFile(t, file)
	if !strings.Contains(text, "  let n=qs|>sum\n") {
		t.Fatalf("not formatted:\n%s", text)
	}
	first := readFile(t, sidecar)
	if !strings.HasPrefix(first, "beak-ids 1\nsum ") {
		t.Fatalf("sidecar:\n%s", first)
	}
	if code, _, _ := runBeak("check", file); code != exitOK {
		t.Errorf("check after fmt: exit %d", code)
	}

	code, view, _ := runBeak("show", "--ids", file)
	if code != exitOK || !strings.HasPrefix(view, "-- src/shop.beak sum ") || !strings.Contains(view, "  let n=qs|>sum #5\n") {
		t.Fatalf("show --ids: exit %d\n%s", code, view)
	}
	if code, out, _ := runBeak("show", file, "--node", "#3"); code != exitOK || !strings.HasSuffix(out, "fn total(qs:List<Int>)->Int #3\n  intent \"Sum\" #4\n  let n=qs|>sum #5\n  n #6\n") {
		t.Errorf("show --node: exit %d\n%s", code, out)
	}
	if code, out, _ := runBeak("show", file, "--node", "zz"); code != exitUsage || !strings.HasPrefix(out, "E502 ") {
		t.Errorf("unknown id: exit %d %s", code, out)
	}

	// a hand edit: a new statement before the let, and the last line changed
	edited := strings.Replace(text, "  let n=qs|>sum\n  n\n", "  let m=len(qs)\n  let n=qs|>sum\n  n+m\n", 1)
	if err := os.WriteFile(file, []byte(edited), 0o644); err != nil {
		t.Fatal(err)
	}
	if code, out, _ := runBeak("show", "--ids", file); code != exitProblems || !strings.HasPrefix(out, "E501 ") {
		t.Fatalf("stale ids: exit %d %s", code, out)
	}
	if code, out, _ := runBeak("check", "--json", file); code != exitProblems || !strings.Contains(out, `"code":"E501"`) {
		t.Errorf("check with stale ids: exit %d %s", code, out)
	}
	code, out, _ := runBeak("sync", "--json", file)
	if code != exitOK {
		t.Fatalf("sync: exit %d %s", code, out)
	}
	var rep struct {
		Unchanged  int
		Reattached []struct{ ID, How string }
		New        []struct{ ID, Kind, Name string }
		Lost       []struct{ ID string }
	}
	if err := json.Unmarshal([]byte(out), &rep); err != nil {
		t.Fatalf("sync --json: %v\n%s", err, out)
	}
	if len(rep.New) != 1 || rep.New[0].ID != "7" || rep.New[0].Name != "m" || len(rep.Lost) != 0 {
		t.Errorf("sync report: %s", out)
	}
	if code, view, _ = runBeak("show", "--ids", file); code != exitOK || !strings.Contains(view, "  let m=len(qs) #7\n  let n=qs|>sum #5\n  n+m #6\n") {
		t.Errorf("show --ids after sync: exit %d\n%s", code, view)
	}

	// a second sync changes nothing, byte for byte
	before := readFile(t, sidecar)
	if code, out, _ := runBeak("sync", file); code != exitOK || !strings.Contains(out, "0 re-attached, 0 new, 0 lost") {
		t.Errorf("second sync: exit %d %s", code, out)
	}
	if readFile(t, sidecar) != before {
		t.Error("second sync changed the sidecar")
	}

	// deleting a statement retires its id with W508
	if err := os.WriteFile(file, []byte(strings.Replace(edited, "  let m=len(qs)\n", "", 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	if code, out, _ := runBeak("fmt", file); code != exitOK || !strings.Contains(out, "W508 src/shop.beak:1:1 #7 ") {
		t.Errorf("fmt after a deletion: exit %d %s", code, out)
	}
}

func TestSidecarCorrupt(t *testing.T) {
	_, file, sidecar := project(t, shop)
	if code, _, _ := runBeak("show", "--ids", file); code != exitProblems {
		t.Errorf("show --ids without a sidecar: exit %d", code)
	}
	if code, out, _ := runBeak("check", file); code != exitOK || !strings.HasPrefix(out, "W509 ") {
		t.Errorf("check without a sidecar: exit %d %s", code, out)
	}
	if code, _, _ := runBeak("sync", file); code != exitOK {
		t.Fatal("sync failed")
	}
	if code, out, _ := runBeak("check", file); code != exitOK || out != "" {
		t.Errorf("check after sync: exit %d %q", code, out)
	}
	if err := os.WriteFile(file, []byte(readFile(t, file)+"\nfn g()\n  intent \"y\"\n  1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if code, out, _ := runBeak("check", file); code != exitProblems || !strings.HasPrefix(out, "E501 ") {
		t.Errorf("check with a stale sidecar: exit %d %s", code, out)
	}
	if code, _, _ := runBeak("sync", file); code != exitOK {
		t.Fatal("second sync failed")
	}
	if err := os.WriteFile(sidecar, []byte("beak-ids 1\nsum nothex\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if code, out, _ := runBeak("sync", file); code != exitProblems || !strings.HasPrefix(out, "E505 ") {
		t.Errorf("sync with a corrupt sidecar: exit %d %s", code, out)
	}
}

func TestFmtSyntaxError(t *testing.T) {
	_, file, _ := project(t, "module shop\n  intent \"x\"\n\nfn f(\n")
	if code, out, _ := runBeak("fmt", file); code != exitProblems || !strings.HasPrefix(out, "E1") {
		t.Errorf("fmt on a broken file: exit %d %s", code, out)
	}
}

// TestEdit applies a batch from standard input, then checks that a second batch with the old
// checksum is rejected with exit 3 and writes nothing.
func TestEdit(t *testing.T) {
	dir, file, _ := project(t, shop)
	if code, _, _ := runBeak("fmt", file); code != exitOK {
		t.Fatal("fmt failed")
	}
	t.Chdir(dir)
	_, view, _ := runBeak("show", "--ids", "src/shop.beak")
	sum := strings.Fields(strings.SplitN(view, "\n", 2)[0])[3]
	batch := `{"file":"src/shop.beak","sum":"` + sum + `","ops":[{"op":"insert_after","id":"5","text":"let m=n*2"},{"op":"replace","id":"6","text":"m"}]}`
	var out, errOut strings.Builder
	if code := editCmd(nil, &out, &errOut, strings.NewReader(batch)); code != exitOK {
		t.Fatalf("edit: exit %d %s %s", code, out.String(), errOut.String())
	}
	var reply struct {
		File   string
		Sum    string
		NewIDs map[string][]string `json:"new_ids"`
		Lost   []string
	}
	if err := json.Unmarshal([]byte(out.String()), &reply); err != nil || reply.Sum == sum || len(reply.NewIDs["0"]) != 1 || reply.NewIDs["0"][0] != "7" {
		t.Fatalf("reply %s (%v)", out.String(), err)
	}
	if code, view, _ := runBeak("show", "--ids", "src/shop.beak"); code != exitOK || !strings.Contains(view, "  let n=qs|>sum #5\n  let m=n*2 #7\n  m #6\n") {
		t.Errorf("after edit: exit %d\n%s", code, view)
	}
	before := readFile(t, file)
	out.Reset()
	if code := editCmd(nil, &out, &errOut, strings.NewReader(batch)); code != exitRejected || !strings.Contains(out.String(), `"code":"E501"`) {
		t.Errorf("stale batch: exit %d %s", code, out.String())
	}
	if readFile(t, file) != before {
		t.Error("a rejected batch changed the file")
	}
	if code := editCmd(nil, &out, &errOut, strings.NewReader(`{"file":"src/shop.beak"}`)); code != exitUsage {
		t.Errorf("malformed batch: exit %d", code)
	}
}
