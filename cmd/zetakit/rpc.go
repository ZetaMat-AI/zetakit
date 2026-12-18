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

type field struct {
	Name, Wire, Type string
	Item             *listItem
}

type listItem struct {
	Type    string
	Fields  []field
	Declare bool
}

type method struct {
	Name, Type, Port, Input, Output string
	In, Out                         []field
	Mapping                         *mapping
}

func (m method) AllFields() []field {
	return slices.Concat(m.In, m.Out)
}

func (m method) HasInputItems() bool {
	return slices.ContainsFunc(m.In, func(f field) bool { return f.Item != nil })
}

func (m method) HasItems() bool {
	return slices.ContainsFunc(m.Out, func(f field) bool { return f.Item != nil })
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
			items := newItemNames(svc, false)
			for _, rpc := range svc.Methods {
				spec, ok := describe(p.Module, target, rpc)
				if !ok {
					fmt.Fprintf(os.Stderr, "%s.%s: native client only, implement the outbound port and adapter manually\n", svc.GoName, rpc.GoName)
					continue
				}
				if err := items.declare(spec); err != nil {
					return nil, err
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

// Keep the original inline mappings for scalar and flat-list RPCs.
// Richer messages share typed conversion helpers across all RPCs in the service.
func messageFields(msg *protogen.Message, allowLists bool) ([]field, bool) {
	var fields []field
	seen := map[string]bool{}
	for _, f := range msg.Fields {
		d := f.Desc
		if (d.IsList() && !allowLists) || d.IsMap() || d.HasPresence() || d.ContainingOneof() != nil {
			return nil, false
		}
		var typ string
		var item *listItem
		switch d.Kind() {
		case protoreflect.MessageKind:
			if !d.IsList() || !localMessage(f.Message, msg.GoIdent.GoImportPath) {
				return nil, false
			}
			children, ok := messageFields(f.Message, false)
			if !ok {
				return nil, false
			}
			typ = f.Message.GoIdent.GoName
			item = &listItem{Type: typ, Fields: children}
		case protoreflect.EnumKind:
			return nil, false
		default:
			typ = scalarType(d.Kind())
			if typ == "" {
				return nil, false
			}
		}
		if d.IsList() {
			typ = "[]" + typ
		}
		name := portField(f.GoName)
		if seen[name] {
			return nil, false
		}
		seen[name] = true
		fields = append(fields, field{Name: name, Wire: f.GoName, Type: typ, Item: item})
	}
	return fields, true
}

func localMessage(msg *protogen.Message, path protogen.GoImportPath) bool {
	return msg.GoIdent.GoImportPath == path && msg.Desc.Parent() == msg.Desc.ParentFile()
}

// Each list element has its own DTO named after its Proto message. Declare
// it once per service, even when commands and queries share the message.
type itemNames struct {
	reserved  map[string]bool
	declared  map[string]bool
	inbound   bool
	prefix    string
	unions    map[*protogen.Oneof]bool
	generated map[string]bool
}

func newItemNames(svc *protogen.Service, inbound bool) itemNames {
	prefix := ""
	if !inbound {
		prefix = strings.TrimSuffix(svc.GoName, "Service")
	}
	reserved := map[string]bool{"Commands": inbound, "Queries": inbound}
	for _, rpc := range svc.Methods {
		name := rpc.GoName
		reserved[name+"Input"], reserved[name+"Output"] = true, true
		if inbound {
			reserved[inboundPort(name)] = true
		} else {
			reserved[strings.TrimPrefix(portName(prefix, name), prefix)] = true
		}
	}
	return itemNames{
		reserved:  reserved,
		declared:  make(map[string]bool),
		inbound:   inbound,
		prefix:    prefix,
		unions:    make(map[*protogen.Oneof]bool),
		generated: make(map[string]bool),
	}
}

func (names itemNames) declare(m method) error {
	if m.Mapping != nil {
		return names.mapMethod(m)
	}
	for _, f := range m.AllFields() {
		if f.Item == nil {
			continue
		}
		name := f.Item.Type
		if names.reserved[name] {
			return fmt.Errorf("%s.%s: list item %s conflicts with a generated port or DTO", m.Name, f.Wire, name)
		}
		f.Item.Declare = !names.declared[name]
		names.declared[name] = true
	}
	return nil
}

func describe(module, target string, m *protogen.Method) (method, bool) {
	spec := method{
		Port: portName(title(target), m.GoName), Name: m.GoName, Type: title(target) + m.GoName,
		Input: m.Input.GoIdent.GoName, Output: m.Output.GoIdent.GoName,
	}
	path := protogen.GoImportPath(module + "/gen/go/" + target + "/v1")
	if !methodName.MatchString(m.GoName) || m.Desc.IsStreamingClient() || m.Desc.IsStreamingServer() {
		return spec, false
	}
	if !localMessage(m.Input, path) || !localMessage(m.Output, path) {
		return spec, false
	}
	in, simpleIn := messageFields(m.Input, true)
	out, simpleOut := messageFields(m.Output, true)
	if simpleIn && simpleOut {
		spec.In, spec.Out = in, out
		return spec, true
	}
	seen := make(map[*protogen.Message]bool)
	if !localGraph(m.Input, path, seen) || !localGraph(m.Output, path, seen) {
		return spec, false
	}
	spec.Mapping = &mapping{request: m.Input, response: m.Output}
	spec.In, spec.Out = portFields(m.Input, ""), portFields(m.Output, "")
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
