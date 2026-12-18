package golang

import (
	"fmt"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/jhalek90/beak/internal/emit"
	"github.com/jhalek90/beak/internal/ir"
)

// program holds what every module's generator needs: the definitions of all modules and the Go
// names chosen for them.
type program struct {
	p       *ir.Program
	modPath string
	cfg     emit.Config
	mods    map[string]*ir.Module
	types   map[string]*ir.TypeDef // "module.Name"
	funcs   map[string]*ir.Func    // "module.name"
	names   map[string]*modNames
}

// modNames are the Go names of one module's definitions.
type modNames struct {
	pkg    string
	fn     map[string]string            // Beak function -> exported Go name
	ty     map[string]string            // Beak type -> Go type name
	cs     map[string]map[string]string // enum -> case -> Go struct name
	fields map[string]map[string]string // record (or enum.case) -> Beak field -> Go field
	marker map[string]string            // enum -> marker method name
}

// goKeywords are Go keywords and predeclared names a Beak local or package may not use as is.
var goKeywords = map[string]bool{}

func init() {
	for _, k := range strings.Fields(`break case chan const continue default defer else fallthrough for func go goto if
		import interface map package range return select struct switch type var
		any append bool byte cap clear close complex complex128 complex64 copy delete error false float32
		float64 imag int int16 int32 int64 int8 iota len make max min new nil panic print println real
		recover rune string true uint uint16 uint32 uint64 uint8 uintptr comparable
		rt big math strings os testing main init beakrt`) {
		goKeywords[k] = true
	}
}

// local gives the Go name of a Beak local: the name itself, with "_" appended when it is a Go
// keyword or a name the generated code uses.
func local(n string) string {
	if goKeywords[n] {
		return n + "_"
	}
	return n
}

// camel turns snake_case into exported CamelCase (store_all -> StoreAll).
func camel(s string) string {
	var b strings.Builder
	up := true
	for _, r := range s {
		if r == '_' {
			up = true
			continue
		}
		if up && r >= 'a' && r <= 'z' {
			r -= 'a' - 'A'
		}
		up = false
		b.WriteRune(r)
	}
	if b.Len() == 0 {
		return "X"
	}
	return b.String()
}

func quote(s string) string { return strconv.Quote(s) }

func newProgram(p *ir.Program, modPath string, cfg emit.Config) *program {
	g := &program{p: p, modPath: modPath, cfg: cfg, mods: map[string]*ir.Module{}, types: map[string]*ir.TypeDef{},
		funcs: map[string]*ir.Func{}, names: map[string]*modNames{}}
	pkgs := map[string]bool{}
	for _, m := range p.Modules {
		g.mods[m.Name] = m
		n := &modNames{fn: map[string]string{}, ty: map[string]string{}, cs: map[string]map[string]string{},
			fields: map[string]map[string]string{}, marker: map[string]string{}}
		pkg := strings.ToLower(m.Name)
		if goKeywords[pkg] || pkg == "cmd" {
			pkg += "_m"
		}
		for pkgs[pkg] {
			pkg += "_"
		}
		pkgs[pkg] = true
		n.pkg = pkg
		taken := map[string]bool{"BeakFile": true, "Tests": true, "Funcs": true}
		for _, t := range m.Types {
			g.types[m.Name+"."+t.Name] = t
			n.ty[t.Name] = t.Name
			taken[t.Name] = true
		}
		for _, t := range m.Types {
			taken["Type"+t.Name] = true
		}
		for _, t := range m.Types {
			if !t.Enum {
				n.fields[t.Name] = fieldNames(t.Fields)
				continue
			}
			n.cs[t.Name] = map[string]string{}
			n.marker[t.Name] = "is" + t.Name
			for _, c := range t.Cases {
				cn := c.Name
				if taken[cn] {
					cn = t.Name + c.Name
				}
				for taken[cn] {
					cn += "_"
				}
				taken[cn] = true
				n.cs[t.Name][c.Name] = cn
				n.fields[t.Name+"."+c.Name] = fieldNames(c.Fields)
			}
		}
		for _, f := range m.Funcs {
			g.funcs[m.Name+"."+f.Name] = f
			fn := camel(f.Name)
			for taken[fn] {
				fn += "_"
			}
			taken[fn] = true
			n.fn[f.Name] = fn
		}
		g.names[m.Name] = n
	}
	return g
}

func fieldNames(fs []*ir.Field) map[string]string {
	out := map[string]string{}
	taken := map[string]bool{"BeakName": true, "BeakCase": true}
	for _, f := range fs {
		n := camel(f.Name)
		for taken[n] {
			n += "_"
		}
		taken[n] = true
		out[f.Name] = n
	}
	return out
}

// modGen generates one module.
type modGen struct {
	g       *program
	m       *ir.Module
	n       *modNames
	imports map[string]bool // import paths used
	descs   []string        // package-level descriptor declarations
	descIdx map[string]string
	tests   []testEntry
	file    string
	marks   []string // source-map markers: Beak location by marker number
}

type testEntry struct {
	spec bool
	name string
	fn   string
}

func (g *program) module(m *ir.Module) (src, test []byte, err error) {
	mg := &modGen{g: g, m: m, n: g.names[m.Name], imports: map[string]bool{}, descIdx: map[string]string{},
		file: filepath.Base(filepath.ToSlash(m.File))}
	defer func() {
		if r := recover(); r != nil {
			if e, ok := r.(emitError); ok {
				err = e
				return
			}
			panic(r)
		}
	}()
	body := mg.run()
	var b strings.Builder
	b.WriteString(header(g.cfg, mg.file))
	doc := "Package " + mg.n.pkg + " is the Beak module " + m.Name + " (" + mg.file + ")"
	if m.Intent != "" {
		doc += ": " + m.Intent
	}
	b.WriteString(comment(doc+".", ""))
	b.WriteString("package " + mg.n.pkg + "\n\n")
	b.WriteString(mg.importBlock())
	b.WriteString(body)
	src, err = gofmt(mg.n.pkg+".go", b.String())
	if err != nil {
		return nil, nil, err
	}
	src, err = mg.sourceMap(src)
	if err != nil {
		return nil, nil, err
	}
	if len(mg.tests) > 0 {
		test, err = gofmt(mg.n.pkg+"_test.go", mg.testFile())
		if err != nil {
			return nil, nil, err
		}
	}
	return src, test, nil
}

var markRe = regexp.MustCompile(`[ \t]*//@@([0-9]+)`)

// sourceMap removes the statement markers from formatted source and appends the line table
// (rt.SourceMap) that locates runtime traps: Go line -> Beak "line:col #id".
func (mg *modGen) sourceMap(src []byte) ([]byte, error) {
	lines := strings.Split(string(src), "\n")
	var table []string
	for i, l := range lines {
		m := markRe.FindStringSubmatch(l)
		if m == nil {
			continue
		}
		k, _ := strconv.Atoi(m[1])
		table = append(table, strconv.Itoa(i+1)+"="+mg.marks[k])
		lines[i] = markRe.ReplaceAllString(l, "")
	}
	out := strings.Join(lines, "\n")
	if len(table) > 0 {
		out += "\n// The source map: Go line -> Beak location, for traps raised inside the runtime.\n"
		out += "var _ = rt.SourceMap(" + quote(mg.n.pkg+"/"+mg.n.pkg+".go") + ", " + quote(mg.file) + ", " + quote(strings.Join(table, ";")) + ")\n"
	}
	return gofmt(mg.n.pkg+".go", out)
}

type emitError struct{ msg string }

func (e emitError) Error() string { return e.msg }

func fail(format string, args ...any) { panic(emitError{fmt.Sprintf(format, args...)}) }

func (mg *modGen) importBlock() string {
	var std, own []string
	for p := range mg.imports {
		if strings.Contains(p, "/") && strings.HasPrefix(p, mg.g.modPath+"/") {
			own = append(own, p)
		} else {
			std = append(std, p)
		}
	}
	sort.Strings(std)
	sort.Strings(own)
	var b strings.Builder
	b.WriteString("import (\n")
	for _, p := range std {
		b.WriteString("\t" + quote(p) + "\n")
	}
	if len(std) > 0 && len(own) > 0 {
		b.WriteString("\n")
	}
	for _, p := range own {
		if strings.HasSuffix(p, "/"+RuntimeDir) {
			b.WriteString("\trt " + quote(p) + "\n")
		} else {
			b.WriteString("\t" + quote(p) + "\n")
		}
	}
	b.WriteString(")\n\n")
	if len(std)+len(own) == 0 {
		return ""
	}
	return b.String()
}

// rt marks the runtime package as used and gives its qualifier.
func (mg *modGen) rt() string {
	mg.imports[mg.g.modPath+"/"+RuntimeDir] = true
	return "rt."
}

func (mg *modGen) use(path string) { mg.imports[path] = true }

// comment renders text as // lines of at most about 100 columns, indented by ind.
func comment(text, ind string) string {
	var b strings.Builder
	line := ""
	for _, w := range strings.Fields(text) {
		if line != "" && len(line)+1+len(w) > 96 {
			b.WriteString(ind + "// " + line + "\n")
			line = ""
		}
		if line != "" {
			line += " "
		}
		line += w
	}
	if line != "" {
		b.WriteString(ind + "// " + line + "\n")
	}
	return b.String()
}

// where is a definition's source reference for comments: "#id" or "file:line".
func (mg *modGen) where(src ir.Src) string {
	if src.ID != "" {
		return "#" + src.ID
	}
	line, _, _ := strings.Cut(src.Pos, ":")
	return mg.file + ":" + line
}

// at is a node's location for trap messages: "#id", or "file:line:col" without a sidecar.
func (mg *modGen) at(src ir.Src) string {
	if src.ID != "" {
		return "#" + src.ID
	}
	return mg.file + ":" + src.Pos
}

func (mg *modGen) run() string {
	var b strings.Builder
	b.WriteString("// BeakFile is the Beak source of this package.\nconst BeakFile = " + quote(mg.file) + "\n\n")
	for _, t := range mg.m.Types {
		mg.typeDef(&b, t)
	}
	for _, f := range mg.m.Funcs {
		mg.fn(&b, f)
	}
	mg.examples(&b)
	mg.entry(&b)
	for _, t := range mg.m.Types {
		mg.typeDesc(&b, t)
	}
	if len(mg.descs) > 0 {
		b.WriteString("// Type descriptors for runtime checks and JSON.\nvar (\n")
		for _, d := range mg.descs {
			b.WriteString("\t" + d + "\n")
		}
		b.WriteString(")\n")
	}
	return b.String()
}

// ---- type definitions ----

func tparams(ps []string) string {
	if len(ps) == 0 {
		return ""
	}
	var xs []string
	for _, p := range ps {
		xs = append(xs, p+" any")
	}
	return "[" + strings.Join(xs, ", ") + "]"
}

func targs(ps []string) string {
	if len(ps) == 0 {
		return ""
	}
	return "[" + strings.Join(ps, ", ") + "]"
}

func (mg *modGen) typeDef(b *strings.Builder, t *ir.TypeDef) {
	b.WriteString(comment(t.Name+" is the Beak "+map[bool]string{true: "enum", false: "record"}[t.Enum]+" "+t.Name+" ("+mg.where(t.Src)+").", ""))
	if !t.Enum {
		b.WriteString("type " + t.Name + tparams(t.Params) + " struct {\n")
		mg.structFields(b, t.Fields, mg.n.fields[t.Name])
		b.WriteString("}\n\n")
		b.WriteString("// BeakName implements rt.Record.\n")
		b.WriteString("func (" + t.Name + targs(t.Params) + ") BeakName() string { return " + quote(t.Name) + " }\n\n")
		mg.rt()
		return
	}
	marker := mg.n.marker[t.Name]
	b.WriteString("type " + t.Name + tparams(t.Params) + " interface {\n\t" + mg.rt() + "Case\n\t" + marker + "()\n}\n\n")
	for _, c := range t.Cases {
		cn := mg.n.cs[t.Name][c.Name]
		b.WriteString(comment(cn+" is the case "+c.Name+" of "+t.Name+".", ""))
		if len(c.Fields) == 0 {
			b.WriteString("type " + cn + tparams(t.Params) + " struct{}\n\n")
		} else {
			b.WriteString("type " + cn + tparams(t.Params) + " struct {\n")
			mg.structFields(b, c.Fields, mg.n.fields[t.Name+"."+c.Name])
			b.WriteString("}\n\n")
		}
		recv := cn + targs(t.Params)
		b.WriteString("// BeakCase implements rt.Case.\n")
		b.WriteString("func (" + recv + ") BeakCase() (string, int) { return " + quote(c.Name) + ", " + strconv.Itoa(c.Index) + " }\n\n")
		b.WriteString("func (" + recv + ") " + marker + "() {}\n\n")
	}
}

func (mg *modGen) structFields(b *strings.Builder, fs []*ir.Field, names map[string]string) {
	for _, f := range fs {
		b.WriteString("\t" + names[f.Name] + " " + mg.goType(f.Type) + " `beak:" + quote(f.Name) + "`\n")
	}
}

// ---- Go types ----

func (mg *modGen) goType(t *ir.Type) string {
	if t == nil {
		return mg.rt() + "Unit"
	}
	switch t.Kind {
	case ir.TInt:
		return "int64"
	case ir.TBig:
		mg.use("math/big")
		return "*big.Int"
	case ir.TFloat:
		return "float64"
	case ir.TDec:
		return mg.rt() + "Dec"
	case ir.TStr:
		return "string"
	case ir.TBool:
		return "bool"
	case ir.TUnit:
		return mg.rt() + "Unit"
	case ir.TList:
		return "[]" + mg.goType(t.Args[0])
	case ir.TMap:
		return mg.rt() + "Map[" + mg.goType(t.Args[0]) + ", " + mg.goType(t.Args[1]) + "]"
	case ir.TChan:
		return "*" + mg.rt() + "Chan[" + mg.goType(t.Args[0]) + "]"
	case ir.TTask:
		return "*" + mg.rt() + "Task[" + mg.goType(t.Args[0]) + "]"
	case ir.TFn:
		var ps []string
		for _, a := range t.Args {
			ps = append(ps, mg.goType(a))
		}
		return "func(" + strings.Join(ps, ", ") + ") " + mg.goType(t.Ret)
	case ir.TParam:
		if t.Name == "?" || t.Name == "" {
			return mg.rt() + "Unit" // a type the checker left open (Ok(1) alone): never inspected
		}
		return t.Name
	case ir.TNever:
		return mg.rt() + "Unit"
	case ir.TNamed:
		return mg.namedType(t, "")
	}
	fail("unknown type kind %d", t.Kind)
	return ""
}

// namedType gives the Go type of a named type; with c set, the struct of that enum case.
func (mg *modGen) namedType(t *ir.Type, c string) string {
	var args []string
	for _, a := range t.Args {
		args = append(args, mg.goType(a))
	}
	ta := ""
	if len(args) > 0 {
		ta = "[" + strings.Join(args, ", ") + "]"
	}
	if t.Module == "" {
		switch t.Name {
		case "Opt", "Result", "Entry", "Request", "Response", "Fake":
			return mg.rt() + t.Name + ta
		}
		fail("unknown prelude type %s", t.Name)
	}
	n := mg.g.names[t.Module]
	if n == nil {
		fail("unknown module %s", t.Module)
	}
	q := ""
	if t.Module != mg.m.Name {
		mg.use(mg.g.modPath + "/" + n.pkg)
		q = n.pkg + "."
	}
	name := n.ty[t.Name]
	if c != "" {
		name = n.cs[t.Name][c]
	}
	return q + name + ta
}

func (mg *modGen) typeDefOf(t *ir.Type) *ir.TypeDef {
	if t == nil || t.Kind != ir.TNamed || t.Module == "" {
		return nil
	}
	return mg.g.types[t.Module+"."+t.Name]
}

// fieldName gives the Go field of a record field or an enum case's payload field.
func (mg *modGen) fieldName(t *ir.Type, c, f string) string {
	n := mg.g.names[t.Module]
	key := t.Name
	if c != "" {
		key += "." + c
	}
	if g, ok := n.fields[key][f]; ok {
		return g
	}
	fail("unknown field %s of %s", f, key)
	return ""
}

// ---- type descriptors ----

// desc gives an expression for t's runtime descriptor (rt.Type); a type without type parameters
// is a package-level variable.
func (mg *modGen) desc(t *ir.Type) string {
	if hasParam(t) {
		return mg.desc1(t, nil)
	}
	key := typeKey(t)
	if v, ok := mg.descIdx[key]; ok {
		return v
	}
	d := mg.desc1(t, nil)
	if !strings.Contains(d, "(") {
		return d
	}
	v := "_D" + strconv.Itoa(len(mg.descs)+1)
	mg.descs = append(mg.descs, v+" = "+d)
	mg.descIdx[key] = v
	return v
}

func hasParam(t *ir.Type) bool {
	if t == nil {
		return false
	}
	if t.Kind == ir.TParam {
		return true
	}
	for _, a := range t.Args {
		if hasParam(a) {
			return true
		}
	}
	return hasParam(t.Ret)
}

func typeKey(t *ir.Type) string {
	if t == nil {
		return "()"
	}
	var b strings.Builder
	b.WriteString(strconv.Itoa(int(t.Kind)) + ":" + t.Module + "." + t.Name)
	if len(t.Args) > 0 {
		b.WriteString("<")
		for _, a := range t.Args {
			b.WriteString(typeKey(a) + ",")
		}
		b.WriteString(">")
	}
	if t.Ret != nil {
		b.WriteString("->" + typeKey(t.Ret))
	}
	for _, p := range t.Refine {
		b.WriteString("{" + p.Text + "}")
	}
	return b.String()
}

// desc1 builds a descriptor expression; params maps type parameter names to descriptor
// expressions (inside a generic type's descriptor function).
func (mg *modGen) desc1(t *ir.Type, params map[string]string) string {
	rt := mg.rt()
	var d string
	switch t.Kind {
	case ir.TInt:
		d = rt + "TInt"
	case ir.TBig:
		d = rt + "TBig"
	case ir.TFloat:
		d = rt + "TFloat"
	case ir.TDec:
		d = rt + "TDec"
	case ir.TStr:
		d = rt + "TStr"
	case ir.TBool:
		d = rt + "TBool"
	case ir.TUnit:
		d = rt + "TUnit"
	case ir.TList:
		d = rt + "TList[" + mg.goType(t.Args[0]) + "](" + mg.desc1(t.Args[0], params) + ")"
	case ir.TMap:
		d = rt + "TMap[" + mg.goType(t.Args[0]) + ", " + mg.goType(t.Args[1]) + "](" + mg.desc1(t.Args[0], params) + ", " + mg.desc1(t.Args[1], params) + ")"
	case ir.TParam:
		if p, ok := params[t.Name]; ok {
			d = p
		} else {
			d = rt + "TOpaque"
		}
	case ir.TNamed:
		if t.Module == "" {
			switch t.Name {
			case "Opt":
				d = rt + "TOpt[" + mg.goType(t.Args[0]) + "](" + mg.desc1(t.Args[0], params) + ")"
			case "Result":
				d = rt + "TResult[" + mg.goType(t.Args[0]) + ", " + mg.goType(t.Args[1]) + "](" + mg.desc1(t.Args[0], params) + ", " + mg.desc1(t.Args[1], params) + ")"
			case "Entry":
				d = rt + "TEntry[" + mg.goType(t.Args[0]) + ", " + mg.goType(t.Args[1]) + "](" + mg.desc1(t.Args[0], params) + ", " + mg.desc1(t.Args[1], params) + ")"
			case "Request":
				d = rt + "TRequest"
			case "Response":
				d = rt + "TResponse"
			default:
				d = rt + "TFake"
			}
			break
		}
		n := mg.g.names[t.Module]
		q := ""
		if t.Module != mg.m.Name {
			mg.use(mg.g.modPath + "/" + n.pkg)
			q = n.pkg + "."
		}
		fn := q + "Type" + n.ty[t.Name]
		if len(t.Args) == 0 {
			d = rt + "TLazy(" + fn + ")"
		} else {
			var gs, ds []string
			for _, a := range t.Args {
				gs = append(gs, mg.goType(a))
				ds = append(ds, mg.desc1(a, params))
			}
			d = rt + "TLazy(func() " + rt + "Type { return " + fn + "[" + strings.Join(gs, ", ") + "](" + strings.Join(ds, ", ") + ") })"
		}
	default:
		d = rt + "TOpaque"
	}
	if len(t.Refine) > 0 {
		var ps []string
		for _, p := range t.Refine {
			ps = append(ps, mg.pred(p))
		}
		d = rt + "Refine(" + d + ", " + strings.Join(ps, ", ") + ")"
	}
	return d
}

func (mg *modGen) pred(p *ir.Pred) string {
	rt := mg.rt()
	switch p.Kind {
	case ir.PCmp:
		return rt + "PCmp(" + quote(p.Op) + ", " + quote(p.Lo) + ", " + quote(p.Text) + ")"
	case ir.PRange:
		return rt + "PRange(" + quote(p.Lo) + ", " + quote(p.Hi) + ", " + quote(p.Text) + ")"
	case ir.PLenCmp:
		return rt + "PLenCmp(" + quote(p.Op) + ", " + quote(p.Lo) + ", " + quote(p.Text) + ")"
	case ir.PLenRange:
		return rt + "PLenRange(" + quote(p.Lo) + ", " + quote(p.Hi) + ", " + quote(p.Text) + ")"
	}
	return rt + "PRe(" + quote(p.Re) + ", " + quote(p.Text) + ")"
}

// typeDesc writes the descriptor function of a type definition: TypeName() or, for a generic
// type, TypeName[A, B](a, b rt.Type).
func (mg *modGen) typeDesc(b *strings.Builder, t *ir.TypeDef) {
	rt := mg.rt()
	params := map[string]string{}
	var ps []string
	for i, p := range t.Params {
		v := "t" + strconv.Itoa(i)
		params[p] = v
		ps = append(ps, v)
	}
	sig := ""
	if len(ps) > 0 {
		sig = strings.Join(ps, ", ") + " " + rt + "Type"
	}
	self := t.Name + targs(t.Params)
	b.WriteString("// Type" + t.Name + " describes " + t.Name + " for runtime checks and JSON.\n")
	b.WriteString("func Type" + t.Name + tparams(t.Params) + "(" + sig + ") " + rt + "Type {\n")
	fields := func(fs []*ir.Field) string {
		var xs []string
		for _, f := range fs {
			xs = append(xs, "{Name: "+quote(f.Name)+", Type: "+mg.desc1(f.Type, params)+"}")
		}
		return "[]" + rt + "Field{" + strings.Join(xs, ", ") + "}"
	}
	maker := func(goName string, fs []*ir.Field, names map[string]string, conv string) string {
		var xs []string
		for i, f := range fs {
			xs = append(xs, names[f.Name]+": v["+strconv.Itoa(i)+"].("+mg.goType(f.Type)+")")
		}
		v := "v"
		if len(fs) == 0 {
			v = "_"
		}
		lit := goName + targs(t.Params) + "{" + strings.Join(xs, ", ") + "}"
		if conv != "" {
			lit = conv + "(" + lit + ")"
		}
		return "func(" + v + " []any) any { return " + lit + " }"
	}
	if !t.Enum {
		b.WriteString("\treturn " + rt + "TRecord(" + quote(t.Name) + ", " + fields(t.Fields) + ", " + maker(t.Name, t.Fields, mg.n.fields[t.Name], "") + ")\n}\n\n")
		return
	}
	b.WriteString("\treturn " + rt + "TEnum(" + quote(t.Name) + ", []" + rt + "CaseT{\n")
	for _, c := range t.Cases {
		b.WriteString("\t\t{Name: " + quote(c.Name) + ", Fields: " + fields(c.Fields) + ", Make: " + maker(mg.n.cs[t.Name][c.Name], c.Fields, mg.n.fields[t.Name+"."+c.Name], self) + "},\n")
	}
	b.WriteString("\t})\n}\n\n")
}

// ---- examples, specs and entry points ----

var nonWord = regexp.MustCompile(`[^A-Za-z0-9]+`)

func (mg *modGen) examples(b *strings.Builder) {
	var entries []string
	rt := mg.rt()
	for i, t := range mg.m.Tests {
		w := newWriter(mg, nil)
		w.ind = 1
		if !t.Spec {
			name := "example" + strconv.Itoa(i+1)
			b.WriteString(comment(name+" is the example "+quote(t.Name)+" ("+mg.where(t.Src)+").", ""))
			w.collect(t.Body, nil)
			w.stmts(t.Body)
			b.WriteString("func " + name + "(t *" + rt + "T) {\n" + w.b.String() + "}\n\n")
			entries = append(entries, "{Kind: \"example\", Name: "+quote(t.Name)+", Run: "+name+"},")
			mg.tests = append(mg.tests, testEntry{name: t.Name, fn: name})
			continue
		}
		name := "spec" + strconv.Itoa(i+1)
		b.WriteString(comment(name+" runs one case of the spec "+quote(t.Name)+" ("+mg.where(t.Src)+"); args holds each forall parameter as JSON.", ""))
		var ps []*ir.Param
		ps = append(ps, t.Forall...)
		w.collect(t.Body, ps)
		var pre strings.Builder
		for j, p := range t.Forall {
			pre.WriteString("\t" + local(p.Name) + " := " + rt + "Decode[" + mg.goType(p.Type) + "](" + mg.desc(p.Type) + ", args[" + strconv.Itoa(j) + "])\n")
			if !w.used[p.Name] {
				pre.WriteString("\t_ = " + local(p.Name) + "\n")
			}
		}
		w.stmts(t.Body)
		argsName := "args"
		if len(t.Forall) == 0 {
			argsName = "_"
		}
		b.WriteString("func " + name + "(t *" + rt + "T, " + argsName + " []string) {\n" + pre.String() + w.b.String() + "}\n\n")
		in := mg.g.cfg.Specs[emit.SpecKey(mg.m.Name, t.Name)]
		var e strings.Builder
		e.WriteString("{Kind: \"spec\", Name: " + quote(t.Name) + ", Spec: " + name)
		var names []string
		for _, p := range t.Forall {
			names = append(names, quote(p.Name))
		}
		e.WriteString(", Names: []string{" + strings.Join(names, ", ") + "}")
		var tys []string
		for _, p := range t.Forall {
			tys = append(tys, mg.desc(p.Type))
		}
		e.WriteString(", Types: []" + rt + "Type{" + strings.Join(tys, ", ") + "}")
		if in != nil {
			e.WriteString(", Seed: " + strconv.FormatUint(in.Seed, 10))
			if in.Fail != "" {
				e.WriteString(", Fail: " + quote(in.Fail))
			}
			e.WriteString(", Cases: [][]string{\n")
			for _, c := range in.Cases {
				var vs []string
				for _, v := range c {
					vs = append(vs, quote(v))
				}
				e.WriteString("\t{" + strings.Join(vs, ", ") + "},\n")
			}
			e.WriteString("}")
		}
		e.WriteString("},")
		entries = append(entries, e.String())
		mg.tests = append(mg.tests, testEntry{spec: true, name: t.Name, fn: name})
	}
	b.WriteString("// Tests lists the examples and specs of " + mg.file + " in source order; spec cases are drawn\n")
	b.WriteString("// by beak's generators at build time, so every target runs the same inputs.\n")
	b.WriteString("var Tests = []" + rt + "Test{\n")
	for _, e := range entries {
		b.WriteString("\t" + e + "\n")
	}
	b.WriteString("}\n\n")
}

// entry writes Funcs: the non-generic functions callable as go run . MODULE FUNCTION JSON...
func (mg *modGen) entry(b *strings.Builder) {
	rt := mg.rt()
	b.WriteString("// Funcs lists the functions `go run . " + mg.m.Name + " FUNCTION JSON...` can call; each\n")
	b.WriteString("// argument is JSON decoded into its parameter's type (generic functions are left out).\n")
	b.WriteString("var Funcs = map[string]" + rt + "Func{\n")
	for _, f := range mg.m.Funcs {
		if len(f.TParams) > 0 || !decodable(f) {
			continue
		}
		var args []string
		for i, p := range f.Params {
			args = append(args, rt+"Decode["+mg.goType(p.Type)+"]("+mg.desc(p.Type)+", a["+strconv.Itoa(i)+"])")
		}
		a := "a"
		if len(args) == 0 {
			a = "_"
		}
		b.WriteString("\t" + quote(f.Name) + ": {Params: " + strconv.Itoa(len(f.Params)) + ", Call: func(" + a + " []string) any { return " +
			mg.n.fn[f.Name] + "(" + strings.Join(args, ", ") + ") }},\n")
	}
	b.WriteString("}\n\n")
}

func decodable(f *ir.Func) bool {
	var ok func(t *ir.Type) bool
	ok = func(t *ir.Type) bool {
		if t == nil {
			return true
		}
		switch t.Kind {
		case ir.TFn, ir.TChan, ir.TTask, ir.TParam, ir.TNever:
			return false
		case ir.TNamed:
			if t.Module == "" && t.Name == "Fake" {
				return false
			}
		}
		for _, a := range t.Args {
			if !ok(a) {
				return false
			}
		}
		return true
	}
	for _, p := range f.Params {
		if !ok(p.Type) {
			return false
		}
	}
	return true
}

func (mg *modGen) testFile() string {
	var b strings.Builder
	b.WriteString(header(mg.g.cfg, mg.file))
	b.WriteString("package " + mg.n.pkg + "\n\nimport (\n\t\"testing\"\n\n\trt " + quote(mg.g.modPath+"/"+RuntimeDir) + "\n)\n\n")
	used := map[string]bool{}
	for i, t := range mg.tests {
		kind := "Example"
		if t.spec {
			kind = "Spec"
		}
		base := "Test" + kind + camel(strings.ToLower(strings.Trim(nonWord.ReplaceAllString(t.name, "_"), "_")))
		n := base
		for k := 2; used[n]; k++ {
			n = base + strconv.Itoa(k)
		}
		used[n] = true
		b.WriteString("// " + n + " runs the " + strings.ToLower(kind) + " " + quote(t.name) + ".\n")
		b.WriteString("func " + n + "(t *testing.T) { runBeakTest(t, " + strconv.Itoa(i) + ") }\n\n")
	}
	b.WriteString(`// runBeakTest runs Tests[i] with fresh fakes (and, for an example that used tasks, under every
// schedule) and fails with its outcome: E601, a trap code, E606 or E603 (docs/go-target.md).
func runBeakTest(t *testing.T, i int) {
	t.Helper()
	out, detail := rt.RunTest(BeakFile, Tests[i])
	if out != "pass" {
		t.Fatalf("%s %s %q: %s\n%s", BeakFile, Tests[i].Kind, Tests[i].Name, out, detail)
	}
}
`)
	return b.String()
}
