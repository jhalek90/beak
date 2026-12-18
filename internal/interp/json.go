package interp

import (
	"bytes"
	"encoding/json"
	"math"
	"math/big"
	"strconv"
	"strings"

	"github.com/jhalek90/beak/internal/types"
)

// JSON mapping (docs/semantics.md section 10):
//
//	Int, Big        number (all digits)
//	Float           number in the Float text form; NaN and infinities are null
//	Dec             number with its scale (12.50)
//	Str, Bool       string, true/false
//	Unit            null
//	List            array
//	Map             object when keys are Str; else an array of [key,value] pairs
//	record          object with the fields in declaration order
//	Opt             the value for Some, null for None
//	Result          {"ok":v} or {"err":e}
//	enum case       "Name" without payload; {"Name":[fields...]} with one
func jsonEncode(v Value) string {
	var b strings.Builder
	writeJSON(&b, v)
	return b.String()
}

func jsonStr(b *strings.Builder, s string) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(s)
	b.WriteString(strings.TrimRight(buf.String(), "\n"))
}

func writeJSON(b *strings.Builder, v Value) {
	switch x := v.(type) {
	case int64:
		b.WriteString(strconv.FormatInt(x, 10))
	case *big.Int:
		b.WriteString(x.String())
	case float64:
		if math.IsNaN(x) || math.IsInf(x, 0) {
			b.WriteString("null")
		} else {
			b.WriteString(FormatFloat(x))
		}
	case Dec:
		b.WriteString(x.String())
	case string:
		jsonStr(b, x)
	case bool:
		b.WriteString(strconv.FormatBool(x))
	case Unit:
		b.WriteString("null")
	case *List:
		b.WriteByte('[')
		for i, el := range x.Elems {
			if i > 0 {
				b.WriteByte(',')
			}
			writeJSON(b, el)
		}
		b.WriteByte(']')
	case *Map:
		strKeys := len(x.Keys) == 0
		if len(x.Keys) > 0 {
			_, strKeys = x.Keys[0].(string)
		}
		if strKeys {
			b.WriteByte('{')
			for i := range x.Keys {
				if i > 0 {
					b.WriteByte(',')
				}
				jsonStr(b, x.Keys[i].(string))
				b.WriteByte(':')
				writeJSON(b, x.Vals[i])
			}
			b.WriteByte('}')
			return
		}
		b.WriteByte('[')
		for i := range x.Keys {
			if i > 0 {
				b.WriteByte(',')
			}
			b.WriteByte('[')
			writeJSON(b, x.Keys[i])
			b.WriteByte(',')
			writeJSON(b, x.Vals[i])
			b.WriteByte(']')
		}
		b.WriteByte(']')
	case *Record:
		b.WriteByte('{')
		for i, f := range x.Decl.Fields {
			if i > 0 {
				b.WriteByte(',')
			}
			jsonStr(b, f.Name)
			b.WriteByte(':')
			writeJSON(b, x.Fields[i])
		}
		b.WriteByte('}')
	case *Case:
		switch {
		case x.Decl == optDecl:
			if x.Name() == "None" {
				b.WriteString("null")
			} else {
				writeJSON(b, x.Fields[0])
			}
		case x.Decl == resultDecl:
			if x.Name() == "Ok" {
				b.WriteString(`{"ok":`)
			} else {
				b.WriteString(`{"err":`)
			}
			writeJSON(b, x.Fields[0])
			b.WriteByte('}')
		case len(x.Fields) == 0:
			jsonStr(b, x.Name())
		default:
			b.WriteByte('{')
			jsonStr(b, x.Name())
			b.WriteString(":[")
			for i, f := range x.Fields {
				if i > 0 {
					b.WriteByte(',')
				}
				writeJSON(b, f)
			}
			b.WriteString("]}")
		}
	default:
		b.WriteString("null")
	}
}

// jsonDecode parses text as a value of type t, checking refinements; problems are Err text.
func jsonDecode(text string, t *types.Type) (Value, string) {
	dec := json.NewDecoder(strings.NewReader(text))
	dec.UseNumber()
	var raw interface{}
	if err := dec.Decode(&raw); err != nil {
		return nil, "json: " + err.Error()
	}
	if dec.More() {
		return nil, "json: text after the value"
	}
	return fromJSON(raw, t, "$")
}

func fromJSON(raw interface{}, t *types.Type, path string) (Value, string) {
	t = types.Resolved(t)
	v, err := fromJSON1(raw, t, path)
	if err != "" {
		return nil, err
	}
	for _, p := range t.Refine {
		if !predHolds(p, v) {
			return nil, "json: " + path + ": " + Literal(v) + " violates " + p.Text
		}
	}
	return v, ""
}

func typeErr(path, want string, raw interface{}) string {
	got := "null"
	switch raw.(type) {
	case json.Number:
		got = "a number"
	case string:
		got = "a string"
	case bool:
		got = "a boolean"
	case []interface{}:
		got = "an array"
	case map[string]interface{}:
		got = "an object"
	}
	return "json: " + path + ": expected " + want + ", got " + got
}

func fromJSON1(raw interface{}, t *types.Type, path string) (Value, string) {
	switch t.Kind {
	case types.KInt:
		n, ok := raw.(json.Number)
		if !ok {
			return nil, typeErr(path, "an Int", raw)
		}
		i, err := strconv.ParseInt(string(n), 10, 64)
		if err != nil {
			return nil, "json: " + path + ": " + string(n) + " is not an Int"
		}
		return i, ""
	case types.KBig:
		n, ok := raw.(json.Number)
		if !ok {
			return nil, typeErr(path, "a Big", raw)
		}
		i, ok2 := new(big.Int).SetString(string(n), 10)
		if !ok2 {
			return nil, "json: " + path + ": " + string(n) + " is not an integer"
		}
		return i, ""
	case types.KFloat:
		n, ok := raw.(json.Number)
		if !ok {
			return nil, typeErr(path, "a Float", raw)
		}
		f, err := strconv.ParseFloat(string(n), 64)
		if err != nil {
			return nil, "json: " + path + ": " + string(n) + " is out of the Float range"
		}
		return f, ""
	case types.KDec:
		n, ok := raw.(json.Number)
		if !ok {
			return nil, typeErr(path, "a Dec", raw)
		}
		d, ok2 := parseDec(string(n))
		if !ok2 || decDigits(d.Unscaled) > DecMaxDigits {
			return nil, "json: " + path + ": " + string(n) + " is not a Dec of at most 28 digits"
		}
		return d, ""
	case types.KStr:
		s, ok := raw.(string)
		if !ok {
			return nil, typeErr(path, "a string", raw)
		}
		return s, ""
	case types.KBool:
		x, ok := raw.(bool)
		if !ok {
			return nil, typeErr(path, "a boolean", raw)
		}
		return x, ""
	case types.KUnit:
		if raw != nil {
			return nil, typeErr(path, "null", raw)
		}
		return Unit{}, ""
	case types.KList:
		arr, ok := raw.([]interface{})
		if !ok {
			return nil, typeErr(path, "an array", raw)
		}
		l := &List{Elems: make([]Value, len(arr))}
		for i, el := range arr {
			v, err := fromJSON(el, t.Args[0], path+"["+strconv.Itoa(i)+"]")
			if err != "" {
				return nil, err
			}
			l.Elems[i] = v
		}
		return l, ""
	case types.KMap:
		kt := types.Resolved(t.Args[0])
		if kt.Kind == types.KStr {
			obj, ok := raw.(map[string]interface{})
			if !ok {
				return nil, typeErr(path, "an object", raw)
			}
			var ks, vs []Value
			for k, el := range obj {
				if w := refineFails(k, kt, 0); w != "" {
					return nil, "json: " + path + ": key " + w
				}
				v, err := fromJSON(el, t.Args[1], path+"."+k)
				if err != "" {
					return nil, err
				}
				ks = append(ks, k)
				vs = append(vs, v)
			}
			return mapFrom(ks, vs), ""
		}
		arr, ok := raw.([]interface{})
		if !ok {
			return nil, typeErr(path, "an array of [key,value] pairs", raw)
		}
		var ks, vs []Value
		for i, el := range arr {
			pair, ok := el.([]interface{})
			if !ok || len(pair) != 2 {
				return nil, typeErr(path+"["+strconv.Itoa(i)+"]", "a [key,value] pair", el)
			}
			k, err := fromJSON(pair[0], t.Args[0], path+"["+strconv.Itoa(i)+"][0]")
			if err != "" {
				return nil, err
			}
			v, err := fromJSON(pair[1], t.Args[1], path+"["+strconv.Itoa(i)+"][1]")
			if err != "" {
				return nil, err
			}
			ks = append(ks, k)
			vs = append(vs, v)
		}
		return mapFrom(ks, vs), ""
	case types.KNamed:
		args := map[string]*types.Type{}
		for i, p := range t.Decl.Params {
			if i < len(t.Args) {
				args[p] = t.Args[i]
			}
		}
		d := t.Decl
		switch {
		case d == optDecl:
			if raw == nil {
				return noneV(), ""
			}
			v, err := fromJSON(raw, t.Args[0], path)
			if err != "" {
				return nil, err
			}
			return someV(v), ""
		case d == resultDecl:
			obj, ok := raw.(map[string]interface{})
			if !ok || len(obj) != 1 {
				return nil, typeErr(path, `{"ok":...} or {"err":...}`, raw)
			}
			if x, ok := obj["ok"]; ok {
				v, err := fromJSON(x, t.Args[0], path+".ok")
				if err != "" {
					return nil, err
				}
				return okV(v), ""
			}
			if x, ok := obj["err"]; ok {
				v, err := fromJSON(x, t.Args[1], path+".err")
				if err != "" {
					return nil, err
				}
				return errV(v), ""
			}
			return nil, typeErr(path, `{"ok":...} or {"err":...}`, raw)
		case !d.Enum:
			obj, ok := raw.(map[string]interface{})
			if !ok {
				return nil, typeErr(path, "an object", raw)
			}
			r := &Record{Decl: d, Fields: make([]Value, len(d.Fields))}
			for i, f := range d.Fields {
				ft := types.Resolved(types.Subst(f.Type, args))
				x, present := obj[f.Name]
				if !present {
					if ft.Kind == types.KNamed && ft.Decl == optDecl {
						r.Fields[i] = noneV()
						continue
					}
					return nil, "json: " + path + ": missing field " + f.Name
				}
				v, err := fromJSON(x, ft, path+"."+f.Name)
				if err != "" {
					return nil, err
				}
				r.Fields[i] = v
			}
			return r, ""
		default:
			if s, ok := raw.(string); ok {
				c := d.CaseNamed(s)
				if c == nil || len(c.Fields) > 0 {
					return nil, "json: " + path + ": " + strconv.Quote(s) + " is not a case of " + d.Name
				}
				return &Case{Decl: d, Index: c.Index}, ""
			}
			obj, ok := raw.(map[string]interface{})
			if !ok || len(obj) != 1 {
				return nil, typeErr(path, "a case of "+d.Name, raw)
			}
			for name, x := range obj {
				c := d.CaseNamed(name)
				arr, ok := x.([]interface{})
				if c == nil || !ok || len(arr) != len(c.Fields) {
					return nil, "json: " + path + ": not a case of " + d.Name
				}
				cv := &Case{Decl: d, Index: c.Index, Fields: make([]Value, len(arr))}
				for i, f := range c.Fields {
					v, err := fromJSON(arr[i], types.Subst(f.Type, args), path+"."+name+"["+strconv.Itoa(i)+"]")
					if err != "" {
						return nil, err
					}
					cv.Fields[i] = v
				}
				return cv, ""
			}
		}
	}
	return nil, "json: " + path + ": cannot decode a value of type " + t.Text("")
}
