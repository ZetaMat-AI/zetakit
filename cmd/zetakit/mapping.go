package main

import (
	"fmt"
	"strings"

	"google.golang.org/protobuf/compiler/protogen"
	"google.golang.org/protobuf/reflect/protoreflect"
)

// mapping describes the non-flat RPC boundary. Each converter is generated once
// per direction, even when multiple RPCs share a recursive message graph.
type mapping struct {
	request, response     *protogen.Message
	DTOs, Converters      string
	InputFunc, OutputFunc string
}

func scalarType(kind protoreflect.Kind) string {
	switch kind {
	case protoreflect.StringKind:
		return "string"
	case protoreflect.BoolKind:
		return "bool"
	case protoreflect.BytesKind:
		return "[]byte"
	case protoreflect.FloatKind:
		return "float32"
	case protoreflect.DoubleKind:
		return "float64"
	case protoreflect.EnumKind, protoreflect.Int32Kind, protoreflect.Sint32Kind, protoreflect.Sfixed32Kind:
		return "int32"
	case protoreflect.Int64Kind, protoreflect.Sint64Kind, protoreflect.Sfixed64Kind:
		return "int64"
	case protoreflect.Uint32Kind, protoreflect.Fixed32Kind:
		return "uint32"
	case protoreflect.Uint64Kind, protoreflect.Fixed64Kind:
		return "uint64"
	default:
		return ""
	}
}

func portField(name string) string {
	for _, suffix := range []string{"Id", "Url", "Http", "Rpc"} {
		if strings.HasSuffix(name, suffix) {
			return strings.TrimSuffix(name, suffix) + strings.ToUpper(suffix)
		}
	}
	return name
}

func realOneof(f *protogen.Field) bool {
	return f.Oneof != nil && !f.Oneof.Desc.IsSynthetic()
}

func optionalScalar(f *protogen.Field) bool {
	return f.Desc.HasPresence() && !realOneof(f) && f.Message == nil && f.Desc.Kind() != protoreflect.BytesKind
}

// valueField returns the element descriptor, keeping the map key separately.
func valueField(f *protogen.Field) *protogen.Field {
	if f.Desc.IsMap() {
		return f.Message.Fields[1]
	}
	return f
}

func collection(f *protogen.Field) string {
	switch {
	case f.Desc.IsMap():
		return "map[" + scalarType(f.Desc.MapKey().Kind()) + "]"
	case f.Desc.IsList():
		return "[]"
	default:
		return ""
	}
}

func fieldType(f *protogen.Field, prefix string, wire bool) string {
	v := valueField(f)
	typ := scalarType(v.Desc.Kind())
	switch {
	case v.Message != nil:
		typ = prefix + v.Message.GoIdent.GoName
		// Keep the original []T list API. Singular and map messages use pointers.
		if wire || !f.Desc.IsList() {
			typ = "*" + typ
		}
	case v.Enum != nil && wire:
		typ = "v1." + v.Enum.GoIdent.GoName
	}
	if optionalScalar(v) {
		typ = "*" + typ
	}
	return collection(f) + typ
}

// Reject unsupported packages before rendering any files. Mark before descending
// so self references and mutually recursive messages terminate.
func localGraph(msg *protogen.Message, path protogen.GoImportPath, seen map[*protogen.Message]bool) bool {
	if seen[msg] {
		return true
	}
	seen[msg] = true
	fields := map[string]bool{}
	for _, f := range msg.Fields {
		v := valueField(f)
		if v.Message != nil {
			if v.Message.GoIdent.GoImportPath != path || !localGraph(v.Message, path, seen) {
				return false
			}
		} else if scalarType(v.Desc.Kind()) == "" || (v.Enum != nil && v.Enum.GoIdent.GoImportPath != path) {
			return false
		}
		name := portField(f.GoName)
		if realOneof(f) {
			if f != f.Oneof.Fields[0] {
				continue
			}
			name = portField(f.Oneof.GoName)
		}
		if fields[name] {
			return false
		}
		fields[name] = true
	}
	return true
}

type mapper struct {
	itemNames
	dtos, functions strings.Builder
}

func (names itemNames) mapMethod(m method) error {
	g := mapper{itemNames: names}
	x := m.Mapping
	var err error
	x.InputFunc, err = g.root(x.request, m.Name+"Input", names.inbound)
	if err != nil {
		return err
	}
	if !names.inbound || len(m.Out) > 0 {
		x.OutputFunc, err = g.root(x.response, m.Name+"Output", !names.inbound)
		if err != nil {
			return err
		}
	}
	x.DTOs, x.Converters = g.dtos.String(), g.functions.String()
	return nil
}

func (g *mapper) root(msg *protogen.Message, dto string, decode bool) (string, error) {
	if err := g.declareDTO(msg, dto); err != nil {
		return "", err
	}
	name := g.converter(dto, decode, true)
	g.writeConverter(msg, dto, decode, true)
	return name, nil
}

func (g *mapper) declareDTO(msg *protogen.Message, dto string) error {
	fmt.Fprintf(&g.dtos, "\ntype %s%s struct {\n", g.prefix, dto)
	for _, f := range portFields(msg, g.prefix) {
		fmt.Fprintf(&g.dtos, "%s %s\n", f.Name, f.Type)
	}
	g.dtos.WriteString("}\n")
	for _, o := range msg.Oneofs {
		if o.Desc.IsSynthetic() || g.unions[o] {
			continue
		}
		g.unions[o] = true
		choice := o.GoIdent.GoName + "Variant"
		if err := g.reserve(choice); err != nil {
			return err
		}
		fmt.Fprintf(&g.dtos, "\ntype %s%s interface { is%s%s() }\n", g.prefix, choice, g.prefix, choice)
		for _, f := range o.Fields {
			if err := g.reserve(f.GoIdent.GoName); err != nil {
				return err
			}
			variant := g.prefix + f.GoIdent.GoName
			fmt.Fprintf(&g.dtos, "\ntype %s struct { %s %s }\n", variant, portField(f.GoName), fieldType(f, g.prefix, false))
			fmt.Fprintf(&g.dtos, "func (*%s) is%s%s() {}\n", variant, g.prefix, choice)
		}
	}
	for _, f := range msg.Fields {
		child := valueField(f).Message
		if child == nil {
			continue
		}
		name := child.GoIdent.GoName
		if g.reserved[name] {
			return fmt.Errorf("%s: nested message %s conflicts with a generated type", f.Desc.FullName(), name)
		}
		if g.declared[name] {
			continue
		}
		g.declared[name] = true
		if err := g.declareDTO(child, name); err != nil {
			return err
		}
	}
	return nil
}

func (g *mapper) reserve(name string) error {
	if g.declared[name] || g.reserved[name] {
		return fmt.Errorf("oneof type %s conflicts with a generated type", name)
	}
	g.reserved[name] = true
	return nil
}

func portFields(msg *protogen.Message, prefix string) []field {
	var fields []field
	for _, f := range msg.Fields {
		name, typ := f.GoName, fieldType(f, prefix, false)
		if realOneof(f) {
			if f != f.Oneof.Fields[0] {
				continue
			}
			name, typ = f.Oneof.GoName, prefix+f.Oneof.GoIdent.GoName+"Variant"
		}
		fields = append(fields, field{Name: portField(name), Wire: name, Type: typ})
	}
	return fields
}
