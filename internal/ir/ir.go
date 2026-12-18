// Package ir is Beak's target-neutral intermediate representation (docs/ir.md, spec.md
// section 14). Lowering (Lower) turns checked modules (the syntax tree plus types.Info) into a
// small, explicitly typed program that every emitter (Python, Go, C#) reads:
//
//   - every expression carries its type; overloads of prelude functions are resolved to one
//     operation name (len.list, len.str, ...);
//   - expressions are side-effect ordered and contain no statements: block if, match, `?`,
//     short-circuit operators with statements on the right and lambdas whose body needs
//     statements are lifted into statements with temporaries, preserving evaluation order;
//   - pipelines, field shorthands, tables, `Type.all` and string interpolation are gone;
//   - match is an ordered list of arms with resolved patterns (each target picks its own
//     decision procedure: Python match/case, Go if-chains);
//   - runtime checks are explicit: refinement checks (E615), req/ens (E613/E614), and every
//     arithmetic node names the traps it may raise (E611, E612); conversions name E617;
//   - lambdas list their captures; calls carry their effects; task and channel operations are
//     prelude operations or IR statements (spawn, select);
//   - every node keeps its source node id (from the sidecar) or position, for source maps and
//     trap messages.
//
// The IR is deterministic: the same checked input gives the same IR and the same Dump.
package ir

// Program is a set of lowered modules, in the order they were given.
type Program struct {
	Modules []*Module
}

// Module is one Beak module.
type Module struct {
	Name   string
	File   string // source path as given to the checker
	Intent string
	Needs  []string // the module's declared needs (nil when absent; ["none"] for `needs none`)
	Uses   []string // used modules, in source order
	Types  []*TypeDef
	Funcs  []*Func
	Tests  []*Test
}

// Src is the source location of a node: the sidecar id (empty without a sidecar) and the
// line:column position.
type Src struct {
	ID  string
	Pos string
}

// At gives "#id" when the node has an id, else "line:col".
func (s Src) At() string {
	if s.ID != "" {
		return "#" + s.ID
	}
	return s.Pos
}

// ---- types ----

// Kind is the head of a type.
type Kind uint8

// Type kinds.
const (
	TInt Kind = iota
	TBig
	TFloat
	TDec
	TStr
	TBool
	TUnit
	TList  // Args[0]
	TMap   // Args[0] key, Args[1] value
	TChan  // Args[0]
	TTask  // Args[0]
	TFn    // Args are parameters, Ret the result, Effects declared effects
	TNamed // record or enum: Module ("" for the prelude) and Name, type arguments Args
	TParam // a type parameter (Name); generics are erased at run time
	TNever // the type of an expression that does not return (return, break, continue)
)

// Type is an explicit type. Refine holds the refinement predicates at this level.
type Type struct {
	Kind    Kind
	Args    []*Type
	Ret     *Type
	Effects []string
	Module  string
	Name    string
	Enum    bool // TNamed: an enum (else a record)
	Refine  []*Pred
}

// PredKind tells the form of a refinement predicate.
type PredKind uint8

// Predicate forms.
const (
	PCmp      PredKind = iota // Op Lo
	PRange                    // Lo..Hi
	PLenCmp                   // len Op Lo
	PLenRange                 // len Lo..Hi
	PRe                       // full match of Re in the portable dialect
)

// Pred is one refinement predicate. Lo and Hi are exact rationals as text ("5", "-1/2").
type Pred struct {
	Kind PredKind
	Op   string
	Lo   string
	Hi   string
	Re   string
	Text string // the Beak text, for messages: ">=0", "len 1..8", `re r"[a-z]+"`
}

// TypeDef is a record or an enum.
type TypeDef struct {
	Src    Src
	Name   string
	Params []string
	Enum   bool
	Fields []*Field   // record fields
	Cases  []*CaseDef // enum cases, in declaration order
}

// Field is a record field or a case payload field.
type Field struct {
	Name string
	Type *Type
}

// CaseDef is an enum case.
type CaseDef struct {
	Src    Src
	Name   string
	Index  int
	Fields []*Field
}

// Func is a named function.
type Func struct {
	Src     Src
	Name    string
	TParams []string
	Params  []*Param
	Ret     *Type
	Effects []string
	Intent  string
	Req     []*Contract
	Ens     []*Contract // checked with `result` bound; skipped on None/Err when EnsUnwrap
	// EnsUnwrap is set when the declared result is Opt or Result: `result` is the Some/Ok payload
	// and the ens lines are skipped on None/Err (D10).
	EnsUnwrap bool
	Body      []Stmt
}

// Param is a function or lambda parameter.
type Param struct {
	Name string
	Type *Type
}

// Contract is a req or ens line lowered to a check: Pre computes temporaries, Cond must be true,
// else the trap Code (E613 or E614) with Text (the Beak source of the condition).
type Contract struct {
	Src  Src
	Code string
	Pre  []Stmt
	Cond Expr
	Text string
}

// Test is an example or a spec.
type Test struct {
	Src    Src
	Spec   bool
	Name   string
	Forall []*Param // specs: the generated parameters (with refinements in their types)
	Body   []Stmt   // Let (given), Expect and the temporaries they need
}

// ---- statements ----

// Stmt is a statement.
type Stmt interface{ stmt() }

// Let binds a new local. Mutable marks a Beak var. Value nil declares the local without a value
// (a temporary that later Assign statements set on every path). Fake names the effect module a
// given replaces (given db=memdb(...)); it is the Beak name, while Name may carry a suffix (db_2)
// when the given is repeated or shadows another binding.
type Let struct {
	Src     Src
	Name    string
	Type    *Type
	Value   Expr
	Mutable bool
	Given   bool   // a given line of an example or spec
	Fake    string // the effect module whose fake this given installs ("db", "clock", ...), else ""
}

// Assign sets a local.
type Assign struct {
	Src   Src
	Name  string
	Value Expr
}

// Eval evaluates an expression for its effects and drops the value.
type Eval struct {
	Src Src
	X   Expr
}

// If is a statement if; Else may be empty.
type If struct {
	Src  Src
	Cond Expr
	Then []Stmt
	Else []Stmt
}

// Match tries the arms in order on the subjects; exactly one arm runs (the checker proved
// exhaustiveness). Subjects are any expressions (calls, trapping arithmetic) and are evaluated
// once, left to right, before the first arm is tried.
type Match struct {
	Src      Src
	Subjects []Expr
	Arms     []*Arm
}

// Arm is one match arm: one pattern per subject, an optional guard (computed by GuardPre) and
// a body.
type Arm struct {
	Src      Src
	Patterns []Pattern
	GuardPre []Stmt
	Guard    Expr
	Body     []Stmt
}

// ForKind tells what a for loop walks.
type ForKind uint8

// For loop kinds.
const (
	ForList ForKind = iota
	ForMap          // in ascending key order; Names are key and value (or only key)
	ForChan         // receives until the channel is closed and empty
)

// For is a for loop.
type For struct {
	Src   Src
	Kind  ForKind
	Names []string
	Types []*Type
	Iter  Expr
	Body  []Stmt
}

// While loops while Cond holds; Pre computes the condition's temporaries before every test.
type While struct {
	Src  Src
	Pre  []Stmt
	Cond Expr
	Body []Stmt
}

// Return leaves the function (or lambda) with Value (nil for Unit).
type Return struct {
	Src   Src
	Value Expr
}

// Break leaves the innermost loop.
type Break struct{ Src Src }

// Continue goes to the next iteration of the innermost loop.
type Continue struct{ Src Src }

// Expect is an expect line: Cond must hold, else the example fails with E601. For a comparison
// `a==b`, Got and Want are the two sides (evaluated once) and Cond is nil.
type Expect struct {
	Src  Src
	Cond Expr
	Got  Expr
	Want Expr
	Text string // the Beak source of the line's condition
}

// Select waits for the first ready receive arm (spec.md 9).
type Select struct {
	Src  Src
	Arms []*SelArm
}

// SelArm is `name=recv(ch)->body` (Chan set) or `else->body`.
type SelArm struct {
	Src  Src
	Else bool
	Name string
	Type *Type // the received value's type
	Chan Expr
	Body []Stmt
}

func (*Let) stmt()      {}
func (*Assign) stmt()   {}
func (*Eval) stmt()     {}
func (*If) stmt()       {}
func (*Match) stmt()    {}
func (*For) stmt()      {}
func (*While) stmt()    {}
func (*Return) stmt()   {}
func (*Break) stmt()    {}
func (*Continue) stmt() {}
func (*Expect) stmt()   {}
func (*Select) stmt()   {}

// ---- patterns ----

// Pattern is a match pattern.
type Pattern interface{ pat() }

// PWild is `_`.
type PWild struct{}

// PBind binds the value to a local.
type PBind struct {
	Name string
	Type *Type
}

// PLit matches a literal (Int, Big, Float, Dec, Str, Bool) by Beak equality.
type PLit struct{ Lit *Lit }

// PCase matches an enum case by name, then its payload patterns.
type PCase struct {
	Type *Type // the enum type
	Case string
	Args []Pattern
}

func (*PWild) pat() {}
func (*PBind) pat() {}
func (*PLit) pat()  {}
func (*PCase) pat() {}

// ---- expressions ----

// Expr is an expression. It has no statements inside and evaluates left to right.
type Expr interface {
	TypeOf() *Type
	expr()
}

// Lit is a literal. Value is canonical text: Int and Big decimal digits, Float the shortest
// round-trip form (or NaN, Inf, -Inf), Dec with its scale, Str the decoded text, Bool
// true/false, Unit "()".
type Lit struct {
	T     *Type
	Value string
}

// Local is a local variable (parameter, let, var, pattern binding, temporary).
type Local struct {
	T    *Type
	Name string
}

// FuncRef is a named function used as a value (or called): Module is "" for the current module.
type FuncRef struct {
	T      *Type
	Module string
	Name   string
}

// PreludeRef is a prelude function used as a value (map(xs,str)); Op is its operation name.
type PreludeRef struct {
	T  *Type
	Op string
}

// Unary is `-x` (Op neg, Traps E611 on Int) or `not x`.
type Unary struct {
	Src   Src
	T     *Type
	Op    string
	X     Expr
	Traps []string
}

// Binary is an operator. Op is one of add sub mul div rem (numbers; add also concatenates Str
// and List), eq ne lt le gt ge (Operand is the compared type), in (membership in a List, Map
// key or Str substring), and or (short-circuit). Traps lists the codes it may raise.
type Binary struct {
	Src     Src
	T       *Type
	Op      string
	Operand *Type
	X, Y    Expr
	Traps   []string
}

// Cond is an inline `if c then a else b` whose branches need no statements.
type Cond struct {
	T         *Type
	C, Th, El Expr
}

// Call calls a named function of a module directly.
type Call struct {
	Src     Src
	T       *Type
	Module  string // "" for the current module
	Name    string
	Args    []Expr
	Effects []string
}

// CallValue calls a function value.
type CallValue struct {
	Src     Src
	T       *Type
	Fn      Expr
	Args    []Expr
	Effects []string
}

// Prim calls a prelude operation (docs/ir.md has the list). TypeArg is the decoded type of
// json.decode. Traps lists the codes it may raise; Effects the effects it uses.
type Prim struct {
	Src     Src
	T       *Type
	Op      string
	Args    []Expr
	TypeArg *Type
	Traps   []string
	Effects []string
}

// GetField reads a record field (or a field every case of an enum has).
type GetField struct {
	T    *Type
	X    Expr
	Name string
}

// CaseName is `x.name` on an enum value.
type CaseName struct {
	X Expr
}

// IsCase is `x is Case`.
type IsCase struct {
	X    Expr
	Enum *Type
	Case string
}

// ListLit builds a list.
type ListLit struct {
	T     *Type
	Elems []Expr
}

// MapLit builds a map from entries in source order (a later duplicate key replaces).
type MapLit struct {
	T    *Type
	Keys []Expr
	Vals []Expr
}

// RecordLit builds a record. Names and Fields are in source order (the order of evaluation);
// a target that needs declaration order reorders them (they are evaluated already only when
// it keeps their order, e.g. keyword arguments).
type RecordLit struct {
	T      *Type
	Names  []string
	Fields []Expr
}

// CaseLit builds an enum case.
type CaseLit struct {
	T    *Type
	Case string
	Args []Expr
}

// Lambda is a function value. Body ends in a Return. Captures lists the outer locals it uses;
// PerIter marks a capture bound inside the innermost loop around the lambda (each iteration
// has its own binding, so a target with late-binding closures must copy it).
type Lambda struct {
	Src      Src
	T        *Type
	Params   []*Param
	Captures []*Capture
	Body     []Stmt
}

// Capture is one captured local.
type Capture struct {
	Name    string
	Type    *Type
	PerIter bool
}

// Format is string interpolation: the text forms of Parts joined (Str parts as they are).
type Format struct {
	Parts []Expr
}

// Check is a runtime refinement check: X must satisfy Want's refinements, else trap E615.
type Check struct {
	Src  Src
	X    Expr
	Want *Type
}

// Spawn starts a task running Fn(Args) (spec.md 9); its type is Task<T>.
type Spawn struct {
	Src  Src
	T    *Type
	Fn   Expr
	Args []Expr
}

func (x *Lit) TypeOf() *Type        { return x.T }
func (x *Local) TypeOf() *Type      { return x.T }
func (x *FuncRef) TypeOf() *Type    { return x.T }
func (x *PreludeRef) TypeOf() *Type { return x.T }
func (x *Unary) TypeOf() *Type      { return x.T }
func (x *Binary) TypeOf() *Type     { return x.T }
func (x *Cond) TypeOf() *Type       { return x.T }
func (x *Call) TypeOf() *Type       { return x.T }
func (x *CallValue) TypeOf() *Type  { return x.T }
func (x *Prim) TypeOf() *Type       { return x.T }
func (x *GetField) TypeOf() *Type   { return x.T }
func (x *CaseName) TypeOf() *Type   { return &Type{Kind: TStr} }
func (x *IsCase) TypeOf() *Type     { return &Type{Kind: TBool} }
func (x *ListLit) TypeOf() *Type    { return x.T }
func (x *MapLit) TypeOf() *Type     { return x.T }
func (x *RecordLit) TypeOf() *Type  { return x.T }
func (x *CaseLit) TypeOf() *Type    { return x.T }
func (x *Lambda) TypeOf() *Type     { return x.T }
func (x *Format) TypeOf() *Type     { return &Type{Kind: TStr} }
func (x *Check) TypeOf() *Type      { return x.Want }
func (x *Spawn) TypeOf() *Type      { return x.T }

func (*Lit) expr()        {}
func (*Local) expr()      {}
func (*FuncRef) expr()    {}
func (*PreludeRef) expr() {}
func (*Unary) expr()      {}
func (*Binary) expr()     {}
func (*Cond) expr()       {}
func (*Call) expr()       {}
func (*CallValue) expr()  {}
func (*Prim) expr()       {}
func (*GetField) expr()   {}
func (*CaseName) expr()   {}
func (*IsCase) expr()     {}
func (*ListLit) expr()    {}
func (*MapLit) expr()     {}
func (*RecordLit) expr()  {}
func (*CaseLit) expr()    {}
func (*Lambda) expr()     {}
func (*Format) expr()     {}
func (*Check) expr()      {}
func (*Spawn) expr()      {}
