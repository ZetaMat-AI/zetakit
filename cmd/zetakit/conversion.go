package main

import (
	"fmt"
	"strings"

	"google.golang.org/protobuf/compiler/protogen"
)

func (g *mapper) converter(dto string, decode, root bool) string {
	direction := "encode"
	if decode {
		direction = "decode"
	}
	kind := "Message"
	if root {
		kind = "RPC"
	}
	return direction + kind + g.prefix + dto
}

func (g *mapper) portPrefix() string {
	if g.inbound {
		return "inbound."
	}
	return "outbound." + g.prefix
}

func (g *mapper) writeConverter(msg *protogen.Message, dto string, decode, root bool) {
	name := g.converter(dto, decode, root)
	if g.generated[name] {
		return
	}
	g.generated[name] = true
	dst, src := g.portPrefix()+dto, "v1."+msg.GoIdent.GoName
	if !decode {
		dst, src = src, dst
	}
	input, output := "*"+src, "*"+dst
	if root {
		if decode {
			output = dst
		} else {
			input = src
		}
	}
	w := &g.functions
	fmt.Fprintf(w, "\nfunc %s(src %s) %s {\n", name, input, output)
	if !root {
		w.WriteString("if src == nil { return nil }\n")
	} else if decode {
		fmt.Fprintf(w, "if src == nil { return %s{} }\n", dst)
	}
	fmt.Fprintf(w, "var dst %s\n", dst)
	for _, f := range msg.Fields {
		if realOneof(f) {
			if f == f.Oneof.Fields[0] {
				g.writeOneof(w, f.Oneof, decode)
			}
			continue
		}
		g.writeField(w, f, decode)
	}
	if root && decode {
		w.WriteString("return dst\n}\n")
	} else {
		w.WriteString("return &dst\n}\n")
	}
	for _, f := range msg.Fields {
		if child := valueField(f).Message; child != nil {
			g.writeConverter(child, child.GoIdent.GoName, decode, false)
		}
	}
}

func fieldNames(name string, decode bool) (string, string) {
	if decode {
		return name, portField(name)
	}
	return portField(name), name
}

// Scalar pointers preserve optional zero values. Explicit enum conversions also
// preserve unknown numeric values, leaving validation to the RPC contract.
func (g *mapper) convert(f *protogen.Field, value string, decode bool) string {
	switch {
	case f.Message != nil:
		return g.converter(f.Message.GoIdent.GoName, decode, false) + "(" + value + ")"
	case f.Enum != nil:
		typ := "int32"
		if !decode {
			typ = "v1." + f.Enum.GoIdent.GoName
		}
		if optionalScalar(f) {
			typ = "(*" + typ + ")"
		}
		return typ + "(" + value + ")"
	default:
		return value
	}
}

func (g *mapper) writeField(w *strings.Builder, f *protogen.Field, decode bool) {
	from, to := fieldNames(f.GoName, decode)
	src, dst := "src."+from, "dst."+to
	v := valueField(f)
	if collection(f) == "" {
		fmt.Fprintf(w, "%s = %s\n", dst, g.convert(v, src, decode))
		return
	}
	if v.Message == nil && v.Enum == nil {
		fmt.Fprintf(w, "%s = %s\n", dst, src)
		return
	}
	prefix := g.portPrefix()
	if !decode {
		prefix = "v1."
	}
	fmt.Fprintf(w, "if %s != nil {\n", src)
	fmt.Fprintf(w, "%s = make(%s, len(%s))\n", dst, fieldType(f, prefix, !decode), src)
	fmt.Fprintf(w, "for i := range %s {\n", src)
	value := src + "[i]"
	if f.Desc.IsList() && v.Message != nil {
		if decode {
			fmt.Fprintf(w, "if item := %s; item != nil { %s[i] = *item }\n", g.convert(v, value, true), dst)
			w.WriteString("}\n}\n")
			return
		}
		value = "&" + value
	}
	fmt.Fprintf(w, "%s[i] = %s\n}\n}\n", dst, g.convert(v, value, decode))
}

func (g *mapper) writeOneof(w *strings.Builder, o *protogen.Oneof, decode bool) {
	from, to := fieldNames(o.GoName, decode)
	src, dst := "v1.", g.portPrefix()
	if !decode {
		src, dst = dst, src
	}
	fmt.Fprintf(w, "switch value := src.%s.(type) {\n", from)
	for _, f := range o.Fields {
		variant := f.GoIdent.GoName
		in, out := fieldNames(f.GoName, decode)
		fmt.Fprintf(w, "case *%s%s:\nif value != nil {\n", src, variant)
		fmt.Fprintf(w, "dst.%s = &%s%s{%s: %s}\n}\n", to, dst, variant, out, g.convert(f, "value."+in, decode))
	}
	w.WriteString("}\n")
}
