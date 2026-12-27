package eval

import (
	"regexp"

	"github.com/hashicorp/hcl/v2/ext/tryfunc"
	"github.com/zclconf/go-cty/cty"
	"github.com/zclconf/go-cty/cty/convert"
	"github.com/zclconf/go-cty/cty/function"
	"github.com/zclconf/go-cty/cty/function/stdlib"
)

// functions holds the pure Terraform functions that decide counts, names and
// regions. Every other Terraform function is present but always unknown.
var functions = func() map[string]function.Function {
	known := map[string]function.Function{
		"abs": stdlib.AbsoluteFunc, "ceil": stdlib.CeilFunc, "floor": stdlib.FloorFunc,
		"max": stdlib.MaxFunc, "min": stdlib.MinFunc, "signum": stdlib.SignumFunc,
		"chunklist": stdlib.ChunklistFunc, "coalesce": stdlib.CoalesceFunc, "coalescelist": stdlib.CoalesceListFunc,
		"compact": stdlib.CompactFunc, "concat": stdlib.ConcatFunc, "contains": stdlib.ContainsFunc,
		"distinct": stdlib.DistinctFunc, "element": stdlib.ElementFunc, "flatten": stdlib.FlattenFunc,
		"keys": stdlib.KeysFunc, "values": stdlib.ValuesFunc, "merge": stdlib.MergeFunc, "range": stdlib.RangeFunc,
		"reverse": stdlib.ReverseListFunc, "slice": sliceFunc, "sort": stdlib.SortFunc, "zipmap": stdlib.ZipmapFunc,
		"setintersection": stdlib.SetIntersectionFunc, "setsubtract": stdlib.SetSubtractFunc, "setunion": stdlib.SetUnionFunc,
		"chomp": stdlib.ChompFunc, "join": stdlib.JoinFunc, "lower": stdlib.LowerFunc, "upper": stdlib.UpperFunc,
		"title": stdlib.TitleFunc, "replace": replaceFunc, "split": stdlib.SplitFunc, "strrev": stdlib.ReverseFunc,
		"substr": stdlib.SubstrFunc, "trim": stdlib.TrimFunc, "trimprefix": stdlib.TrimPrefixFunc,
		"trimsuffix": stdlib.TrimSuffixFunc, "trimspace": stdlib.TrimSpaceFunc,
		"format": formatFunc(stdlib.FormatFunc), "formatlist": formatFunc(stdlib.FormatListFunc),
		"jsondecode": stdlib.JSONDecodeFunc, "jsonencode": stdlib.JSONEncodeFunc,
		"tobool": stdlib.MakeToFunc(cty.Bool), "tonumber": stdlib.MakeToFunc(cty.Number), "tostring": stdlib.MakeToFunc(cty.String),
		"tolist": stdlib.MakeToFunc(cty.List(cty.DynamicPseudoType)), "tomap": stdlib.MakeToFunc(cty.Map(cty.DynamicPseudoType)), "toset": stdlib.MakeToFunc(cty.Set(cty.DynamicPseudoType)),
		"can": tryfunc.CanFunc, "try": tryfunc.TryFunc,
		"length": lengthFunc, "lookup": lookupFunc,
		"alltrue": allFunc(true), "anytrue": allFunc(false),
		"startswith": affixFunc(func(s, affix string) bool { return len(s) >= len(affix) && s[:len(affix)] == affix }),
		"endswith":   affixFunc(func(s, affix string) bool { return len(s) >= len(affix) && s[len(s)-len(affix):] == affix }),
	}
	for _, name := range []string{
		"abspath", "base64decode", "base64encode", "base64gzip", "base64sha256", "base64sha512", "basename", "bcrypt",
		"cidrhost", "cidrnetmask", "cidrsubnet", "cidrsubnets", "csvdecode", "dirname", "endswith", "ephemeralasnull",
		"file", "filebase64", "filebase64sha256", "filebase64sha512", "fileexists", "filemd5", "fileset", "filesha1",
		"filesha256", "filesha512", "formatdate", "indent", "index", "issensitive", "log", "matchkeys", "md5", "nonsensitive",
		"one", "parseint", "pathexpand", "plantimestamp", "pow", "regex", "regexall", "rsadecrypt", "sensitive",
		"setproduct", "sha1", "sha256", "sha512", "strcontains", "sum", "templatefile", "templatestring", "textdecodebase64",
		"textencodebase64", "timeadd", "timecmp", "timestamp", "transpose", "type", "urldecode", "urlencode", "uuid", "uuidv5",
		"yamldecode", "yamlencode",
	} {
		if _, exists := known[name]; !exists {
			known[name] = unknownFunc
		}
	}
	return known
}()

var anyArgument = function.Parameter{Name: "value", Type: cty.DynamicPseudoType, AllowNull: true, AllowUnknown: true, AllowDynamicType: true, AllowMarked: true}

var unknownFunc = function.New(&function.Spec{
	VarParam: &anyArgument,
	Type:     function.StaticReturnType(cty.DynamicPseudoType),
	Impl:     func([]cty.Value, cty.Type) (cty.Value, error) { return cty.DynamicVal, nil },
})

// lengthFunc extends the collection length to strings, tuples and objects, as
// Terraform does. The length of a tuple is settled even if its elements are not.
var lengthFunc = function.New(&function.Spec{
	Params: []function.Parameter{{Name: "value", Type: cty.DynamicPseudoType, AllowUnknown: true, AllowDynamicType: true}},
	Type:   function.StaticReturnType(cty.Number),
	Impl: func(args []cty.Value, _ cty.Type) (cty.Value, error) {
		value := args[0]
		if value.Type() == cty.String {
			return stdlib.Strlen(value)
		}
		if value.Type().IsTupleType() {
			return cty.NumberIntVal(int64(value.Type().Length())), nil
		}
		if value.Type().IsObjectType() {
			return cty.NumberIntVal(int64(len(value.Type().AttributeTypes()))), nil
		}
		if !value.IsKnown() {
			return cty.UnknownVal(cty.Number), nil
		}
		if !value.CanIterateElements() {
			return cty.NilVal, function.NewArgErrorf(0, "must be a collection or string")
		}
		return value.Length(), nil
	},
})

// sliceFunc knows the length of a slice even when the list is unknown, as in
// slice(data.aws_availability_zones.available.names, 0, 3). A shorter list would
// be an error in Terraform.
var sliceFunc = function.New(&function.Spec{
	Params: []function.Parameter{
		{Name: "list", Type: cty.DynamicPseudoType, AllowUnknown: true, AllowDynamicType: true},
		{Name: "start", Type: cty.Number},
		{Name: "end", Type: cty.Number},
	},
	Type: function.StaticReturnType(cty.DynamicPseudoType),
	Impl: func(args []cty.Value, _ cty.Type) (cty.Value, error) {
		if args[0].IsKnown() {
			return stdlib.Slice(args[0], args[1], args[2])
		}
		start, startKnown := Count(args[1])
		end, endKnown := Count(args[2])
		if !startKnown || !endKnown || end < start || end-start > maxElements {
			return cty.DynamicVal, nil
		}
		elements := make([]cty.Value, end-start)
		for i := range elements {
			elements[i] = cty.DynamicVal
		}
		return cty.TupleVal(elements), nil
	},
})

// lookupFunc allows the optional default, and defaults of another type.
var lookupFunc = function.New(&function.Spec{
	Params:   []function.Parameter{{Name: "map", Type: cty.DynamicPseudoType, AllowUnknown: true, AllowDynamicType: true}, {Name: "key", Type: cty.String}},
	VarParam: &function.Parameter{Name: "default", Type: cty.DynamicPseudoType, AllowNull: true, AllowUnknown: true, AllowDynamicType: true},
	Type:     function.StaticReturnType(cty.DynamicPseudoType),
	Impl: func(args []cty.Value, _ cty.Type) (cty.Value, error) {
		values, key := args[0], args[1].AsString()
		if !values.IsKnown() {
			return cty.DynamicVal, nil
		}
		switch kind := values.Type(); {
		case kind.IsObjectType() && kind.HasAttribute(key):
			return values.GetAttr(key), nil
		case kind.IsMapType():
			has := values.HasIndex(cty.StringVal(key))
			if !has.IsKnown() {
				return cty.DynamicVal, nil
			}
			if has.True() {
				return values.Index(cty.StringVal(key)), nil
			}
		case !kind.IsObjectType():
			return cty.NilVal, function.NewArgErrorf(0, "must be a map")
		}
		if len(args) > 2 {
			return args[2], nil
		}
		return cty.NilVal, function.NewArgErrorf(1, "no such key")
	},
})

// allFunc is alltrue (want true) or anytrue (want false).
func allFunc(want bool) function.Function {
	return function.New(&function.Spec{
		Params: []function.Parameter{{Name: "list", Type: cty.List(cty.Bool)}},
		Type:   function.StaticReturnType(cty.Bool),
		Impl: func(args []cty.Value, _ cty.Type) (cty.Value, error) {
			unknown := false
			for it := args[0].ElementIterator(); it.Next(); {
				_, value := it.Element()
				switch {
				case !value.IsKnown():
					unknown = true
				case value.IsNull():
					if want {
						return cty.False, nil
					}
				case value.True() != want:
					return cty.BoolVal(!want), nil
				}
			}
			if unknown {
				return cty.UnknownVal(cty.Bool), nil
			}
			return cty.BoolVal(want), nil
		},
	})
}

func affixFunc(test func(s, affix string) bool) function.Function {
	return function.New(&function.Spec{
		Params: []function.Parameter{{Name: "str", Type: cty.String}, {Name: "affix", Type: cty.String}},
		Type:   function.StaticReturnType(cty.Bool),
		Impl: func(args []cty.Value, _ cty.Type) (cty.Value, error) {
			return cty.BoolVal(test(args[0].AsString(), args[1].AsString())), nil
		},
	})
}

// replaceFunc handles Terraform's /regular expression/ form as unknown.
var replaceFunc = function.New(&function.Spec{
	Params: []function.Parameter{{Name: "str", Type: cty.String}, {Name: "substr", Type: cty.String}, {Name: "replace", Type: cty.String}},
	Type:   function.StaticReturnType(cty.String),
	Impl: func(args []cty.Value, _ cty.Type) (cty.Value, error) {
		if s := args[1].AsString(); s == "" || len(s) > 1 && s[0] == '/' && s[len(s)-1] == '/' {
			return cty.UnknownVal(cty.String), nil
		}
		return stdlib.Replace(args[0], args[1], args[2])
	},
})

var wideFormat = regexp.MustCompile(`[0-9*]{4}|\*`)

// formatFunc refuses widths large enough to be an attack on memory.
func formatFunc(inner function.Function) function.Function {
	return function.New(&function.Spec{
		Params:   []function.Parameter{{Name: "format", Type: cty.String}},
		VarParam: &function.Parameter{Name: "args", Type: cty.DynamicPseudoType, AllowNull: true, AllowUnknown: true, AllowDynamicType: true},
		Type: func(args []cty.Value) (cty.Type, error) {
			return inner.ReturnTypeForValues(args)
		},
		Impl: func(args []cty.Value, kind cty.Type) (cty.Value, error) {
			if wideFormat.MatchString(args[0].AsString()) {
				return cty.UnknownVal(kind), nil
			}
			value, err := inner.Call(args)
			if err != nil {
				return cty.NilVal, err
			}
			return convert.Convert(value, kind)
		},
	})
}
