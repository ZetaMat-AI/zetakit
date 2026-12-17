package main

import (
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strings"

	"google.golang.org/protobuf/compiler/protogen"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/descriptorpb"
	"google.golang.org/protobuf/types/pluginpb"
)

type field struct{ Name, Wire, Type string }
type method struct {
	Name, Type, Port, Input, Output string
	In, Out                         []field
}

type contract struct {
	// Empty is true only for an explicitly declared service with zero RPCs.
	Empty      bool
	Grants     []accessRule
	Methods    []method
	Operations []operation
}

func (c contract) generatesInbound() bool {
	return c.Empty || len(c.Operations) > 0
}

func readServices(dir string, p project, targets map[string]bool) (map[string]contract, error) {
	services := map[string]contract{}
	if len(p.Names) == 0 {
		return services, nil
	}
	cmd := exec.Command("buf", "build", "--as-file-descriptor-set", "-o", "-")
	cmd.Dir, cmd.Stderr = dir, os.Stderr
	data, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("buf build failed: %w", err)
	}
	set := new(descriptorpb.FileDescriptorSet)
	if err := proto.Unmarshal(data, set); err != nil {
		return nil, err
	}
	var files []string
	for _, f := range set.File {
		if target, ok := strings.CutSuffix(f.GetPackage(), ".v1"); ok && slices.Contains(p.Names, target) {
			files = append(files, f.GetName())
		}
	}
	plugin, err := (protogen.Options{}).New(&pluginpb.CodeGeneratorRequest{ProtoFile: set.File, FileToGenerate: files})
	if err != nil {
		return nil, err
	}
	for _, f := range plugin.Files {
		if !f.Generate {
			continue
		}
		target := strings.TrimSuffix(string(f.Desc.Package()), ".v1")
		for i, svc := range f.Services {
			// protogen resolves custom options in the linked FileDescriptorProto.
			desc := f.Proto.Service[i]
			grants, err := readServiceGrants(desc.GetOptions())
			if err != nil {
				return nil, fmt.Errorf("%s: %w", svc.Desc.FullName(), err)
			}
			opts := desc.Method
			ops, err := operations(p.Module, target, svc, opts)
			if err != nil {
				return nil, err
			}
			if len(grants) > 0 && len(ops) == 0 {
				return nil, fmt.Errorf("%s: service allow requires annotated methods", svc.Desc.FullName())
			}
			if svc.GoName != title(target)+"Service" {
				continue
			}
			c := contract{Empty: len(svc.Methods) == 0, Operations: ops, Grants: grants}
			services[target] = c
			if !targets[target] {
				continue
			}
			for _, rpc := range svc.Methods {
				spec, ok := describe(p.Module, target, rpc)
				if !ok {
					fmt.Fprintf(os.Stderr, "%s.%s: native client only, implement the outbound port and adapter manually\n", svc.GoName, rpc.GoName)
					continue
				}
				c.Methods = append(c.Methods, spec)
			}
			slices.SortFunc(c.Methods, func(a, b method) int { return strings.Compare(a.Name, b.Name) })
			services[target] = c
		}
	}
	for target := range targets {
		if _, ok := services[target]; !ok {
			return nil, fmt.Errorf("missing %s.v1.%sService", target, title(target))
		}
	}
	return services, nil
}

func scalarFields(msg *protogen.Message) ([]field, bool) {
	var fields []field
	seen := map[string]bool{}
	for _, f := range msg.Fields {
		d := f.Desc
		if d.IsList() || d.IsMap() || d.HasPresence() || d.ContainingOneof() != nil {
			return nil, false
		}
		var typ string
		switch d.Kind() {
		case protoreflect.StringKind:
			typ = "string"
		case protoreflect.BoolKind:
			typ = "bool"
		case protoreflect.BytesKind:
			typ = "[]byte"
		case protoreflect.FloatKind:
			typ = "float32"
		case protoreflect.DoubleKind:
			typ = "float64"
		case protoreflect.Int32Kind, protoreflect.Sint32Kind, protoreflect.Sfixed32Kind:
			typ = "int32"
		case protoreflect.Int64Kind, protoreflect.Sint64Kind, protoreflect.Sfixed64Kind:
			typ = "int64"
		case protoreflect.Uint32Kind, protoreflect.Fixed32Kind:
			typ = "uint32"
		case protoreflect.Uint64Kind, protoreflect.Fixed64Kind:
			typ = "uint64"
		default:
			return nil, false
		}
		name := f.GoName
		for _, suffix := range []string{"Id", "Url", "Http", "Rpc"} {
			if strings.HasSuffix(name, suffix) {
				name = strings.TrimSuffix(name, suffix) + strings.ToUpper(suffix)
				break
			}
		}
		if seen[name] {
			return nil, false
		}
		seen[name] = true
		fields = append(fields, field{Name: name, Wire: f.GoName, Type: typ})
	}
	return fields, true
}

func describe(module, target string, m *protogen.Method) (method, bool) {
	spec := method{

		Port: portName(title(target), m.GoName), Name: m.GoName, Type: title(target) + m.GoName,
		Input: m.Input.GoIdent.GoName, Output: m.Output.GoIdent.GoName,
	}
	if !methodName.MatchString(m.GoName) || m.Desc.IsStreamingClient() || m.Desc.IsStreamingServer() {
		return spec, false
	}
	path := protogen.GoImportPath(module + "/gen/go/" + target + "/v1")
	for _, msg := range []*protogen.Message{m.Input, m.Output} {
		if msg.GoIdent.GoImportPath != path || msg.Desc.Parent() != msg.Desc.ParentFile() {
			return spec, false
		}
	}
	in, ok := scalarFields(m.Input)
	if !ok {
		return spec, false
	}
	out, ok := scalarFields(m.Output)
	if !ok {
		return spec, false
	}
	spec.In, spec.Out = in, out
	return spec, true
}

func portName(service, rpc string) string {
	switch rpc {
	case "Get":
		return service + "Getter"
	case "Put":
		return service + "Writer"
	default:
		return service + rpc + "Port"
	}
}
