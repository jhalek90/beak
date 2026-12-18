package types

// Helpers for the interpreter (M3) and later the emitters: they read checked types without
// reaching into the checker's internals.

// Resolved gives t with every bound inference variable replaced by its binding.
func Resolved(t *Type) *Type { return deep(t) }

// PreludeType gives a type declared by the prelude (Opt, Result, Entry, Request, Response, Fake).
func PreludeType(name string) *TypeDecl { return sharedPrelude().types[name] }

// CaseNamed gives the case of an enum with this name, or nil.
func (d *TypeDecl) CaseNamed(n string) *CaseInfo { return d.caseNamed(n) }

// PayloadFree reports whether d is an enum whose cases have no fields.
func (d *TypeDecl) PayloadFree() bool { return d.payloadFree() }

// String gives the type in Beak syntax as written inside module from ("" for unqualified).
func (t *Type) Text(from string) string { return typeString(t, from) }

// Subst replaces type parameters in t by the given types.
func Subst(t *Type, m map[string]*Type) *Type { return subst(t, m) }

// IsLen reports whether p constrains a length.
func (p *Pred) IsLen() bool { return p.isLen() }

// Decl gives the record or enum the module declares with this name, or nil (the IR reads the
// resolved field and case types through it).
func (i *Info) Decl(name string) *TypeDecl {
	if i == nil || i.mod == nil {
		return nil
	}
	return i.mod.types[name]
}

// Func gives the signature of the module's function with this name, or nil.
func (i *Info) Func(name string) *FnSig {
	if i == nil || i.mod == nil || len(i.mod.fns[name]) == 0 {
		return nil
	}
	return i.mod.fns[name][0]
}

// ModuleName gives the name of the checked module.
func (i *Info) ModuleName() string {
	if i == nil || i.mod == nil {
		return ""
	}
	return i.mod.name
}
