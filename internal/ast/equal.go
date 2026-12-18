package ast

import (
	"reflect"
	"strconv"
	"strings"
)

var itoa = strconv.Itoa

// Equal reports whether two trees are the same program text-independently: it ignores spans, ids,
// note positions and the layout flags the formatter decides (EnumDecl.Block, Lambda.Parens). A
// string literal's Raw spelling is compared only when it has no interpolated parts, because the
// formatter reprints the expressions inside "{...}", and then with CRLF read as LF. Diff gives the path of the first difference.
func Equal(a, b Node) bool { return Diff(a, b) == "" }

// Diff gives a short path to the first difference between two trees, or "" when Equal.
func Diff(a, b Node) string {
	return diff(reflect.ValueOf(a), reflect.ValueOf(b), "root")
}

var skipFields = map[string]bool{"Sp": true, "ID": true, "Pos": true, "RawStart": true, "RawEnd": true}

func diff(a, b reflect.Value, path string) string {
	if a.IsValid() != b.IsValid() {
		return path + ": one side missing"
	}
	if !a.IsValid() {
		return ""
	}
	if a.Type() != b.Type() {
		return path + ": " + a.Type().String() + " vs " + b.Type().String()
	}
	switch a.Kind() {
	case reflect.Interface, reflect.Pointer:
		if a.IsNil() || b.IsNil() {
			if a.IsNil() != b.IsNil() {
				return path + ": nil vs non-nil"
			}
			return ""
		}
		return diff(a.Elem(), b.Elem(), path)
	case reflect.Slice:
		if a.Len() != b.Len() {
			return path + ": length " + itoa(a.Len()) + " vs " + itoa(b.Len())
		}
		for i := 0; i < a.Len(); i++ {
			if d := diff(a.Index(i), b.Index(i), path+"["+itoa(i)+"]"); d != "" {
				return d
			}
		}
		return ""
	case reflect.Struct:
		t := a.Type()
		interp := false
		if t == reflect.TypeOf(StrLit{}) {
			for _, p := range a.Interface().(StrLit).Parts {
				if p.X != nil {
					interp = true
				}
			}
		}
		for i := 0; i < t.NumField(); i++ {
			f := t.Field(i)
			if skipFields[f.Name] {
				continue
			}
			switch {
			case t == reflect.TypeOf(EnumDecl{}) && f.Name == "Block",
				t == reflect.TypeOf(Lambda{}) && f.Name == "Parens",
				t == reflect.TypeOf(StrLit{}) && f.Name == "Raw" && interp:
				continue
			case t == reflect.TypeOf(StrLit{}) && f.Name == "Raw":
				ra := strings.ReplaceAll(a.Field(i).String(), "\r\n", "\n")
				rb := strings.ReplaceAll(b.Field(i).String(), "\r\n", "\n")
				if ra != rb {
					return path + ".Raw: values differ"
				}
				continue
			}
			name := path
			if !f.Anonymous {
				name = path + "." + f.Name
			}
			if d := diff(a.Field(i), b.Field(i), name); d != "" {
				return d
			}
		}
		return ""
	default:
		if !reflect.DeepEqual(a.Interface(), b.Interface()) {
			return path + ": values differ"
		}
		return ""
	}
}
