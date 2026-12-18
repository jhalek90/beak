package beakrt

import (
	"bytes"
	"encoding/json"
	"math"
	"math/big"
	"sort"
	"strconv"
	"strings"
)

// JSON mapping (semantics.md 10):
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

type optMarker interface{ beakIsOpt() }
type resultMarker interface{ beakIsResult() }

func (Opt[T]) beakIsOpt()          {}
func (Result[T, E]) beakIsResult() {}

// JsonEncode is json.encode(v): compact JSON.
func JsonEncode(v any) string {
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

func writeJSON(b *strings.Builder, v any) {
	switch x := v.(type) {
	case int64:
		b.WriteString(strconv.FormatInt(x, 10))
		return
	case *big.Int:
		b.WriteString(x.String())
		return
	case float64:
		if math.IsNaN(x) || math.IsInf(x, 0) {
			b.WriteString("null")
		} else {
			b.WriteString(FormatFloat(x))
		}
		return
	case Dec:
		b.WriteString(x.String())
		return
	case string:
		jsonStr(b, x)
		return
	case bool:
		b.WriteString(strconv.FormatBool(x))
		return
	case Unit, nil:
		b.WriteString("null")
		return
	}
	if m, ok := v.(mapLike); ok {
		strKeys := m.mapLen() == 0
		if m.mapLen() > 0 {
			_, strKeys = m.mapKey(0).(string)
		}
		if strKeys {
			b.WriteByte('{')
			for i := 0; i < m.mapLen(); i++ {
				if i > 0 {
					b.WriteByte(',')
				}
				jsonStr(b, m.mapKey(i).(string))
				b.WriteByte(':')
				writeJSON(b, m.mapVal(i))
			}
			b.WriteByte('}')
			return
		}
		b.WriteByte('[')
		for i := 0; i < m.mapLen(); i++ {
			if i > 0 {
				b.WriteByte(',')
			}
			b.WriteByte('[')
			writeJSON(b, m.mapKey(i))
			b.WriteByte(',')
			writeJSON(b, m.mapVal(i))
			b.WriteByte(']')
		}
		b.WriteByte(']')
		return
	}
	if _, ok := v.(optMarker); ok {
		p := v.(payloader).beakPayload()
		if len(p) == 0 {
			b.WriteString("null")
		} else {
			writeJSON(b, p[0])
		}
		return
	}
	if c, ok := v.(resultMarker); ok {
		if name, _ := c.(Case).BeakCase(); name == "Ok" {
			b.WriteString(`{"ok":`)
		} else {
			b.WriteString(`{"err":`)
		}
		writeJSON(b, v.(payloader).beakPayload()[0])
		b.WriteByte('}')
		return
	}
	if c, ok := v.(Case); ok {
		name, _ := c.BeakCase()
		_, fs := structFields(v)
		if len(fs) == 0 {
			jsonStr(b, name)
			return
		}
		b.WriteByte('{')
		jsonStr(b, name)
		b.WriteString(":[")
		for i, f := range fs {
			if i > 0 {
				b.WriteByte(',')
			}
			writeJSON(b, f)
		}
		b.WriteString("]}")
		return
	}
	if _, ok := v.(Record); ok {
		names, fs := structFields(v)
		b.WriteByte('{')
		for i, f := range fs {
			if i > 0 {
				b.WriteByte(',')
			}
			jsonStr(b, names[i])
			b.WriteByte(':')
			writeJSON(b, f)
		}
		b.WriteByte('}')
		return
	}
	if xs, ok := sliceElems(v); ok {
		b.WriteByte('[')
		for i, e := range xs {
			if i > 0 {
				b.WriteByte(',')
			}
			writeJSON(b, e)
		}
		b.WriteByte(']')
		return
	}
	b.WriteString("null")
}

// JsonDecode is json.decode: one JSON value of type ty (refinements checked); any problem is
// Err("json: PATH: ..."), never a trap.
func JsonDecode[T any](text string, ty Type) Result[T, string] {
	v, err := jsonDecode(text, ty)
	if err != "" {
		return Err[T, string](err)
	}
	return Ok[T, string](v.(T))
}

func jsonDecode(text string, t Type) (any, string) {
	dec := json.NewDecoder(strings.NewReader(text))
	dec.UseNumber()
	var raw any
	if err := dec.Decode(&raw); err != nil {
		return nil, "json: " + err.Error()
	}
	if dec.More() {
		return nil, "json: text after the value"
	}
	return fromJSON(raw, t, "$")
}

func fromJSON(raw any, t Type, path string) (any, string) {
	d, preds := resolve(t)
	v, err := fromJSON1(raw, d, path)
	if err != "" {
		return nil, err
	}
	for _, p := range preds {
		if !predHolds(p, v) {
			return nil, "json: " + path + ": " + Literal(v) + " violates " + p.text
		}
	}
	return v, ""
}

func typeErr(path, want string, raw any) string {
	got := "null"
	switch raw.(type) {
	case json.Number:
		got = "a number"
	case string:
		got = "a string"
	case bool:
		got = "a boolean"
	case []any:
		got = "an array"
	case map[string]any:
		got = "an object"
	}
	return "json: " + path + ": expected " + want + ", got " + got
}

func sortedKeys(obj map[string]any) []string {
	ks := make([]string, 0, len(obj))
	for k := range obj {
		ks = append(ks, k)
	}
	sort.Strings(ks)
	return ks
}

func fromJSON1(raw any, d *tdesc, path string) (any, string) {
	switch d.kind {
	case kInt:
		n, ok := raw.(json.Number)
		if !ok {
			return nil, typeErr(path, "an Int", raw)
		}
		i, err := strconv.ParseInt(string(n), 10, 64)
		if err != nil {
			return nil, "json: " + path + ": " + string(n) + " is not an Int"
		}
		return i, ""
	case kBig:
		n, ok := raw.(json.Number)
		if !ok {
			return nil, typeErr(path, "a Big", raw)
		}
		i, ok2 := new(big.Int).SetString(string(n), 10)
		if !ok2 {
			return nil, "json: " + path + ": " + string(n) + " is not an integer"
		}
		return i, ""
	case kFloat:
		n, ok := raw.(json.Number)
		if !ok {
			return nil, typeErr(path, "a Float", raw)
		}
		f, err := strconv.ParseFloat(string(n), 64)
		if err != nil {
			return nil, "json: " + path + ": " + string(n) + " is out of the Float range"
		}
		return f, ""
	case kDec:
		n, ok := raw.(json.Number)
		if !ok {
			return nil, typeErr(path, "a Dec", raw)
		}
		dv, ok2 := parseDec(string(n))
		if !ok2 || decDigits(dv.unscaled()) > DecMaxDigits {
			return nil, "json: " + path + ": " + string(n) + " is not a Dec of at most 28 digits"
		}
		return dv, ""
	case kStr:
		s, ok := raw.(string)
		if !ok {
			return nil, typeErr(path, "a string", raw)
		}
		return s, ""
	case kBool:
		x, ok := raw.(bool)
		if !ok {
			return nil, typeErr(path, "a boolean", raw)
		}
		return x, ""
	case kUnit:
		if raw != nil {
			return nil, typeErr(path, "null", raw)
		}
		return Unit{}, ""
	case kList:
		arr, ok := raw.([]any)
		if !ok {
			return nil, typeErr(path, "an array", raw)
		}
		es := make([]any, len(arr))
		for i, el := range arr {
			v, err := fromJSON(el, d.args[0], path+"["+strconv.Itoa(i)+"]")
			if err != "" {
				return nil, err
			}
			es[i] = v
		}
		return d.mkList(es), ""
	case kMap:
		kd, _ := resolve(d.args[0])
		if kd.kind == kStr {
			obj, ok := raw.(map[string]any)
			if !ok {
				return nil, typeErr(path, "an object", raw)
			}
			var ks, vs []any
			for _, k := range sortedKeys(obj) {
				if w := refineFails(k, d.args[0], 0); w != "" {
					return nil, "json: " + path + ": key " + w
				}
				v, err := fromJSON(obj[k], d.args[1], path+"."+k)
				if err != "" {
					return nil, err
				}
				ks = append(ks, k)
				vs = append(vs, v)
			}
			return d.mkMap(ks, vs), ""
		}
		arr, ok := raw.([]any)
		if !ok {
			return nil, typeErr(path, "an array of [key,value] pairs", raw)
		}
		var ks, vs []any
		for i, el := range arr {
			pair, ok := el.([]any)
			if !ok || len(pair) != 2 {
				return nil, typeErr(path+"["+strconv.Itoa(i)+"]", "a [key,value] pair", el)
			}
			k, err := fromJSON(pair[0], d.args[0], path+"["+strconv.Itoa(i)+"][0]")
			if err != "" {
				return nil, err
			}
			v, err := fromJSON(pair[1], d.args[1], path+"["+strconv.Itoa(i)+"][1]")
			if err != "" {
				return nil, err
			}
			ks = append(ks, k)
			vs = append(vs, v)
		}
		return d.mkMap(ks, vs), ""
	case kOpt:
		if raw == nil {
			return d.mkOpt(nil, false), ""
		}
		v, err := fromJSON(raw, d.args[0], path)
		if err != "" {
			return nil, err
		}
		return d.mkOpt(v, true), ""
	case kResult:
		obj, ok := raw.(map[string]any)
		if !ok || len(obj) != 1 {
			return nil, typeErr(path, `{"ok":...} or {"err":...}`, raw)
		}
		if x, ok := obj["ok"]; ok {
			v, err := fromJSON(x, d.args[0], path+".ok")
			if err != "" {
				return nil, err
			}
			return d.mkOpt(v, true), ""
		}
		if x, ok := obj["err"]; ok {
			v, err := fromJSON(x, d.args[1], path+".err")
			if err != "" {
				return nil, err
			}
			return d.mkOpt(v, false), ""
		}
		return nil, typeErr(path, `{"ok":...} or {"err":...}`, raw)
	case kRecord:
		obj, ok := raw.(map[string]any)
		if !ok {
			return nil, typeErr(path, "an object", raw)
		}
		vals := make([]any, len(d.fields))
		for i, f := range d.fields {
			x, present := obj[f.Name]
			if !present {
				if fd, _ := resolve(f.Type); fd.kind == kOpt {
					vals[i] = fd.mkOpt(nil, false)
					continue
				}
				return nil, "json: " + path + ": missing field " + f.Name
			}
			v, err := fromJSON(x, f.Type, path+"."+f.Name)
			if err != "" {
				return nil, err
			}
			vals[i] = v
		}
		return d.mk(vals), ""
	case kEnum:
		if s, ok := raw.(string); ok {
			for _, c := range d.cases {
				if c.Name == s && len(c.Fields) == 0 {
					return c.Make(nil), ""
				}
			}
			return nil, "json: " + path + ": " + strconv.Quote(s) + " is not a case of " + d.name
		}
		obj, ok := raw.(map[string]any)
		if !ok || len(obj) != 1 {
			return nil, typeErr(path, "a case of "+d.name, raw)
		}
		for name, x := range obj {
			var c *CaseT
			for i := range d.cases {
				if d.cases[i].Name == name {
					c = &d.cases[i]
				}
			}
			arr, ok := x.([]any)
			if c == nil || !ok || len(arr) != len(c.Fields) {
				return nil, "json: " + path + ": not a case of " + d.name
			}
			vals := make([]any, len(arr))
			for i, f := range c.Fields {
				v, err := fromJSON(arr[i], f.Type, path+"."+name+"["+strconv.Itoa(i)+"]")
				if err != "" {
					return nil, err
				}
				vals[i] = v
			}
			return c.Make(vals), ""
		}
	}
	return nil, "json: " + path + ": cannot decode a value of type " + typeTextD(d)
}

func typeTextD(d *tdesc) string { return typeText(d) }
