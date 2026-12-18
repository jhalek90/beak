// Package ast defines the Beak syntax tree (docs/grammar.md section 4).
//
// Every node embeds Base: its source span, an id slot (filled from the .beak/ids sidecar in M1b)
// and the agent notes attached to it. Dump prints a tree as a stable S-expression for golden tests
// and `beak check --dump-ast`.
package ast

import (
	"github.com/jhalek90/beak/internal/diag"
	"github.com/jhalek90/beak/internal/lexer"
)

// Span is a node's source range: Start is its first character, End the byte offset just past it.
type Span struct {
	Start diag.Pos
	End   int
}

// Note is an agent note ("-- text") kept with the node it is attached to.
type Note = lexer.Note

// Base is embedded in every node.
type Base struct {
	Sp    Span
	ID    string // node id from the sidecar (M1b); empty until then
	Notes []Note // notes attached to this node; Note.After marks notes after it
}

// Span gives the node's span.
func (b *Base) Span() Span { return b.Sp }

// Node is any syntax tree node.
type Node interface {
	Span() Span
	base() *Base
}

func (b *Base) base() *Base { return b }

// NodeBase gives access to a node's Base (to set its id or notes).
func NodeBase(n Node) *Base { return n.base() }

// ---- file and declarations ----

// File is one module.
type File struct {
	Base
	Module *Module // nil when the module header is missing or broken
	Uses   []*Use
	Decls  []Decl
}

// Module is the module header.
type Module struct {
	Base
	Name   string
	Intent *Intent
	Needs  *Needs // nil when absent
}

// Intent is an `intent "..."` line.
type Intent struct {
	Base
	Text *StrLit
}

// Needs is `needs none` or `needs a,b.c`.
type Needs struct {
	Base
	None    bool
	Effects []*Effect
}

// Effect is a name like db or db.read.
type Effect struct {
	Base
	Name string // "db.read"
}

// Use is `use name`.
type Use struct {
	Base
	Name string
}

// Decl is a top-level definition.
type Decl interface {
	Node
	declNode()
}

// TypeDecl is a record (Fields) or an alias (Alias != nil).
type TypeDecl struct {
	Base
	Name   string
	Params []string
	Alias  Type
	Fields []*Field
}

// Field is `name:Type`, in a record or a case payload.
type Field struct {
	Base
	Name string
	Type Type
}

// EnumDecl is an enum; Block is true for the one-case-per-line form.
type EnumDecl struct {
	Base
	Name   string
	Params []string
	Block  bool
	Cases  []*Case
}

// Case is an enum case with an optional payload.
type Case struct {
	Base
	Name   string
	Fields []*Field
}

// FnDecl is a function.
type FnDecl struct {
	Base
	Name    string
	TParams []string
	Params  []*Param
	Ret     Type // nil means Unit
	Effects *Effects
	Intent  *Intent
	Req     []*Contract
	Ens     []*Contract
	Body    *Block
}

// Param is `name:Type`.
type Param struct {
	Base
	Name string
	Type Type
}

// Effects is `!{a,b}`.
type Effects struct {
	Base
	List []*Effect
}

// Contract is a `req expr` or `ens expr` line.
type Contract struct {
	Base
	Ens  bool
	Cond Expr
}

// ExampleDecl is `example "name"` with given and expect lines.
type ExampleDecl struct {
	Base
	Name  *StrLit
	Lines []Stmt // *Given and *Expect
}

// SpecDecl is `spec "name"` with a forall line, given and expect lines.
type SpecDecl struct {
	Base
	Name   *StrLit
	Forall []*Param
	Lines  []Stmt
}

func (*TypeDecl) declNode()    {}
func (*EnumDecl) declNode()    {}
func (*FnDecl) declNode()      {}
func (*ExampleDecl) declNode() {}
func (*SpecDecl) declNode()    {}

// ---- types ----

// Type is a type expression.
type Type interface {
	Node
	typeNode()
}

// NamedType is [module.]Name[<args>][{refinement}].
type NamedType struct {
	Base
	Module string
	Name   string
	Args   []Type
	Refine *Refinement
}

// FnType is Fn(params)->ret!{effects}.
type FnType struct {
	Base
	Params  []Type
	Ret     Type
	Effects *Effects
}

// ParenType is (type).
type ParenType struct {
	Base
	Inner Type
}

func (*NamedType) typeNode() {}
func (*FnType) typeNode()    {}
func (*ParenType) typeNode() {}

// Refinement is {pred,pred}.
type Refinement struct {
	Base
	Preds []*Pred
}

// PredKind tells the form of a refinement predicate.
type PredKind uint8

// Predicate forms.
const (
	PredCmp      PredKind = iota // >=0
	PredRange                    // 1..30
	PredLenCmp                   // len>=1
	PredLenRange                 // len 1..64
	PredRe                       // re r"..."
)

// Pred is one refinement predicate. Op is the comparison for PredCmp and PredLenCmp; Lo is the
// operand (or the low end of a range), Hi the high end of a range, Re the pattern.
type Pred struct {
	Base
	Kind PredKind
	Op   string
	Lo   Expr
	Hi   Expr
}

// ---- statements ----

// Stmt is a statement.
type Stmt interface {
	Node
	stmtNode()
}

// Block is an indented list of statements.
type Block struct {
	Base
	Stmts []Stmt
}

// Let is `let x[:T]=value`; Name "_" discards.
type Let struct {
	Base
	Name  string
	Type  Type
	Value Expr
}

// Var is `var x[:T]=value`.
type Var struct {
	Base
	Name  string
	Type  Type
	Value Expr
}

// Assign is `x=value`.
type Assign struct {
	Base
	Name  string
	Value Expr
}

// ExprStmt is an expression used as a statement (including block if and block match).
type ExprStmt struct {
	Base
	X Expr
}

// For is `for a[,b] in iter`.
type For struct {
	Base
	Names []string
	Iter  Expr
	Body  *Block
}

// While is `while cond`.
type While struct {
	Base
	Cond Expr
	Body *Block
}

// Select is a select statement.
type Select struct {
	Base
	Arms []*SelArm
}

// SelArm is `binder=recv(ch)->body` or `else->body`. Exactly one of Value and Body is set.
type SelArm struct {
	Base
	Else  bool
	Name  string
	Chan  Expr
	Value Expr
	Body  *Block
}

// Return is `return [value]`.
type Return struct {
	Base
	Value Expr
}

// Break is `break`.
type Break struct{ Base }

// Continue is `continue`.
type Continue struct{ Base }

// Given is `given name[:T]=value`.
type Given struct {
	Base
	Name  string
	Type  Type
	Value Expr
}

// Expect is `expect cond`.
type Expect struct {
	Base
	Cond Expr
}

func (*Block) stmtNode()    {}
func (*Let) stmtNode()      {}
func (*Var) stmtNode()      {}
func (*Assign) stmtNode()   {}
func (*ExprStmt) stmtNode() {}
func (*For) stmtNode()      {}
func (*While) stmtNode()    {}
func (*Select) stmtNode()   {}
func (*Return) stmtNode()   {}
func (*Break) stmtNode()    {}
func (*Continue) stmtNode() {}
func (*Given) stmtNode()    {}
func (*Expect) stmtNode()   {}

// ---- expressions ----

// Expr is an expression.
type Expr interface {
	Node
	exprNode()
}

// Ident is a lower-case name, or `result` inside ens.
type Ident struct {
	Base
	Name string
}

// LitKind tells a literal's kind.
type LitKind uint8

// Literal kinds.
const (
	LitInt LitKind = iota
	LitBig
	LitFloat
	LitDec
	LitBool
	LitUnit
)

// BasicLit is a number, true/false or (). Raw is the source spelling.
type BasicLit struct {
	Base
	Kind LitKind
	Raw  string
}

// StrKind tells a string literal's form.
type StrKind uint8

// String forms.
const (
	StrPlain StrKind = iota
	StrRaw
	StrRawBlock
)

// StrLit is a string literal. Parts alternate between literal text (Text) and interpolated
// expressions (X).
type StrLit struct {
	Base
	Kind  StrKind
	Raw   string // source spelling
	Parts []*StrPart
}

// StrPart is literal text or an interpolated expression. For an expression, RawStart and RawEnd
// are the byte offsets of its source text (between the braces) inside the literal's Raw.
type StrPart struct {
	Text     string
	X        Expr
	RawStart int
	RawEnd   int
}

// Unary is `-x` or `not x`.
type Unary struct {
	Base
	Op string
	X  Expr
}

// Binary is `x op y` for arithmetic, comparison, in, and, or.
type Binary struct {
	Base
	Op string
	X  Expr
	Y  Expr
}

// Is is `x is Case`.
type Is struct {
	Base
	X    Expr
	Enum string // qualifier, optional
	Case string
}

// Pipe is `x|>f`, `x|>f(args)`, `x|>f?` or `x|>m.f(args)?`.
type Pipe struct {
	Base
	X       Expr
	Module  string // optional qualifier: json in json.decode
	Func    string
	HasCall bool
	Args    []Expr
	Try     bool
}

// Call is `f(args)`.
type Call struct {
	Base
	Fn   Expr
	Args []Expr
}

// Selector is `x.name`.
type Selector struct {
	Base
	X    Expr
	Name string
}

// Try is `x?`.
type Try struct {
	Base
	X Expr
}

// Paren is `(x)`.
type Paren struct {
	Base
	X Expr
}

// ListLit is `[a,b]`.
type ListLit struct {
	Base
	Elems []Expr
}

// MapLit is `{k:v}`; `{}` is the empty map.
type MapLit struct {
	Base
	Entries []*MapEntry
}

// MapEntry is `k:v`.
type MapEntry struct {
	Key   Expr
	Value Expr
}

// Shorthand is `.a.b`, the field-access lambda.
type Shorthand struct {
	Base
	Path []string
}

// RecordLit is `[module.]Type{a:1,b}`.
type RecordLit struct {
	Base
	Module Expr // the module part of orders.Event{...}, or nil
	Type   string
	Fields []*FieldInit
}

// FieldInit is `name:value` or the shorthand `name` (Value nil).
type FieldInit struct {
	Base
	Name  string
	Value Expr
}

// Table is a positional record table: Type[cols] and indented rows.
type Table struct {
	Base
	Module Expr
	Type   string
	Cols   []string
	Rows   []*Row
}

// Row is one table row.
type Row struct {
	Base
	Values []Expr
}

// CaseLit is an enum case value: None, Some(x), Signal.Success, orders.Status.Open.
type CaseLit struct {
	Base
	Module  Expr   // module qualifier, or nil
	Enum    string // enum qualifier, or ""
	Name    string
	HasArgs bool
	Args    []Expr
}

// AllCases is `Type.all`.
type AllCases struct {
	Base
	Module Expr
	Enum   string
}

// Lambda is `x=>body`, `(a,b)=>body`.
type Lambda struct {
	Base
	Params []string
	Parens bool
	Body   Expr
}

// If is an if expression. Inline is `if c then a else b` (Then and ElseX set); otherwise it is
// the block form (Branches and Else).
type If struct {
	Base
	Inline   bool
	Cond     Expr
	ThenX    Expr
	ElseX    Expr
	Branches []*IfBranch
	Else     *Block
}

// IfBranch is one `if cond` or `else if cond` block.
type IfBranch struct {
	Base
	Cond Expr
	Body *Block
}

// Match is a match expression in block or inline form.
type Match struct {
	Base
	Inline   bool
	Subjects []Expr
	Arms     []*Arm
}

// Arm is `patterns [if guard]->body`; Value or Body (a block arm) is set.
type Arm struct {
	Base
	Patterns []Pattern
	Guard    Expr
	Value    Expr
	Body     *Block
}

// Spawn is `spawn call`.
type Spawn struct {
	Base
	Call Expr
}

func (*Ident) exprNode()     {}
func (*BasicLit) exprNode()  {}
func (*StrLit) exprNode()    {}
func (*Unary) exprNode()     {}
func (*Binary) exprNode()    {}
func (*Is) exprNode()        {}
func (*Pipe) exprNode()      {}
func (*Call) exprNode()      {}
func (*Selector) exprNode()  {}
func (*Try) exprNode()       {}
func (*Paren) exprNode()     {}
func (*ListLit) exprNode()   {}
func (*MapLit) exprNode()    {}
func (*Shorthand) exprNode() {}
func (*RecordLit) exprNode() {}
func (*Table) exprNode()     {}
func (*CaseLit) exprNode()   {}
func (*AllCases) exprNode()  {}
func (*Lambda) exprNode()    {}
func (*If) exprNode()        {}
func (*Match) exprNode()     {}
func (*Spawn) exprNode()     {}

// ---- patterns ----

// Pattern is a match pattern.
type Pattern interface {
	Node
	patNode()
}

// WildPat is `_`.
type WildPat struct{ Base }

// BindPat is a name that binds the value.
type BindPat struct {
	Base
	Name string
}

// LitPat is a literal (with an optional leading minus folded into Neg).
type LitPat struct {
	Base
	Neg bool
	Lit Expr // *BasicLit or *StrLit
}

// CasePat is `[Enum.]Case[(pats)]`.
type CasePat struct {
	Base
	Enum    string
	Name    string
	HasArgs bool
	Args    []Pattern
}

func (*WildPat) patNode() {}
func (*BindPat) patNode() {}
func (*LitPat) patNode()  {}
func (*CasePat) patNode() {}
